//go:build formal

package crdt_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// --- Wire schema shared between Go and formal/.lake/build/bin/crdt-oracle ---

type oracleHLC struct {
	PhysicalMS     uint64 `json:"physical_ms"`
	LogicalCounter uint64 `json:"logical_counter"`
}

type oracleOp struct {
	OpID         string         `json:"op_id"`
	CausalParent *string        `json:"causal_parent"`
	ReplicaID    string         `json:"replica_id"`
	HLC          oracleHLC      `json:"hlc"`
	WallTimeMS   uint64         `json:"wall_time_ms"`
	Author       string         `json:"author"`
	TicketID     *string        `json:"ticket_id"`
	Endpoints    []string       `json:"endpoints"`
	OpType       string         `json:"op_type"`
	Payload      map[string]any `json:"payload"`
}

type oracleBundle struct {
	Prefix     string     `json:"prefix"`
	Operations []oracleOp `json:"operations"`
}

type oracleRequest struct {
	Mode    string         `json:"mode"`
	Bundle  *oracleBundle  `json:"bundle,omitempty"`
	Bundles []oracleBundle `json:"bundles,omitzero"`
}

type oracleSlotOutcome struct {
	WinningEndOpID   *string  `json:"winning_end_op_id"`
	WinningPathOpIDs []string `json:"winning_path_op_ids"`
	LosingEndOpIDs   []string `json:"losing_end_op_ids"`
	AlternativeOpIDs []string `json:"alternative_op_ids"`
}

type oracleReducedLabel struct {
	KeyLower string `json:"key_lower"`
	Key      string `json:"key"`
	Value    string `json:"value"`
}

type oracleReducedComment struct {
	CommentID             string   `json:"comment_id"`
	OpID                  string   `json:"op_id"`
	Author                string   `json:"author"`
	Body                  string   `json:"body"`
	CreatedAtMS           uint64   `json:"created_at_ms"`
	ObservedSlotOps       []string `json:"observed_slot_ops"`
	PossiblyDivergedSlots []string `json:"possibly_diverged_slots"`
}

type oracleHistoryEntry struct {
	OpID       string         `json:"op_id"`
	Author     string         `json:"author"`
	WallTimeMS uint64         `json:"wall_time_ms"`
	OpType     string         `json:"op_type"`
	Payload    map[string]any `json:"payload"`
}

type oracleScalarFieldSlots struct {
	Title              oracleSlotOutcome `json:"title"`
	Description        oracleSlotOutcome `json:"description"`
	AcceptanceCriteria oracleSlotOutcome `json:"acceptance_criteria"`
	Priority           oracleSlotOutcome `json:"priority"`
	Parent             oracleSlotOutcome `json:"parent"`
}

type oracleLabelSlotEntry struct {
	KeyLower string            `json:"key_lower"`
	Outcome  oracleSlotOutcome `json:"outcome"`
}

type oracleMaterializedTicket struct {
	TicketID           string                 `json:"ticket_id"`
	CreateOpID         string                 `json:"create_op_id"`
	Author             string                 `json:"author"`
	CreatedAtMS        uint64                 `json:"created_at_ms"`
	Title              string                 `json:"title"`
	Description        string                 `json:"description"`
	AcceptanceCriteria string                 `json:"acceptance_criteria"`
	Priority           string                 `json:"priority"`
	State              string                 `json:"state"`
	Parent             *string                `json:"parent"`
	Labels             []oracleReducedLabel   `json:"labels"`
	BlockedBy          []string               `json:"blocked_by"`
	Blocks             []string               `json:"blocks"`
	RelatedTo          []string               `json:"related_to"`
	Comments           []oracleReducedComment `json:"comments"`
	AuditHistory       []oracleHistoryEntry   `json:"audit_history"`
	FieldSlots         oracleScalarFieldSlots `json:"field_slots"`
	StateSlot          oracleSlotOutcome      `json:"state_slot"`
	LabelSlots         []oracleLabelSlotEntry `json:"label_slots"`
}

type oracleEarliestCloseEntry struct {
	TicketID string `json:"ticket_id"`
	OpID     string `json:"op_id"`
}

type oraclePairSlotEntry struct {
	Endpoints []string          `json:"endpoints"`
	Outcome   oracleSlotOutcome `json:"outcome"`
}

type oracleReducedState struct {
	KnownTicketIDs   []string                   `json:"known_ticket_ids"`
	DeletedTicketIDs []string                   `json:"deleted_ticket_ids"`
	DismissedOpIDs   []string                   `json:"dismissed_op_ids"`
	EarliestCloseOps []oracleEarliestCloseEntry `json:"earliest_close_ops"`
	ActiveBlockedBy  [][]string                 `json:"active_blocked_by"`
	ActiveRelated    [][]string                 `json:"active_related"`
	BlockingSlots    []oraclePairSlotEntry      `json:"blocking_slots"`
	RelatedSlots     []oraclePairSlotEntry      `json:"related_slots"`
	Tickets          []oracleMaterializedTicket `json:"tickets"`
}

type oracleResponse struct {
	Valid        bool                `json:"valid"`
	ErrorKind    *string             `json:"error_kind"`
	ErrorMessage *string             `json:"error_message"`
	State        *oracleReducedState `json:"state"`
}

// --- Oracle invocation and Go canonicalization ---

func oracleBinaryPath(t testing.TB) string {
	t.Helper()
	if override := os.Getenv("CRDT_ORACLE_BIN"); override != "" {
		return override
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("resolve working directory: %v", err)
	}
	// internal/crdt -> repo root is ../..
	binPath := filepath.Join(wd, "..", "..", "formal", ".lake", "build", "bin", "crdt-oracle")
	if _, statErr := os.Stat(binPath); statErr != nil {
		t.Fatalf("crdt-oracle binary not found at %s (run `make verify-formal-diff` or `cd formal && lake build crdt-oracle`): %v", binPath, statErr)
	}
	return binPath
}

func runOracleBatch(t testing.TB, requests []oracleRequest) []oracleResponse {
	t.Helper()
	binPath := oracleBinaryPath(t)
	payload, err := json.Marshal(requests)
	if err != nil {
		t.Fatalf("marshal oracle batch request: %v", err)
	}

	cmd := exec.CommandContext(t.Context(), binPath)
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if runErr := cmd.Run(); runErr != nil {
		t.Fatalf("crdt-oracle failed: %v\nstderr: %s", runErr, stderr.String())
	}

	var responses []oracleResponse
	if unmarshalErr := json.Unmarshal(stdout.Bytes(), &responses); unmarshalErr != nil {
		t.Fatalf("unmarshal oracle batch response: %v\nraw stdout: %s", unmarshalErr, stdout.String())
	}
	if len(responses) != len(requests) {
		t.Fatalf("oracle returned %d responses for %d requests", len(responses), len(requests))
	}
	return responses
}

func runOracleSingle(t testing.TB, req oracleRequest) oracleResponse {
	t.Helper()
	binPath := oracleBinaryPath(t)
	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal oracle request: %v", err)
	}

	cmd := exec.CommandContext(t.Context(), binPath)
	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if runErr := cmd.Run(); runErr != nil {
		t.Fatalf("crdt-oracle failed: %v\nstderr: %s", runErr, stderr.String())
	}

	var resp oracleResponse
	if unmarshalErr := json.Unmarshal(stdout.Bytes(), &resp); unmarshalErr != nil {
		t.Fatalf("unmarshal oracle response: %v\nraw stdout: %s", unmarshalErr, stdout.String())
	}
	return resp
}

func toOracleOp(op crdt.Operation) oracleOp {
	var tid *string
	var eps []string
	if op.TicketID != "" {
		tid = new(op.TicketID)
	}
	if op.Endpoints[0] != "" || op.Endpoints[1] != "" {
		eps = []string{op.Endpoints[0], op.Endpoints[1]}
	}

	payload := make(map[string]any)
	switch op.OpType {
	case crdt.OpTicketCreate:
		payload["title"] = op.Payload.Title
		payload["description"] = op.Payload.Description
		payload["acceptance_criteria"] = op.Payload.AcceptanceCriteria
		payload["priority"] = string(op.Payload.Priority)
		payload["state"] = string(op.Payload.State)
		if op.Payload.Parent != nil {
			payload["parent"] = *op.Payload.Parent
		} else {
			payload["parent"] = nil
		}
	case crdt.OpFieldUpdate:
		payload["field"] = string(op.Payload.Field)
		if op.Payload.FieldValue != nil {
			payload["value"] = *op.Payload.FieldValue
		} else {
			payload["value"] = nil
		}
	case crdt.OpStateSet:
		payload["state"] = string(op.Payload.State)
	case crdt.OpTicketDelete:
		payload["observed_leaf_ops"] = nonNilSlice(op.Payload.ObservedLeafOps)
	case crdt.OpLabelSet:
		payload["key"] = op.Payload.LabelKey
		payload["value"] = op.Payload.LabelValue
	case crdt.OpLabelRemove:
		payload["key"] = op.Payload.LabelKey
	case crdt.OpBlockingSet:
		payload["direction"] = string(op.Payload.BlockingDirection)
	case crdt.OpRelatedSet:
		payload["state"] = string(op.Payload.RelatedState)
	case crdt.OpCommentAdd:
		payload["comment_id"] = op.Payload.CommentID
		payload["body"] = op.Payload.CommentBody
		payload["observed_slot_ops"] = nonNilSlice(op.Payload.ObservedSlotOps)
	case crdt.OpBranchDismiss:
	}

	return oracleOp{
		OpID:         op.OpID,
		CausalParent: op.CausalParent,
		ReplicaID:    op.ReplicaID,
		HLC: oracleHLC{
			PhysicalMS:     op.HLC.PhysicalMS,
			LogicalCounter: op.HLC.LogicalCounter,
		},
		WallTimeMS: op.WallTimeMS,
		Author:     op.Author,
		TicketID:   tid,
		Endpoints:  eps,
		OpType:     string(op.OpType),
		Payload:    payload,
	}
}

func toOracleBundle(b crdt.Bundle) oracleBundle {
	ops := make([]oracleOp, len(b.Operations))
	for i, op := range b.Operations {
		ops[i] = toOracleOp(op)
	}
	return oracleBundle{
		Prefix:     b.Prefix,
		Operations: ops,
	}
}

func validationErrorKindWire(err error) string {
	ve, ok := errors.AsType[*crdt.ValidationError](err)
	if !ok {
		return "unknown_non_validation_error"
	}
	switch ve.Kind {
	case crdt.ErrPrefixMismatch:
		return "prefix_mismatch"
	case crdt.ErrConflictingDuplicateOpID:
		return "conflicting_duplicate_op_id"
	case crdt.ErrTicketIDCollision:
		return "ticket_id_collision"
	case crdt.ErrStructuralViolation:
		return "structural_violation"
	case crdt.ErrUnknownValidation:
		return "unknown_validation"
	}
	return "unknown_validation"
}

func nonNilSlice[T any](xs []T) []T {
	if len(xs) == 0 {
		return []T{}
	}
	return xs
}

func canonicalizeSlotOutcome(o crdt.SlotOutcome) oracleSlotOutcome {
	var winID *string
	if o.WinningEnd != nil {
		winID = new(o.WinningEnd.OpID)
	}
	winPath := slices.Sorted(maps.Keys(o.WinningPathIDs))
	losing := make([]string, len(o.LosingEnds))
	for i, op := range o.LosingEnds {
		losing[i] = op.OpID
	}
	alts := make([]string, len(o.Alternatives))
	for i, op := range o.Alternatives {
		alts[i] = op.OpID
	}
	return oracleSlotOutcome{
		WinningEndOpID:   winID,
		WinningPathOpIDs: nonNilSlice(winPath),
		LosingEndOpIDs:   nonNilSlice(losing),
		AlternativeOpIDs: nonNilSlice(alts),
	}
}

func canonicalizeHistoryPayload(opType crdt.OpType, hp crdt.HistoryPayload) map[string]any {
	out := make(map[string]any)
	switch opType {
	case crdt.OpTicketCreate:
		out["title"] = hp.Title
		out["description"] = hp.Description
		out["acceptance_criteria"] = hp.AcceptanceCriteria
		out["priority"] = string(hp.Priority)
		out["state"] = string(hp.State)
		if hp.Parent != nil {
			out["parent"] = *hp.Parent
		} else {
			out["parent"] = nil
		}
	case crdt.OpFieldUpdate:
		out["field"] = string(hp.Field)
		if hp.FieldValue != nil {
			out["value"] = *hp.FieldValue
		} else {
			out["value"] = nil
		}
	case crdt.OpStateSet:
		out["state"] = string(hp.State)
	case crdt.OpTicketDelete:
		out["observed_leaf_ops"] = []any{}
	case crdt.OpLabelSet:
		out["key"] = hp.LabelKey
		out["value"] = hp.LabelValue
	case crdt.OpLabelRemove:
		out["key"] = hp.LabelKey
	case crdt.OpBlockingSet:
		out["target_id"] = hp.TargetID
		out["direction"] = hp.Direction
	case crdt.OpRelatedSet:
		out["target_id"] = hp.TargetID
		out["state"] = hp.RelState
	case crdt.OpCommentAdd:
		out["comment_id"] = hp.CommentID
		out["body"] = hp.CommentBody
		obs := make([]any, len(hp.ObservedSlotOps))
		for i, s := range hp.ObservedSlotOps {
			obs[i] = s
		}
		out["observed_slot_ops"] = obs
	case crdt.OpBranchDismiss:
		out["dismissed_op_id"] = hp.DismissedOpID
	}
	return out
}

func canonicalizeReducedState(rs crdt.ReducedState) *oracleReducedState {
	known := nonNilSlice(slices.Sorted(maps.Keys(rs.KnownTicketIDs)))
	deleted := nonNilSlice(slices.Sorted(maps.Keys(rs.DeletedTickets)))
	dismissed := nonNilSlice(slices.Sorted(maps.Keys(rs.DismissedOpIDs)))

	closeKeys := slices.Sorted(maps.Keys(rs.EarliestCloseOps))
	earliestClose := make([]oracleEarliestCloseEntry, 0, len(closeKeys))
	for _, tid := range closeKeys {
		earliestClose = append(earliestClose, oracleEarliestCloseEntry{
			TicketID: tid,
			OpID:     rs.EarliestCloseOps[tid].OpID,
		})
	}

	activeBlocked := make([][]string, len(rs.ActiveBlockedBy))
	for i, p := range rs.ActiveBlockedBy {
		activeBlocked[i] = []string{p[0], p[1]}
	}
	activeRelated := make([][]string, len(rs.ActiveRelated))
	for i, p := range rs.ActiveRelated {
		activeRelated[i] = []string{p[0], p[1]}
	}

	pairCmp := func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	}

	blockingKeys := slices.Collect(maps.Keys(rs.BlockingSlots))
	slices.SortFunc(blockingKeys, pairCmp)
	blockingSlots := make([]oraclePairSlotEntry, 0, len(blockingKeys))
	for _, ep := range blockingKeys {
		blockingSlots = append(blockingSlots, oraclePairSlotEntry{
			Endpoints: []string{ep[0], ep[1]},
			Outcome:   canonicalizeSlotOutcome(rs.BlockingSlots[ep]),
		})
	}

	relatedKeys := slices.Collect(maps.Keys(rs.RelatedSlots))
	slices.SortFunc(relatedKeys, pairCmp)
	relatedSlots := make([]oraclePairSlotEntry, 0, len(relatedKeys))
	for _, ep := range relatedKeys {
		relatedSlots = append(relatedSlots, oraclePairSlotEntry{
			Endpoints: []string{ep[0], ep[1]},
			Outcome:   canonicalizeSlotOutcome(rs.RelatedSlots[ep]),
		})
	}

	ticketIDs := slices.Sorted(maps.Keys(rs.Tickets))
	tickets := make([]oracleMaterializedTicket, 0, len(ticketIDs))
	for _, tid := range ticketIDs {
		mt := rs.Tickets[tid]

		labelLowerKeys := slices.Sorted(maps.Keys(mt.LabelKeysLower))
		labels := make([]oracleReducedLabel, 0, len(labelLowerKeys))
		for _, kl := range labelLowerKeys {
			origKey := mt.LabelKeysLower[kl]
			labels = append(labels, oracleReducedLabel{
				KeyLower: kl,
				Key:      origKey,
				Value:    mt.Labels[origKey],
			})
		}

		comments := make([]oracleReducedComment, len(mt.Comments))
		for i, c := range mt.Comments {
			comments[i] = oracleReducedComment{
				CommentID:             c.CommentID,
				OpID:                  c.OpID,
				Author:                c.Author,
				Body:                  c.Body,
				CreatedAtMS:           c.CreatedAtMS,
				ObservedSlotOps:       nonNilSlice(c.ObservedSlotOps),
				PossiblyDivergedSlots: nonNilSlice(c.PossiblyDivergedSlots),
			}
		}

		history := make([]oracleHistoryEntry, len(mt.AuditHistory))
		for i, h := range mt.AuditHistory {
			history[i] = oracleHistoryEntry{
				OpID:       h.OpID,
				Author:     h.Author,
				WallTimeMS: h.WallTimeMS,
				OpType:     string(h.OpType),
				Payload:    canonicalizeHistoryPayload(h.OpType, h.Payload),
			}
		}

		labelSlotKeys := slices.Sorted(maps.Keys(mt.LabelSlots))
		labelSlots := make([]oracleLabelSlotEntry, 0, len(labelSlotKeys))
		for _, kl := range labelSlotKeys {
			labelSlots = append(labelSlots, oracleLabelSlotEntry{
				KeyLower: kl,
				Outcome:  canonicalizeSlotOutcome(mt.LabelSlots[kl]),
			})
		}

		tickets = append(tickets, oracleMaterializedTicket{
			TicketID:           mt.TicketID,
			CreateOpID:         mt.CreateOpID,
			Author:             mt.Author,
			CreatedAtMS:        mt.CreatedAtMS,
			Title:              mt.Title,
			Description:        mt.Description,
			AcceptanceCriteria: mt.AcceptanceCriteria,
			Priority:           string(mt.Priority),
			State:              string(mt.State),
			Parent:             mt.Parent,
			Labels:             labels,
			BlockedBy:          nonNilSlice(mt.BlockedBy),
			Blocks:             nonNilSlice(mt.Blocks),
			RelatedTo:          nonNilSlice(mt.RelatedTo),
			Comments:           comments,
			AuditHistory:       history,
			FieldSlots: oracleScalarFieldSlots{
				Title:              canonicalizeSlotOutcome(mt.FieldSlots[crdt.FieldTitle]),
				Description:        canonicalizeSlotOutcome(mt.FieldSlots[crdt.FieldDescription]),
				AcceptanceCriteria: canonicalizeSlotOutcome(mt.FieldSlots[crdt.FieldAcceptanceCriteria]),
				Priority:           canonicalizeSlotOutcome(mt.FieldSlots[crdt.FieldPriority]),
				Parent:             canonicalizeSlotOutcome(mt.FieldSlots[crdt.FieldParent]),
			},
			StateSlot:  canonicalizeSlotOutcome(mt.StateSlot),
			LabelSlots: labelSlots,
		})
	}

	return &oracleReducedState{
		KnownTicketIDs:   known,
		DeletedTicketIDs: deleted,
		DismissedOpIDs:   dismissed,
		EarliestCloseOps: earliestClose,
		ActiveBlockedBy:  activeBlocked,
		ActiveRelated:    activeRelated,
		BlockingSlots:    blockingSlots,
		RelatedSlots:     relatedSlots,
		Tickets:          tickets,
	}
}

func evaluateGoBundle(b crdt.Bundle) oracleResponse {
	deduped, err := crdt.ValidateBundle(b)
	if err != nil {
		kind := validationErrorKindWire(err)
		return oracleResponse{
			Valid:     false,
			ErrorKind: new(kind),
			State:     nil,
		}
	}
	rs := crdt.Reduce(deduped)
	return oracleResponse{
		Valid: true,
		State: canonicalizeReducedState(rs),
	}
}

func evaluateGoMerge(bundles []crdt.Bundle) oracleResponse {
	_, deduped, err := crdt.ValidateMergeUnion(bundles...)
	if err != nil {
		kind := validationErrorKindWire(err)
		return oracleResponse{
			Valid:     false,
			ErrorKind: new(kind),
			State:     nil,
		}
	}
	rs := crdt.Reduce(deduped)
	return oracleResponse{
		Valid: true,
		State: canonicalizeReducedState(rs),
	}
}

// normalizeResponseForComparison zeroes diagnostic error_message text so diffs compare
// exact validity, exact error_kind, and full canonical reduced state.
func normalizeResponseForComparison(r oracleResponse) oracleResponse {
	r.ErrorMessage = nil
	return r
}

func assertOracleAgreement(t testing.TB, label string, wantOracle, gotGo oracleResponse) {
	t.Helper()
	want := normalizeResponseForComparison(wantOracle)
	got := normalizeResponseForComparison(gotGo)
	if diff := cmp.Diff(want, got); diff != "" {
		var oracleMsg string
		if wantOracle.ErrorMessage != nil {
			oracleMsg = *wantOracle.ErrorMessage
		}
		t.Fatalf("%s: Lean oracle vs Go mismatch (oracle_msg=%q) (-lean +go):\n%s", label, oracleMsg, diff)
	}
}

// --- Randomized valid Causal Tree generator ---

type randomSource interface {
	IntN(n int) int
}

type generatedHistory struct {
	prefix   string
	replicas []string
	tickets  []string
	ops      []crdt.Operation
}

func crockfordID(prefix string, idx int) string {
	const alpha = crdt.CrockfordAlphabet
	buf := make([]byte, 6)
	v := idx
	for i := 5; i >= 0; i-- {
		buf[i] = alpha[v%len(alpha)]
		v /= len(alpha)
	}
	return prefix + "-" + string(buf)
}

func generateValidHistory(rng randomSource, prefix string, numTickets, numReplicas, numOps int) generatedHistory {
	replicas := make([]string, numReplicas)
	for i := range numReplicas {
		replicas[i] = fmt.Sprintf("rep-%d", i+1)
	}
	authors := []string{"alice", "bob", "carol", "dave"}
	priorities := []crdt.Priority{
		crdt.PriorityP0, crdt.PriorityP1, crdt.PriorityP2, crdt.PriorityP3, crdt.PriorityP4,
	}
	labelVariants := [][]string{
		{"env", "Env", "ENV"},
		{"priority-tag", "Priority-Tag", "PRIORITY-TAG"},
		{"team", "Team", "TEAM"},
		{"area", "AREA", "Area"},
	}
	labelValues := []string{"prod", "staging", "dev", "core", "edge", "alpha"}

	ops := make([]crdt.Operation, 0, numTickets+numOps)
	opByID := make(map[string]crdt.Operation)

	// Per-ticket tracking for valid parent selection.
	createOpByTicket := make(map[string]crdt.Operation)
	fieldOps := make(map[string]map[crdt.FieldName][]crdt.Operation)
	stateOps := make(map[string][]crdt.Operation) // non-closed state ops + create
	labelSetOps := make(map[string]map[string][]crdt.Operation)
	labelRemOps := make(map[string]map[string][]crdt.Operation)
	allTicketOps := make(map[string][]crdt.Operation) // non-delete, non-dismiss ops touching ticket
	slotWritersByTicket := make(map[string][]crdt.Operation)
	dismissableOps := make([]crdt.Operation, 0)
	dismissedTargets := make([]crdt.Operation, 0)

	// Pair-scoped tracking.
	blockingOps := make(map[[2]string][]crdt.Operation)
	relatedOps := make(map[[2]string][]crdt.Operation)

	opSeq := 0
	nextOpID := func(rep string) string {
		opSeq++
		return fmt.Sprintf("op-%s-%04d", rep, opSeq)
	}

	// Pick an HLC strictly greater than minHLC while deliberately creating occasional
	// HLC ties with unrelated operations across replicas.
	pickHLC := func(minHLC crdt.HLC) crdt.HLC {
		switch rng.IntN(4) {
		case 0:
			// Tight logical counter bump (encourages HLC ties across concurrent branches).
			return crdt.HLC{PhysicalMS: minHLC.PhysicalMS, LogicalCounter: minHLC.LogicalCounter + 1}
		case 1:
			// Exact next millisecond, logical 0.
			return crdt.HLC{PhysicalMS: minHLC.PhysicalMS + 1, LogicalCounter: 0}
		case 2:
			// Small physical jump.
			return crdt.HLC{PhysicalMS: minHLC.PhysicalMS + uint64(1+rng.IntN(5)), LogicalCounter: uint64(rng.IntN(3))}
		default:
			// Larger physical jump.
			return crdt.HLC{PhysicalMS: minHLC.PhysicalMS + uint64(10+rng.IntN(40)), LogicalCounter: 0}
		}
	}

	addOp := func(op crdt.Operation) {
		ops = append(ops, op)
		opByID[op.OpID] = op
	}

	tickets := make([]string, numTickets)
	for i := range numTickets {
		tid := crockfordID(prefix, i+1)
		tickets[i] = tid
		fieldOps[tid] = make(map[crdt.FieldName][]crdt.Operation)
		labelSetOps[tid] = make(map[string][]crdt.Operation)
		labelRemOps[tid] = make(map[string][]crdt.Operation)

		rep := replicas[rng.IntN(len(replicas))]
		hlc := crdt.HLC{PhysicalMS: uint64(1000 + rng.IntN(5)), LogicalCounter: uint64(rng.IntN(2))}
		initState := crdt.StateOpen
		if rng.IntN(4) == 0 {
			initState = crdt.StateDeferred
		}
		var initParent *string
		if i > 0 && rng.IntN(3) == 0 {
			initParent = new(tickets[rng.IntN(i)])
		}
		tc := crdt.Operation{
			OpID:       nextOpID(rep),
			ReplicaID:  rep,
			HLC:        hlc,
			WallTimeMS: hlc.PhysicalMS,
			Author:     authors[rng.IntN(len(authors))],
			TicketID:   tid,
			OpType:     crdt.OpTicketCreate,
			Payload: crdt.Payload{
				Title:              fmt.Sprintf("Ticket %d", i+1),
				Description:        fmt.Sprintf("Initial description %d", i+1),
				AcceptanceCriteria: fmt.Sprintf("Initial AC %d", i+1),
				Priority:           priorities[rng.IntN(len(priorities))],
				State:              initState,
				Parent:             initParent,
			},
		}
		addOp(tc)
		createOpByTicket[tid] = tc
		stateOps[tid] = append(stateOps[tid], tc)
		allTicketOps[tid] = append(allTicketOps[tid], tc)
	}

	isAncestorOrSelf := func(ancestorID, nodeID string) bool {
		cur := nodeID
		for {
			if cur == ancestorID {
				return true
			}
			op, ok := opByID[cur]
			if !ok || op.CausalParent == nil {
				return false
			}
			cur = *op.CausalParent
		}
	}

	allFields := []crdt.FieldName{
		crdt.FieldTitle,
		crdt.FieldDescription,
		crdt.FieldAcceptanceCriteria,
		crdt.FieldPriority,
		crdt.FieldParent,
	}

	commentCounters := make(map[string]int)

	for range numOps {
		rep := replicas[rng.IntN(len(replicas))]
		author := authors[rng.IntN(len(authors))]
		tid := tickets[rng.IntN(len(tickets))]
		tc := createOpByTicket[tid]

		// Weighted op selection ensuring all 10 op types and tricky interactions appear frequently.
		roll := rng.IntN(100)
		switch {
		case roll < 22:
			// field_update (including multi-way forks and chains, plus attaching under dismissed nodes).
			fn := allFields[rng.IntN(len(allFields))]
			parents := append([]crdt.Operation{tc}, fieldOps[tid][fn]...)
			parent := parents[rng.IntN(len(parents))]
			hlc := pickHLC(parent.HLC)

			var fv *string
			switch fn {
			case crdt.FieldTitle:
				fv = new(fmt.Sprintf("Title-%d-%s", opSeq, rep))
			case crdt.FieldDescription:
				fv = new(fmt.Sprintf("Desc-%d", opSeq))
			case crdt.FieldAcceptanceCriteria:
				fv = new(fmt.Sprintf("AC-%d", opSeq))
			case crdt.FieldPriority:
				fv = new(string(priorities[rng.IntN(len(priorities))]))
			case crdt.FieldParent:
				if len(tickets) > 1 && rng.IntN(3) != 0 {
					for {
						cand := tickets[rng.IntN(len(tickets))]
						if cand != tid {
							fv = new(cand)
							break
						}
					}
				}
			}

			op := crdt.Operation{
				OpID:         nextOpID(rep),
				CausalParent: new(parent.OpID),
				ReplicaID:    rep,
				HLC:          hlc,
				WallTimeMS:   hlc.PhysicalMS,
				Author:       author,
				TicketID:     tid,
				OpType:       crdt.OpFieldUpdate,
				Payload: crdt.Payload{
					Field:      fn,
					FieldValue: fv,
				},
			}
			addOp(op)
			fieldOps[tid][fn] = append(fieldOps[tid][fn], op)
			allTicketOps[tid] = append(allTicketOps[tid], op)
			slotWritersByTicket[tid] = append(slotWritersByTicket[tid], op)
			dismissableOps = append(dismissableOps, op)

		case roll < 36:
			// state_set (open / deferred / closed, allowing concurrent closed ops with HLC ties!).
			parents := stateOps[tid]
			parent := parents[rng.IntN(len(parents))]
			hlc := pickHLC(parent.HLC)
			var nextState crdt.State
			switch rng.IntN(5) {
			case 0, 1:
				nextState = crdt.StateOpen
			case 2, 3:
				nextState = crdt.StateDeferred
			default:
				nextState = crdt.StateClosed
			}
			op := crdt.Operation{
				OpID:         nextOpID(rep),
				CausalParent: new(parent.OpID),
				ReplicaID:    rep,
				HLC:          hlc,
				WallTimeMS:   hlc.PhysicalMS,
				Author:       author,
				TicketID:     tid,
				OpType:       crdt.OpStateSet,
				Payload:      crdt.Payload{State: nextState},
			}
			addOp(op)
			if nextState != crdt.StateClosed {
				stateOps[tid] = append(stateOps[tid], op)
			}
			allTicketOps[tid] = append(allTicketOps[tid], op)
			slotWritersByTicket[tid] = append(slotWritersByTicket[tid], op)
			dismissableOps = append(dismissableOps, op)

		case roll < 52:
			// label_set or label_remove with mixed ASCII casing.
			group := labelVariants[rng.IntN(len(labelVariants))]
			lowerKey := group[0]
			origKey := group[rng.IntN(len(group))]
			existingSets := labelSetOps[tid][lowerKey]
			existingRems := labelRemOps[tid][lowerKey]

			if len(existingSets) > 0 && rng.IntN(3) == 0 {
				// label_remove (parent must be a label_set for the same folded key).
				parent := existingSets[rng.IntN(len(existingSets))]
				hlc := pickHLC(parent.HLC)
				op := crdt.Operation{
					OpID:         nextOpID(rep),
					CausalParent: new(parent.OpID),
					ReplicaID:    rep,
					HLC:          hlc,
					WallTimeMS:   hlc.PhysicalMS,
					Author:       author,
					TicketID:     tid,
					OpType:       crdt.OpLabelRemove,
					Payload:      crdt.Payload{LabelKey: origKey},
				}
				addOp(op)
				labelRemOps[tid][lowerKey] = append(labelRemOps[tid][lowerKey], op)
				allTicketOps[tid] = append(allTicketOps[tid], op)
				slotWritersByTicket[tid] = append(slotWritersByTicket[tid], op)
				dismissableOps = append(dismissableOps, op)
			} else {
				// label_set (parent may be ticket_create, label_set, or label_remove).
				parents := make([]crdt.Operation, 0, 1+len(existingSets)+len(existingRems))
				parents = append(parents, tc)
				parents = append(parents, existingSets...)
				parents = append(parents, existingRems...)
				parent := parents[rng.IntN(len(parents))]
				hlc := pickHLC(parent.HLC)
				op := crdt.Operation{
					OpID:         nextOpID(rep),
					CausalParent: new(parent.OpID),
					ReplicaID:    rep,
					HLC:          hlc,
					WallTimeMS:   hlc.PhysicalMS,
					Author:       author,
					TicketID:     tid,
					OpType:       crdt.OpLabelSet,
					Payload: crdt.Payload{
						LabelKey:   origKey,
						LabelValue: labelValues[rng.IntN(len(labelValues))],
					},
				}
				addOp(op)
				labelSetOps[tid][lowerKey] = append(labelSetOps[tid][lowerKey], op)
				allTicketOps[tid] = append(allTicketOps[tid], op)
				slotWritersByTicket[tid] = append(slotWritersByTicket[tid], op)
				dismissableOps = append(dismissableOps, op)
			}

		case roll < 64 && len(tickets) >= 2:
			// blocking_set.
			iA := rng.IntN(len(tickets))
			iB := rng.IntN(len(tickets) - 1)
			if iB >= iA {
				iB++
			}
			tA, tB := tickets[iA], tickets[iB]
			if tA > tB {
				tA, tB = tB, tA
			}
			pair := [2]string{tA, tB}
			existing := blockingOps[pair]

			minHLC := createOpByTicket[tA].HLC
			if crdt.CompareHLC(createOpByTicket[tB].HLC, minHLC) > 0 {
				minHLC = createOpByTicket[tB].HLC
			}

			var parentID *string
			var dir crdt.BlockingDirection
			if len(existing) == 0 || rng.IntN(4) == 0 {
				// Root blocking_set (cannot be "none").
				if rng.IntN(2) == 0 {
					dir = crdt.BlockingABlockedByB
				} else {
					dir = crdt.BlockingBBlockedByA
				}
			} else {
				parent := existing[rng.IntN(len(existing))]
				parentID = new(parent.OpID)
				if crdt.CompareHLC(parent.HLC, minHLC) > 0 {
					minHLC = parent.HLC
				}
				// Must differ from parent direction.
				candidates := make([]crdt.BlockingDirection, 0, 2)
				for _, d := range []crdt.BlockingDirection{
					crdt.BlockingNone, crdt.BlockingABlockedByB, crdt.BlockingBBlockedByA,
				} {
					if d != parent.Payload.BlockingDirection {
						candidates = append(candidates, d)
					}
				}
				dir = candidates[rng.IntN(len(candidates))]
			}

			hlc := pickHLC(minHLC)
			op := crdt.Operation{
				OpID:         nextOpID(rep),
				CausalParent: parentID,
				ReplicaID:    rep,
				HLC:          hlc,
				WallTimeMS:   hlc.PhysicalMS,
				Author:       author,
				Endpoints:    pair,
				OpType:       crdt.OpBlockingSet,
				Payload:      crdt.Payload{BlockingDirection: dir},
			}
			addOp(op)
			blockingOps[pair] = append(blockingOps[pair], op)
			allTicketOps[tA] = append(allTicketOps[tA], op)
			allTicketOps[tB] = append(allTicketOps[tB], op)
			slotWritersByTicket[tA] = append(slotWritersByTicket[tA], op)
			slotWritersByTicket[tB] = append(slotWritersByTicket[tB], op)
			dismissableOps = append(dismissableOps, op)

		case roll < 75 && len(tickets) >= 2:
			// related_set.
			iA := rng.IntN(len(tickets))
			iB := rng.IntN(len(tickets) - 1)
			if iB >= iA {
				iB++
			}
			tA, tB := tickets[iA], tickets[iB]
			if tA > tB {
				tA, tB = tB, tA
			}
			pair := [2]string{tA, tB}
			existing := relatedOps[pair]

			minHLC := createOpByTicket[tA].HLC
			if crdt.CompareHLC(createOpByTicket[tB].HLC, minHLC) > 0 {
				minHLC = createOpByTicket[tB].HLC
			}

			var parentID *string
			var relState crdt.RelatedState
			if len(existing) == 0 || rng.IntN(4) == 0 {
				relState = crdt.RelatedPresent
			} else {
				parent := existing[rng.IntN(len(existing))]
				parentID = new(parent.OpID)
				if crdt.CompareHLC(parent.HLC, minHLC) > 0 {
					minHLC = parent.HLC
				}
				if parent.Payload.RelatedState == crdt.RelatedPresent {
					relState = crdt.RelatedAbsent
				} else {
					relState = crdt.RelatedPresent
				}
			}

			hlc := pickHLC(minHLC)
			op := crdt.Operation{
				OpID:         nextOpID(rep),
				CausalParent: parentID,
				ReplicaID:    rep,
				HLC:          hlc,
				WallTimeMS:   hlc.PhysicalMS,
				Author:       author,
				Endpoints:    pair,
				OpType:       crdt.OpRelatedSet,
				Payload:      crdt.Payload{RelatedState: relState},
			}
			addOp(op)
			relatedOps[pair] = append(relatedOps[pair], op)
			allTicketOps[tA] = append(allTicketOps[tA], op)
			allTicketOps[tB] = append(allTicketOps[tB], op)
			slotWritersByTicket[tA] = append(slotWritersByTicket[tA], op)
			slotWritersByTicket[tB] = append(slotWritersByTicket[tB], op)
			dismissableOps = append(dismissableOps, op)

		case roll < 88:
			// comment_add (with optional observed_slot_ops, occasional duplicate comment_id,
			// and occasional shared wall_time_ms to stress sort tie-breaking).
			writers := slotWritersByTicket[tid]
			minHLC := tc.HLC
			obsSet := make(map[string]bool)
			if len(writers) > 0 {
				count := rng.IntN(min(len(writers), 4) + 1)
				for range count {
					w := writers[rng.IntN(len(writers))]
					obsSet[w.OpID] = true
					if crdt.CompareHLC(w.HLC, minHLC) > 0 {
						minHLC = w.HLC
					}
				}
			}
			obs := slices.Sorted(maps.Keys(obsSet))
			hlc := pickHLC(minHLC)

			var cid string
			if commentCounters[tid] > 0 && rng.IntN(6) == 0 {
				// Duplicate comment_id on another op to exercise smallest-stamp deduplication.
				cid = fmt.Sprintf("%s-c%06d", tid, 1+rng.IntN(commentCounters[tid]))
			} else {
				commentCounters[tid]++
				cid = fmt.Sprintf("%s-c%06d", tid, commentCounters[tid])
			}
			wallMS := hlc.PhysicalMS
			if rng.IntN(4) == 0 {
				// Force wall_time_ms collision to exercise stamp tie-breaker in comment sort.
				wallMS = 1500
			}

			op := crdt.Operation{
				OpID:         nextOpID(rep),
				CausalParent: new(tc.OpID),
				ReplicaID:    rep,
				HLC:          hlc,
				WallTimeMS:   wallMS,
				Author:       author,
				TicketID:     tid,
				OpType:       crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:       cid,
					CommentBody:     fmt.Sprintf("Comment %d on %s", opSeq, tid),
					ObservedSlotOps: obs,
				},
			}
			addOp(op)
			allTicketOps[tid] = append(allTicketOps[tid], op)
			dismissableOps = append(dismissableOps, op)

		case roll < 95 && len(dismissableOps) > 0:
			// branch_dismiss targeting a slot-writer or comment_add.
			target := dismissableOps[rng.IntN(len(dismissableOps))]
			hlc := pickHLC(target.HLC)
			op := crdt.Operation{
				OpID:         nextOpID(rep),
				CausalParent: new(target.OpID),
				ReplicaID:    rep,
				HLC:          hlc,
				WallTimeMS:   hlc.PhysicalMS,
				Author:       author,
				OpType:       crdt.OpBranchDismiss,
			}
			addOp(op)
			dismissedTargets = append(dismissedTargets, target)

		default:
			// ticket_delete (only delete at most half the tickets so plenty stay materialized).
			if numTickets <= 1 || rng.IntN(3) != 0 {
				continue
			}
			// Parent must be ticket_create or any state_set (including closed).
			delParents := make([]crdt.Operation, 0)
			for _, op := range allTicketOps[tid] {
				if op.OpType == crdt.OpTicketCreate || op.OpType == crdt.OpStateSet {
					delParents = append(delParents, op)
				}
			}
			parent := delParents[rng.IntN(len(delParents))]

			// Find at least one op in allTicketOps[tid] whose ancestor-or-self includes parent.
			covering := make([]crdt.Operation, 0)
			for _, cand := range allTicketOps[tid] {
				if isAncestorOrSelf(parent.OpID, cand.OpID) {
					covering = append(covering, cand)
				}
			}
			chosenLeaf := covering[rng.IntN(len(covering))]
			leafSet := map[string]bool{chosenLeaf.OpID: true}
			minHLC := parent.HLC
			if crdt.CompareHLC(chosenLeaf.HLC, minHLC) > 0 {
				minHLC = chosenLeaf.HLC
			}
			extra := rng.IntN(min(len(allTicketOps[tid]), 3) + 1)
			for range extra {
				cand := allTicketOps[tid][rng.IntN(len(allTicketOps[tid]))]
				leafSet[cand.OpID] = true
				if crdt.CompareHLC(cand.HLC, minHLC) > 0 {
					minHLC = cand.HLC
				}
			}
			leaves := slices.Sorted(maps.Keys(leafSet))
			hlc := pickHLC(minHLC)

			op := crdt.Operation{
				OpID:         nextOpID(rep),
				CausalParent: new(parent.OpID),
				ReplicaID:    rep,
				HLC:          hlc,
				WallTimeMS:   hlc.PhysicalMS,
				Author:       author,
				TicketID:     tid,
				OpType:       crdt.OpTicketDelete,
				Payload:      crdt.Payload{ObservedLeafOps: leaves},
			}
			addOp(op)
		}
	}

	// Occasionally append a follow-up child beneath a previously dismissed slot op
	// to exercise branch_dismiss re-surfacing (NPB1-REDUCE-008).
	if len(dismissedTargets) > 0 && rng.IntN(2) == 0 {
		target := dismissedTargets[rng.IntN(len(dismissedTargets))]
		rep := replicas[rng.IntN(len(replicas))]
		if target.OpType == crdt.OpFieldUpdate && target.Payload.Field == crdt.FieldTitle {
			hlc := pickHLC(target.HLC)
			addOp(crdt.Operation{
				OpID:         nextOpID(rep),
				CausalParent: new(target.OpID),
				ReplicaID:    rep,
				HLC:          hlc,
				WallTimeMS:   hlc.PhysicalMS,
				Author:       authors[0],
				TicketID:     target.TicketID,
				OpType:       crdt.OpFieldUpdate,
				Payload: crdt.Payload{
					Field:      crdt.FieldTitle,
					FieldValue: new(fmt.Sprintf("Resurfaced-%d", opSeq)),
				},
			})
		}
	}

	return generatedHistory{
		prefix:   prefix,
		replicas: replicas,
		tickets:  tickets,
		ops:      ops,
	}
}

// splitHistoryIntoSelfContainedBundles partitions a valid history into N individually valid,
// self-contained bundles by taking the causal/reference closure of each replica's operations.
func splitHistoryIntoSelfContainedBundles(rng randomSource, hist generatedHistory, numBundles int) []crdt.Bundle {
	opByID := make(map[string]crdt.Operation, len(hist.ops))
	createByTicket := make(map[string]crdt.Operation, len(hist.tickets))
	for _, op := range hist.ops {
		opByID[op.OpID] = op
		if op.OpType == crdt.OpTicketCreate {
			createByTicket[op.TicketID] = op
		}
	}

	// Assign each op to a primary bundle bucket based on replica index (or random).
	buckets := make([][]crdt.Operation, numBundles)
	for i, op := range hist.ops {
		idx := i % numBundles
		for rIdx, rep := range hist.replicas {
			if op.ReplicaID == rep {
				idx = rIdx % numBundles
				break
			}
		}
		buckets[idx] = append(buckets[idx], op)
	}

	// Expand each bucket to its causal + endpoint + observed-ref closure so every bundle
	// is individually valid per NPB1-VALID-004.
	bundles := make([]crdt.Bundle, numBundles)
	for bIdx, seedOps := range buckets {
		included := make(map[string]bool)
		queue := slices.Clone(seedOps)
		for len(queue) > 0 {
			op := queue[0]
			queue = queue[1:]
			if included[op.OpID] {
				continue
			}
			included[op.OpID] = true

			enqueueID := func(id string) {
				if !included[id] {
					if dep, ok := opByID[id]; ok {
						queue = append(queue, dep)
					}
				}
			}

			if op.CausalParent != nil {
				enqueueID(*op.CausalParent)
			}
			if op.Endpoints[0] != "" {
				if tc, ok := createByTicket[op.Endpoints[0]]; ok {
					enqueueID(tc.OpID)
				}
			}
			if op.Endpoints[1] != "" {
				if tc, ok := createByTicket[op.Endpoints[1]]; ok {
					enqueueID(tc.OpID)
				}
			}
			for _, lid := range op.Payload.ObservedLeafOps {
				enqueueID(lid)
			}
			for _, rid := range op.Payload.ObservedSlotOps {
				enqueueID(rid)
			}
		}

		bOps := make([]crdt.Operation, 0, len(included))
		for _, op := range hist.ops {
			if included[op.OpID] {
				bOps = append(bOps, op)
			}
		}
		// Shuffle and optionally inject an identical duplicate op (NPB1-VALID-003).
		shuffleOps(rng, bOps)
		if len(bOps) > 0 && rng.IntN(2) == 0 {
			bOps = append(bOps, cloneOp(bOps[rng.IntN(len(bOps))]))
		}
		bundles[bIdx] = crdt.Bundle{
			Version:    1,
			Prefix:     hist.prefix,
			Operations: bOps,
		}
	}
	return bundles
}

func shuffleOps(rng randomSource, ops []crdt.Operation) {
	for i := len(ops) - 1; i > 0; i-- {
		j := rng.IntN(i + 1)
		ops[i], ops[j] = ops[j], ops[i]
	}
}

func cloneOp(op crdt.Operation) crdt.Operation {
	out := op
	if op.CausalParent != nil {
		out.CausalParent = new(*op.CausalParent)
	}
	if op.Payload.Parent != nil {
		out.Payload.Parent = new(*op.Payload.Parent)
	}
	if op.Payload.FieldValue != nil {
		out.Payload.FieldValue = new(*op.Payload.FieldValue)
	}
	out.Payload.ObservedLeafOps = slices.Clone(op.Payload.ObservedLeafOps)
	out.Payload.ObservedSlotOps = slices.Clone(op.Payload.ObservedSlotOps)
	return out
}

func cloneBundle(b crdt.Bundle) crdt.Bundle {
	ops := make([]crdt.Operation, len(b.Operations))
	for i, op := range b.Operations {
		ops[i] = cloneOp(op)
	}
	return crdt.Bundle{
		Version:    b.Version,
		Prefix:     b.Prefix,
		Operations: ops,
	}
}

// --- Differential Test Suites ---

func TestDifferentialCRDT_RandomizedValidBundles(t *testing.T) {
	t.Parallel()

	// Given 120 randomized multi-replica valid Causal Trees (with shuffled orders and identical duplicates).
	const numCases = 120
	bundles := make([]crdt.Bundle, numCases)
	requests := make([]oracleRequest, numCases)
	for seed := range numCases {
		rng := rand.New(rand.NewPCG(uint64(seed+1), 0x9e3779b97f4a7c15))
		numTickets := 1 + rng.IntN(5)
		numReplicas := 2 + rng.IntN(4)
		numOps := 10 + rng.IntN(50)
		hist := generateValidHistory(rng, "NP", numTickets, numReplicas, numOps)

		ops := slices.Clone(hist.ops)
		if len(ops) > 0 && seed%3 == 0 {
			// Inject identical duplicate op to verify NPB1-VALID-003 deduplication.
			ops = append(ops, cloneOp(ops[rng.IntN(len(ops))]))
		}
		shuffleOps(rng, ops)

		b := crdt.Bundle{Version: 1, Prefix: "NP", Operations: ops}
		bundles[seed] = b
		ob := toOracleBundle(b)
		requests[seed] = oracleRequest{Mode: "bundle", Bundle: &ob}
	}

	// When evaluated by both Lean crdt-oracle and Go crdt.ValidateBundle + crdt.Reduce.
	oracleResps := runOracleBatch(t, requests)

	// Then every randomized case is valid and agrees exactly on full reduced state.
	for i, b := range bundles {
		gotGo := evaluateGoBundle(b)
		if !oracleResps[i].Valid {
			t.Fatalf("seed %d: generator produced invalid bundle according to Lean oracle: kind=%v msg=%v",
				i, oracleResps[i].ErrorKind, oracleResps[i].ErrorMessage)
		}
		assertOracleAgreement(t, fmt.Sprintf("randomized-bundle-seed-%d", i), oracleResps[i], gotGo)
	}

	// Permutation invariance spot-check: reverse op order on first 20 bundles and confirm identical output.
	permRequests := make([]oracleRequest, 20)
	permBundles := make([]crdt.Bundle, 20)
	for i := range 20 {
		rev := cloneBundle(bundles[i])
		slices.Reverse(rev.Operations)
		permBundles[i] = rev
		ob := toOracleBundle(rev)
		permRequests[i] = oracleRequest{Mode: "bundle", Bundle: &ob}
	}
	permOracleResps := runOracleBatch(t, permRequests)
	for i := range 20 {
		gotPermGo := evaluateGoBundle(permBundles[i])
		assertOracleAgreement(t, fmt.Sprintf("perm-bundle-seed-%d", i), permOracleResps[i], gotPermGo)
		assertOracleAgreement(t, fmt.Sprintf("perm-invariance-seed-%d", i), oracleResps[i], gotPermGo)
	}
}

func TestDifferentialCRDT_RandomizedMergeUnions(t *testing.T) {
	t.Parallel()

	// Given 60 multi-replica histories split into 2-4 individually valid, self-contained bundles.
	const numCases = 60
	bundleSets := make([][]crdt.Bundle, numCases)
	requests := make([]oracleRequest, numCases)
	revRequests := make([]oracleRequest, numCases)

	for seed := range numCases {
		rng := rand.New(rand.NewPCG(uint64(seed+1000), 0xbf58476d1ce4e5b9))
		numTickets := 2 + rng.IntN(4)
		numReplicas := 2 + rng.IntN(3)
		numOps := 15 + rng.IntN(45)
		hist := generateValidHistory(rng, "NP", numTickets, numReplicas, numOps)

		numBundles := 2 + rng.IntN(3)
		bs := splitHistoryIntoSelfContainedBundles(rng, hist, numBundles)
		bundleSets[seed] = bs

		obs := make([]oracleBundle, len(bs))
		for j, b := range bs {
			obs[j] = toOracleBundle(b)
		}
		requests[seed] = oracleRequest{Mode: "merge", Bundles: obs}

		revObs := slices.Clone(obs)
		slices.Reverse(revObs)
		revRequests[seed] = oracleRequest{Mode: "merge", Bundles: revObs}
	}

	// When evaluated in forward and reversed bundle order by both Lean crdt-oracle and Go ValidateMergeUnion + Reduce.
	oracleResps := runOracleBatch(t, requests)
	revOracleResps := runOracleBatch(t, revRequests)

	// Then all merges succeed, agree exactly between Go and Lean, and are bundle-order invariant.
	for i, bs := range bundleSets {
		gotGo := evaluateGoMerge(bs)
		if !oracleResps[i].Valid {
			t.Fatalf("merge seed %d: generator produced invalid merge according to Lean oracle: kind=%v msg=%v",
				i, oracleResps[i].ErrorKind, oracleResps[i].ErrorMessage)
		}
		assertOracleAgreement(t, fmt.Sprintf("merge-seed-%d", i), oracleResps[i], gotGo)

		revBS := slices.Clone(bs)
		slices.Reverse(revBS)
		gotRevGo := evaluateGoMerge(revBS)
		assertOracleAgreement(t, fmt.Sprintf("merge-rev-seed-%d", i), revOracleResps[i], gotRevGo)
		assertOracleAgreement(t, fmt.Sprintf("merge-commutativity-seed-%d", i), oracleResps[i], gotRevGo)
	}
}

func TestDifferentialCRDT_TargetedEdgeCases(t *testing.T) {
	t.Parallel()

	// Given hand-crafted adversarial scenarios targeting subtle NPB1-REDUCE-001..009 interactions.
	cases := []struct {
		name   string
		bundle crdt.Bundle
		verify func(t *testing.T, rs *oracleReducedState)
	}{
		{
			name: "hlc_tied_closed_override_and_comment_divergence",
			bundle: crdt.Bundle{
				Version: 1,
				Prefix:  "NP",
				Operations: []crdt.Operation{
					{
						OpID: "op-create-1", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketCreate,
						Payload: crdt.Payload{Title: "T1", Priority: crdt.PriorityP2, State: crdt.StateOpen},
					},
					// Early deferred write strictly before earliest close HLC (2000).
					{
						OpID: "op-defer-early", CausalParent: new("op-create-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 1200, LogicalCounter: 0}, WallTimeMS: 1200,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpStateSet,
						Payload: crdt.Payload{State: crdt.StateDeferred},
					},
					// Two concurrent state_set("closed") ops with identical HLC (tie broken by replica_id).
					{
						OpID: "op-close-b", CausalParent: new("op-create-1"), ReplicaID: "rep-b",
						HLC: crdt.HLC{PhysicalMS: 2000, LogicalCounter: 0}, WallTimeMS: 2000,
						Author: "bob", TicketID: "NP-000001", OpType: crdt.OpStateSet,
						Payload: crdt.Payload{State: crdt.StateClosed},
					},
					{
						OpID: "op-close-a", CausalParent: new("op-create-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 2000, LogicalCounter: 0}, WallTimeMS: 2000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpStateSet,
						Payload: crdt.Payload{State: crdt.StateClosed},
					},
					// Higher-stamp deferred branch overridden by irreversible closed precedence.
					{
						OpID: "op-defer-high", CausalParent: new("op-create-1"), ReplicaID: "rep-z",
						HLC: crdt.HLC{PhysicalMS: 5000, LogicalCounter: 0}, WallTimeMS: 5000,
						Author: "carol", TicketID: "NP-000001", OpType: crdt.OpStateSet,
						Payload: crdt.Payload{State: crdt.StateDeferred},
					},
					// Comment authored BEFORE earliest close HLC with no observed state op -> clean ([]).
					{
						OpID: "op-c-before", CausalParent: new("op-create-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 1500}, WallTimeMS: 1500,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{CommentID: "NP-000001-c000001", CommentBody: "before close"},
					},
					// Comment authored BEFORE earliest close HLC observing non-closed op-defer-early -> isolates Part 1 ("state").
					{
						OpID: "op-c-part1-only", CausalParent: new("op-create-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 1600}, WallTimeMS: 1600,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{
							CommentID: "NP-000001-c000002", CommentBody: "part 1 only before close",
							ObservedSlotOps: []string{"op-defer-early"},
						},
					},
					// Comment authored AT exact earliest close HLC (not strictly earlier) -> clean ([]).
					{
						OpID: "op-c-equal", CausalParent: new("op-create-1"), ReplicaID: "rep-c",
						HLC: crdt.HLC{PhysicalMS: 2000}, WallTimeMS: 2000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{CommentID: "NP-000001-c000003", CommentBody: "at close"},
					},
					// Undismissed comment authored AFTER earliest close HLC without observing close -> isolates Part 2 ("state").
					{
						OpID: "op-c-part2-only", CausalParent: new("op-create-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{CommentID: "NP-000001-c000004", CommentBody: "part 2 only after close"},
					},
					// Separate post-close comment that gets dismissed -> cleared to [].
					{
						OpID: "op-c-after-dismissed", CausalParent: new("op-create-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 3100}, WallTimeMS: 3100,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{CommentID: "NP-000001-c000005", CommentBody: "dismissed after close"},
					},
					// Comment observing op-close-a -> state NOT diverged ([]).
					{
						OpID: "op-c-obs-close", CausalParent: new("op-create-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 6000}, WallTimeMS: 6000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{
							CommentID: "NP-000001-c000006", CommentBody: "saw close",
							ObservedSlotOps: []string{"op-close-a"},
						},
					},
					// Dismiss op-c-after-dismissed -> clears its possibly_diverged_slots without affecting others.
					{
						OpID: "op-dismiss-comment", CausalParent: new("op-c-after-dismissed"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 7000}, WallTimeMS: 7000,
						Author: "alice", OpType: crdt.OpBranchDismiss,
					},
				},
			},
			verify: func(t *testing.T, rs *oracleReducedState) {
				t.Helper()
				if diff := cmp.Diff([]oracleEarliestCloseEntry{{TicketID: "NP-000001", OpID: "op-close-a"}}, rs.EarliestCloseOps); diff != "" {
					t.Fatalf("earliest_close_ops mismatch (-want +got):\n%s", diff)
				}
				if len(rs.Tickets) != 1 {
					t.Fatalf("expected 1 ticket, got %d", len(rs.Tickets))
				}
				mt := rs.Tickets[0]
				if mt.State != "closed" {
					t.Fatalf("expected closed state, got %q", mt.State)
				}
				if len(mt.StateSlot.AlternativeOpIDs) != 0 {
					t.Fatalf("expected state alternatives suppressed on closed ticket, got %v", mt.StateSlot.AlternativeOpIDs)
				}
				gotByComment := make(map[string][]string, len(mt.Comments))
				for _, c := range mt.Comments {
					gotByComment[c.OpID] = c.PossiblyDivergedSlots
				}
				wantByComment := map[string][]string{
					"op-c-before":          {},
					"op-c-part1-only":      {"state"},
					"op-c-equal":           {},
					"op-c-part2-only":      {"state"},
					"op-c-after-dismissed": {},
					"op-c-obs-close":       {},
				}
				if diff := cmp.Diff(wantByComment, gotByComment); diff != "" {
					t.Fatalf("possibly_diverged_slots mismatch (-want +got):\n%s", diff)
				}
			},
		},
		{
			name: "deleted_peer_relationship_asymmetry_and_resurfacing_dismissal",
			bundle: crdt.Bundle{
				Version: 1,
				Prefix:  "NP",
				Operations: []crdt.Operation{
					{
						OpID: "op-create-a", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketCreate,
						Payload: crdt.Payload{Title: "A", Priority: crdt.PriorityP2, State: crdt.StateOpen},
					},
					{
						OpID: "op-create-b", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1}, WallTimeMS: 1000,
						Author: "alice", TicketID: "NP-000002", OpType: crdt.OpTicketCreate,
						Payload: crdt.Payload{Title: "B", Priority: crdt.PriorityP2, State: crdt.StateOpen},
					},
					// Blocking active op, then a child setting direction=none.
					{
						OpID: "op-blk-1", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 2000}, WallTimeMS: 2000,
						Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpBlockingSet,
						Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
					},
					{
						OpID: "op-blk-none", CausalParent: new("op-blk-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 2500}, WallTimeMS: 2500,
						Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpBlockingSet,
						Payload: crdt.Payload{BlockingDirection: crdt.BlockingNone},
					},
					// Related active op + absent child.
					{
						OpID: "op-rel-1", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 2000, LogicalCounter: 1}, WallTimeMS: 2000,
						Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpRelatedSet,
						Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
					},
					{
						OpID: "op-rel-abs", CausalParent: new("op-rel-1"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 2500, LogicalCounter: 1}, WallTimeMS: 2500,
						Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpRelatedSet,
						Payload: crdt.Payload{RelatedState: crdt.RelatedAbsent},
					},
					// Comment observing active blocking/related ops on deleted peer -> diverged!
					{
						OpID: "op-c-active", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{
							CommentID: "NP-000001-c000001", CommentBody: "saw active rels",
							ObservedSlotOps: []string{"op-blk-1", "op-rel-1"},
						},
					},
					// Comment observing inactive none/absent ops on deleted peer -> NOT diverged!
					{
						OpID: "op-c-inactive", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 3100}, WallTimeMS: 3100,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{
							CommentID: "NP-000001-c000002", CommentBody: "saw cleared rels",
							ObservedSlotOps: []string{"op-blk-none", "op-rel-abs"},
						},
					},
					// Delete ticket B.
					{
						OpID: "op-del-b", CausalParent: new("op-create-b"), ReplicaID: "rep-b",
						HLC: crdt.HLC{PhysicalMS: 4000}, WallTimeMS: 4000,
						Author: "bob", TicketID: "NP-000002", OpType: crdt.OpTicketDelete,
						Payload: crdt.Payload{ObservedLeafOps: []string{"op-create-b"}},
					},
					// Fork on title, dismiss losing end, then append child beneath dismissed end (re-surfaces!).
					{
						OpID: "op-title-win", CausalParent: new("op-create-a"), ReplicaID: "rep-z",
						HLC: crdt.HLC{PhysicalMS: 5000}, WallTimeMS: 5000,
						Author: "carol", TicketID: "NP-000001", OpType: crdt.OpFieldUpdate,
						Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Win")},
					},
					{
						OpID: "op-title-lose", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 4500}, WallTimeMS: 4500,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpFieldUpdate,
						Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Lose")},
					},
					{
						OpID: "op-dismiss-lose", CausalParent: new("op-title-lose"), ReplicaID: "rep-z",
						HLC: crdt.HLC{PhysicalMS: 5100}, WallTimeMS: 5100,
						Author: "carol", OpType: crdt.OpBranchDismiss,
					},
					{
						OpID: "op-title-resurface", CausalParent: new("op-title-lose"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 5200}, WallTimeMS: 5200,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpFieldUpdate,
						Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Resurfaced")},
					},
					// ASCII label case-folding preserving winning key casing ("ENV" beats "env").
					{
						OpID: "op-lbl-lower", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 6000}, WallTimeMS: 6000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpLabelSet,
						Payload: crdt.Payload{LabelKey: "env", LabelValue: "dev"},
					},
					{
						OpID: "op-lbl-upper", CausalParent: new("op-create-a"), ReplicaID: "rep-b",
						HLC: crdt.HLC{PhysicalMS: 6000}, WallTimeMS: 6000,
						Author: "bob", TicketID: "NP-000001", OpType: crdt.OpLabelSet,
						Payload: crdt.Payload{LabelKey: "ENV", LabelValue: "prod"},
					},
					// Duplicate comment_id tie-breaking (smaller 4-tuple stamp wins).
					{
						OpID: "op-dup-c-2", CausalParent: new("op-create-a"), ReplicaID: "rep-b",
						HLC: crdt.HLC{PhysicalMS: 7000}, WallTimeMS: 7000,
						Author: "bob", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{CommentID: "NP-000001-c000009", CommentBody: "loser dup"},
					},
					{
						OpID: "op-dup-c-1", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
						HLC: crdt.HLC{PhysicalMS: 7000}, WallTimeMS: 7000,
						Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
						Payload: crdt.Payload{CommentID: "NP-000001-c000009", CommentBody: "winner dup"},
					},
				},
			},
			verify: func(t *testing.T, rs *oracleReducedState) {
				t.Helper()
				if diff := cmp.Diff([]string{"NP-000002"}, rs.DeletedTicketIDs); diff != "" {
					t.Fatalf("deleted_ticket_ids mismatch (-want +got):\n%s", diff)
				}
				if len(rs.Tickets) != 1 {
					t.Fatalf("expected 1 surviving ticket, got %d", len(rs.Tickets))
				}
				mt := rs.Tickets[0]
				if mt.Title != "Win" {
					t.Fatalf("expected title Win, got %q", mt.Title)
				}
				if diff := cmp.Diff([]string{"op-title-resurface"}, mt.FieldSlots.Title.AlternativeOpIDs); diff != "" {
					t.Fatalf("resurfaced title alternatives mismatch (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff([]oracleReducedLabel{{KeyLower: "env", Key: "ENV", Value: "prod"}}, mt.Labels); diff != "" {
					t.Fatalf("label casing preservation mismatch (-want +got):\n%s", diff)
				}
				gotDiv := make(map[string][]string, len(mt.Comments))
				var dupWinnerOpID string
				for _, c := range mt.Comments {
					gotDiv[c.OpID] = c.PossiblyDivergedSlots
					if c.CommentID == "NP-000001-c000009" {
						dupWinnerOpID = c.OpID
					}
				}
				if dupWinnerOpID != "op-dup-c-1" {
					t.Fatalf("expected duplicate comment_id winner op-dup-c-1, got %q", dupWinnerOpID)
				}
				wantDiv := map[string][]string{
					"op-c-active":   {"blocking:NP-000002", "related_to:NP-000002"},
					"op-c-inactive": {},
					"op-dup-c-1":    {"field:title", "label:env"},
				}
				if diff := cmp.Diff(wantDiv, gotDiv); diff != "" {
					t.Fatalf("deleted-peer asymmetry divergence mismatch (-want +got):\n%s", diff)
				}
			},
		},
	}

	requests := make([]oracleRequest, len(cases))
	for i, tc := range cases {
		ob := toOracleBundle(tc.bundle)
		requests[i] = oracleRequest{Mode: "bundle", Bundle: &ob}
	}

	// When evaluated by both Lean crdt-oracle and Go.
	oracleResps := runOracleBatch(t, requests)

	// Then every targeted scenario is valid, agrees byte-for-byte in canonical form,
	// and satisfies its direct expected reduced-state assertions.
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if !oracleResps[i].Valid {
				t.Fatalf("expected valid targeted scenario, got oracle error: kind=%v msg=%v",
					oracleResps[i].ErrorKind, oracleResps[i].ErrorMessage)
			}
			gotGo := evaluateGoBundle(tc.bundle)
			assertOracleAgreement(t, tc.name, oracleResps[i], gotGo)
			tc.verify(t, gotGo.State)
		})
	}
}

func baselineValidBundle() crdt.Bundle {
	return crdt.Bundle{
		Version: 1,
		Prefix:  "NP",
		Operations: []crdt.Operation{
			{
				OpID: "op-create-a", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "A", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID: "op-create-b", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 1000, LogicalCounter: 1}, WallTimeMS: 1000,
				Author: "alice", TicketID: "NP-000002", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "B", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			},
			{
				OpID: "op-title-a", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 2000}, WallTimeMS: 2000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpFieldUpdate,
				Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("A2")},
			},
			{
				OpID: "op-state-a", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 2100}, WallTimeMS: 2100,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpStateSet,
				Payload: crdt.Payload{State: crdt.StateClosed},
			},
			{
				OpID: "op-lbl-a", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 2200}, WallTimeMS: 2200,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpLabelSet,
				Payload: crdt.Payload{LabelKey: "Env", LabelValue: "prod"},
			},
			{
				OpID: "op-blk-ab", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 2300}, WallTimeMS: 2300,
				Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpBlockingSet,
				Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			{
				OpID: "op-rel-ab", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 2400}, WallTimeMS: 2400,
				Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpRelatedSet,
				Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				OpID: "op-comment-a", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 2500}, WallTimeMS: 2500,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpCommentAdd,
				Payload: crdt.Payload{
					CommentID:       "NP-000001-c000001",
					CommentBody:     "Looks good",
					ObservedSlotOps: []string{"op-blk-ab", "op-title-a"},
				},
			},
		},
	}
}

func TestDifferentialCRDT_StructuralValidationMutations(t *testing.T) {
	t.Parallel()

	type mutationCase struct {
		name         string
		mode         string // "bundle" or "merge"
		bundle       crdt.Bundle
		bundles      []crdt.Bundle
		expectValid  bool
		expectedKind string
	}

	makeBundleMut := func(name, expectedKind string, mutate func(b *crdt.Bundle)) mutationCase {
		b := baselineValidBundle()
		mutate(&b)
		return mutationCase{
			name:         name,
			mode:         "bundle",
			bundle:       b,
			expectValid:  false,
			expectedKind: expectedKind,
		}
	}

	cases := []mutationCase{
		// NPB1-VALID-003: identical duplicate op_id accepted vs conflicting duplicate op_id rejected.
		func() mutationCase {
			b := baselineValidBundle()
			b.Operations = append(b.Operations, cloneOp(b.Operations[0]))
			return mutationCase{name: "valid003_identical_duplicate_accepted", mode: "bundle", bundle: b, expectValid: true}
		}(),
		makeBundleMut("valid003_conflicting_duplicate_op_id", "conflicting_duplicate_op_id", func(b *crdt.Bundle) {
			dup := cloneOp(b.Operations[2])
			dup.Payload.FieldValue = new("Tampered")
			b.Operations = append(b.Operations, dup)
		}),

		// NPB1-VALID-002 item 1: unique ticket_create + root nullability.
		makeBundleMut("valid002_1_duplicate_ticket_create", "ticket_id_collision", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-create-a-dup", ReplicaID: "rep-b", HLC: crdt.HLC{PhysicalMS: 1500}, WallTimeMS: 1500,
				Author: "bob", TicketID: "NP-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Dup", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			})
		}),
		makeBundleMut("valid002_1_ticket_create_non_null_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[1].CausalParent = new("op-create-a")
		}),
		makeBundleMut("valid002_1_blocking_none_null_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[5].Payload.BlockingDirection = crdt.BlockingNone
		}),
		makeBundleMut("valid002_1_related_absent_null_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[6].Payload.RelatedState = crdt.RelatedAbsent
		}),
		makeBundleMut("valid002_1_field_update_null_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[2].CausalParent = nil
		}),
		makeBundleMut("valid002_1_branch_dismiss_null_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-dismiss-nil", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", OpType: crdt.OpBranchDismiss,
			})
		}),

		// NPB1-VALID-002 item 2: parent existence & scope agreement.
		makeBundleMut("valid002_2_missing_causal_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[2].CausalParent = new("op-does-not-exist")
		}),
		makeBundleMut("valid002_2_ticket_op_parent_different_ticket", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[2].CausalParent = new("op-create-b")
		}),
		makeBundleMut("valid002_2_pair_op_parent_wrong_op_type", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-blk-bad-par", CausalParent: new("op-rel-ab"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpBlockingSet,
				Payload: crdt.Payload{BlockingDirection: crdt.BlockingNone},
			})
		}),

		// NPB1-VALID-002 item 3: acyclicity (self-cycle & 2-node cycle).
		makeBundleMut("valid002_3_self_parent_cycle", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[2].CausalParent = new("op-title-a")
		}),
		makeBundleMut("valid002_3_two_node_cycle", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-title-a2", CausalParent: new("op-title-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 2050}, WallTimeMS: 2050,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpFieldUpdate,
				Payload: crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Cycle")},
			})
			b.Operations[2].CausalParent = new("op-title-a2")
		}),

		// NPB1-VALID-002 item 4: per-op_type causal_parent constraints.
		makeBundleMut("valid002_4_field_update_wrong_field_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-desc-bad", CausalParent: new("op-title-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpFieldUpdate,
				Payload: crdt.Payload{Field: crdt.FieldDescription, FieldValue: new("Bad")},
			})
		}),
		makeBundleMut("valid002_4_state_set_parent_closed", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-reopen-bad", CausalParent: new("op-state-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpStateSet,
				Payload: crdt.Payload{State: crdt.StateOpen},
			})
		}),
		makeBundleMut("valid002_4_ticket_delete_field_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-del-bad-par", CausalParent: new("op-title-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketDelete,
				Payload: crdt.Payload{ObservedLeafOps: []string{"op-title-a"}},
			})
		}),
		makeBundleMut("valid002_4_label_set_wrong_key_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-lbl-bad-key", CausalParent: new("op-lbl-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpLabelSet,
				Payload: crdt.Payload{LabelKey: "team", LabelValue: "core"},
			})
		}),
		makeBundleMut("valid002_4_label_remove_create_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-lbl-rem-bad", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpLabelRemove,
				Payload: crdt.Payload{LabelKey: "env"},
			})
		}),
		makeBundleMut("valid002_4_blocking_same_direction_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-blk-same", CausalParent: new("op-blk-ab"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpBlockingSet,
				Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			})
		}),
		makeBundleMut("valid002_4_related_same_state_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-rel-same", CausalParent: new("op-rel-ab"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000002"}, OpType: crdt.OpRelatedSet,
				Payload: crdt.Payload{RelatedState: crdt.RelatedPresent},
			})
		}),
		makeBundleMut("valid002_4_comment_field_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[7].CausalParent = new("op-title-a")
		}),
		makeBundleMut("valid002_4_branch_dismiss_ticket_create", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-dismiss-create", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", OpType: crdt.OpBranchDismiss,
			})
		}),

		// NPB1-VALID-002 item 5: symmetric relationship endpoint existence.
		makeBundleMut("valid002_5_blocking_missing_endpoint_create", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-blk-missing", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", Endpoints: [2]string{"NP-000001", "NP-000003"}, OpType: crdt.OpBlockingSet,
				Payload: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			})
		}),

		// NPB1-VALID-002 item 6: observed_leaf_ops & observed_slot_ops reachability.
		makeBundleMut("valid002_6_delete_leaf_missing", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-del-miss", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketDelete,
				Payload: crdt.Payload{ObservedLeafOps: []string{"op-create-a", "op-ghost"}},
			})
		}),
		makeBundleMut("valid002_6_delete_leaf_wrong_ticket", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-del-wrong-t", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketDelete,
				Payload: crdt.Payload{ObservedLeafOps: []string{"op-create-a", "op-create-b"}},
			})
		}),
		makeBundleMut("valid002_6_delete_parent_not_covered_by_leaves", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-del-uncovered", CausalParent: new("op-state-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketDelete,
				// op-title-a descends from op-create-a, NOT from op-state-a!
				Payload: crdt.Payload{ObservedLeafOps: []string{"op-title-a"}},
			})
		}),
		makeBundleMut("valid002_6_comment_observed_non_slot_writer", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[7].Payload.ObservedSlotOps = []string{"op-create-a"}
		}),
		makeBundleMut("valid002_6_comment_observed_missing_op", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[7].Payload.ObservedSlotOps = []string{"op-missing"}
		}),

		// NPB1-VALID-002 item 7: strict HLC monotonicity along all 4 reference classes.
		makeBundleMut("valid002_7_hlc_equal_to_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[2].HLC = b.Operations[0].HLC
		}),
		makeBundleMut("valid002_7_hlc_less_than_endpoint_create", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[5].HLC = b.Operations[1].HLC
		}),
		makeBundleMut("valid002_7_hlc_equal_to_delete_leaf", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-del-hlc", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: b.Operations[2].HLC, WallTimeMS: 2000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketDelete,
				Payload: crdt.Payload{ObservedLeafOps: []string{"op-title-a"}},
			})
		}),
		makeBundleMut("valid002_7_hlc_equal_to_comment_observed", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[7].HLC = b.Operations[5].HLC
		}),

		// OpDomainValid structural checks.
		makeBundleMut("domain_ticket_create_closed", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[0].Payload.State = crdt.StateClosed
		}),
		makeBundleMut("domain_ticket_create_self_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[0].Payload.Parent = new("NP-000001")
		}),
		makeBundleMut("domain_field_update_self_parent", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-self-par", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpFieldUpdate,
				Payload: crdt.Payload{Field: crdt.FieldParent, FieldValue: new("NP-000001")},
			})
		}),
		makeBundleMut("domain_endpoints_unsorted", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[5].Endpoints = [2]string{"NP-000002", "NP-000001"}
		}),
		makeBundleMut("domain_delete_empty_leaves", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-del-empty", CausalParent: new("op-create-a"), ReplicaID: "rep-a",
				HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "NP-000001", OpType: crdt.OpTicketDelete,
				Payload: crdt.Payload{ObservedLeafOps: []string{}},
			})
		}),
		makeBundleMut("domain_comment_unsorted_observed", "structural_violation", func(b *crdt.Bundle) {
			b.Operations[7].Payload.ObservedSlotOps = []string{"op-title-a", "op-blk-ab"}
		}),
		makeBundleMut("domain_wrong_prefix_ticket", "structural_violation", func(b *crdt.Bundle) {
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-other-pfx", ReplicaID: "rep-a", HLC: crdt.HLC{PhysicalMS: 3000}, WallTimeMS: 3000,
				Author: "alice", TicketID: "ALT-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Other", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			})
		}),

		// NPB1-VALID-004: ValidateMergeUnion specific checks.
		{
			name:         "valid004_empty_merge",
			mode:         "merge",
			bundles:      []crdt.Bundle{},
			expectValid:  false,
			expectedKind: "structural_violation",
		},
		{
			name: "valid004_prefix_mismatch",
			mode: "merge",
			bundles: []crdt.Bundle{
				baselineValidBundle(),
				{
					Version: 1,
					Prefix:  "ALT",
					Operations: []crdt.Operation{
						{
							OpID: "op-alt-1", ReplicaID: "rep-b", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
							Author: "bob", TicketID: "ALT-000001", OpType: crdt.OpTicketCreate,
							Payload: crdt.Payload{Title: "Alt", Priority: crdt.PriorityP2, State: crdt.StateOpen},
						},
					},
				},
			},
			expectValid:  false,
			expectedKind: "prefix_mismatch",
		},
		{
			// Bundle 2 references op-create-a which exists only in Bundle 1 -> must fail because
			// each input bundle must be individually self-contained (NPB1-VALID-004).
			name: "valid004_non_self_contained_input_bundle",
			mode: "merge",
			bundles: []crdt.Bundle{
				{
					Version:    1,
					Prefix:     "NP",
					Operations: []crdt.Operation{baselineValidBundle().Operations[0]},
				},
				{
					Version:    1,
					Prefix:     "NP",
					Operations: []crdt.Operation{baselineValidBundle().Operations[2]},
				},
			},
			expectValid:  false,
			expectedKind: "structural_violation",
		},
		{
			name: "valid004_cross_bundle_conflicting_duplicate_op_id",
			mode: "merge",
			bundles: []crdt.Bundle{
				{
					Version:    1,
					Prefix:     "NP",
					Operations: []crdt.Operation{baselineValidBundle().Operations[0]},
				},
				func() crdt.Bundle {
					op := cloneOp(baselineValidBundle().Operations[0])
					op.Payload.Title = "Different title same op_id"
					return crdt.Bundle{Version: 1, Prefix: "NP", Operations: []crdt.Operation{op}}
				}(),
			},
			expectValid:  false,
			expectedKind: "conflicting_duplicate_op_id",
		},
		{
			name: "valid004_cross_bundle_ticket_id_collision",
			mode: "merge",
			bundles: []crdt.Bundle{
				{
					Version:    1,
					Prefix:     "NP",
					Operations: []crdt.Operation{baselineValidBundle().Operations[0]},
				},
				{
					Version: 1,
					Prefix:  "NP",
					Operations: []crdt.Operation{
						{
							OpID: "op-create-a-other", ReplicaID: "rep-b", HLC: crdt.HLC{PhysicalMS: 1100}, WallTimeMS: 1100,
							Author: "bob", TicketID: "NP-000001", OpType: crdt.OpTicketCreate,
							Payload: crdt.Payload{Title: "Collision", Priority: crdt.PriorityP2, State: crdt.StateOpen},
						},
					},
				},
			},
			expectValid:  false,
			expectedKind: "ticket_id_collision",
		},
	}

	requests := make([]oracleRequest, len(cases))
	for i, tc := range cases {
		if tc.mode == "bundle" {
			ob := toOracleBundle(tc.bundle)
			requests[i] = oracleRequest{Mode: "bundle", Bundle: &ob}
		} else {
			obs := make([]oracleBundle, len(tc.bundles))
			for j, b := range tc.bundles {
				obs[j] = toOracleBundle(b)
			}
			requests[i] = oracleRequest{Mode: "merge", Bundles: obs}
		}
	}

	// When evaluated by both Lean crdt-oracle and Go.
	oracleResps := runOracleBatch(t, requests)

	// Then every mutation matches both the expected validity/error_kind and exact Go/Lean agreement.
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var gotGo oracleResponse
			if tc.mode == "bundle" {
				gotGo = evaluateGoBundle(tc.bundle)
			} else {
				gotGo = evaluateGoMerge(tc.bundles)
			}

			if oracleResps[i].Valid != tc.expectValid {
				t.Fatalf("expected valid=%v, got oracle valid=%v (kind=%v msg=%v)",
					tc.expectValid, oracleResps[i].Valid, oracleResps[i].ErrorKind, oracleResps[i].ErrorMessage)
			}
			if !tc.expectValid {
				if oracleResps[i].ErrorKind == nil || *oracleResps[i].ErrorKind != tc.expectedKind {
					t.Fatalf("expected error_kind=%q, got oracle %v", tc.expectedKind, oracleResps[i].ErrorKind)
				}
			}
			assertOracleAgreement(t, tc.name, oracleResps[i], gotGo)
		})
	}
}

func TestDifferentialCRDT_RandomizedStructuralMutations(t *testing.T) {
	t.Parallel()

	// Given 50 randomized valid bundles each subjected to a random structural mutation.
	const numCases = 50
	bundles := make([]crdt.Bundle, numCases)
	requests := make([]oracleRequest, numCases)

	for seed := range numCases {
		rng := rand.New(rand.NewPCG(uint64(seed+5000), 0x94d049bb133111eb))
		hist := generateValidHistory(rng, "NP", 2+rng.IntN(3), 2+rng.IntN(3), 12+rng.IntN(25))
		b := crdt.Bundle{Version: 1, Prefix: "NP", Operations: slices.Clone(hist.ops)}

		// Apply a random targeted structural mutation.
		switch seed % 7 {
		case 0:
			// Missing causal_parent on a non-create op.
			for i := range b.Operations {
				if b.Operations[i].CausalParent != nil {
					b.Operations[i].CausalParent = new("op-mut-missing")
					break
				}
			}
		case 1:
			// HLC regression on causal_parent.
			for i := range b.Operations {
				if b.Operations[i].CausalParent != nil {
					b.Operations[i].HLC = crdt.HLC{PhysicalMS: 1, LogicalCounter: 0}
					break
				}
			}
		case 2:
			// Conflicting duplicate op_id.
			dup := cloneOp(b.Operations[0])
			dup.Author = "evil-mutator"
			b.Operations = append(b.Operations, dup)
		case 3:
			// Duplicate ticket_create for an existing ticket_id.
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-mut-dup-create", ReplicaID: "rep-9", HLC: crdt.HLC{PhysicalMS: 99999}, WallTimeMS: 99999,
				Author: "bob", TicketID: hist.tickets[0], OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Collision", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			})
		case 4:
			// Self-parent cycle.
			for i := range b.Operations {
				if b.Operations[i].CausalParent != nil {
					b.Operations[i].CausalParent = new(b.Operations[i].OpID)
					break
				}
			}
		case 5:
			// Root nullability violation: set non-null causal_parent on a ticket_create.
			b.Operations[0].CausalParent = new(b.Operations[1].OpID)
		case 6:
			// Wrong prefix on an added ticket_create.
			b.Operations = append(b.Operations, crdt.Operation{
				OpID: "op-mut-pfx", ReplicaID: "rep-9", HLC: crdt.HLC{PhysicalMS: 99999}, WallTimeMS: 99999,
				Author: "bob", TicketID: "OTHER-000001", OpType: crdt.OpTicketCreate,
				Payload: crdt.Payload{Title: "Wrong prefix", Priority: crdt.PriorityP2, State: crdt.StateOpen},
			})
		}

		bundles[seed] = b
		ob := toOracleBundle(b)
		requests[seed] = oracleRequest{Mode: "bundle", Bundle: &ob}
	}

	// When evaluated by both Lean crdt-oracle and Go.
	oracleResps := runOracleBatch(t, requests)

	// Then both agree on invalid outcome and exact error_kind for every mutated bundle.
	for i, b := range bundles {
		gotGo := evaluateGoBundle(b)
		if oracleResps[i].Valid {
			t.Fatalf("mutated seed %d unexpectedly valid", i)
		}
		assertOracleAgreement(t, fmt.Sprintf("mutated-seed-%d", i), oracleResps[i], gotGo)
	}
}

// byteStreamRNG adapts arbitrary fuzzer byte slices into a deterministic randomSource.
type byteStreamRNG struct {
	data []byte
	pos  int
}

func (r *byteStreamRNG) IntN(n int) int {
	if n <= 1 {
		return 0
	}
	if len(r.data) == 0 {
		return 0
	}
	b := r.data[r.pos%len(r.data)]
	r.pos++
	return int(b) % n
}

func FuzzDifferentialCRDT(f *testing.F) {
	// Seed corpus covering single-bundle valid, multi-bundle merge, and structural mutations.
	f.Add([]byte{0, 3, 2, 20, 7, 11, 13, 17, 19, 23, 29, 31})
	f.Add([]byte{1, 4, 3, 30, 5, 19, 41, 53, 67, 79, 83, 97})
	f.Add([]byte{2, 2, 2, 18, 9, 14, 27, 38, 49, 60, 71, 82})
	f.Add([]byte{3, 3, 4, 25, 42, 99, 128, 200, 15, 33, 66, 77})

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 4 {
			return
		}
		rng := &byteStreamRNG{data: data}
		modeRoll := rng.IntN(4)
		numTickets := 1 + rng.IntN(4)
		numReplicas := 2 + rng.IntN(3)
		numOps := 6 + rng.IntN(25)
		hist := generateValidHistory(rng, "NP", numTickets, numReplicas, numOps)

		switch modeRoll {
		case 0:
			// Valid single bundle with shuffled op order.
			ops := slices.Clone(hist.ops)
			shuffleOps(rng, ops)
			b := crdt.Bundle{Version: 1, Prefix: "NP", Operations: ops}
			ob := toOracleBundle(b)
			wantOracle := runOracleSingle(t, oracleRequest{Mode: "bundle", Bundle: &ob})
			gotGo := evaluateGoBundle(b)
			assertOracleAgreement(t, "fuzz-valid-bundle", wantOracle, gotGo)

		case 1:
			// Valid multi-bundle merge.
			numBundles := 2 + rng.IntN(3)
			bs := splitHistoryIntoSelfContainedBundles(rng, hist, numBundles)
			obs := make([]oracleBundle, len(bs))
			for i, b := range bs {
				obs[i] = toOracleBundle(b)
			}
			wantOracle := runOracleSingle(t, oracleRequest{Mode: "merge", Bundles: obs})
			gotGo := evaluateGoMerge(bs)
			assertOracleAgreement(t, "fuzz-valid-merge", wantOracle, gotGo)

		case 2:
			// Single bundle with a fuzz-selected structural mutation.
			b := crdt.Bundle{Version: 1, Prefix: "NP", Operations: slices.Clone(hist.ops)}
			switch rng.IntN(5) {
			case 0:
				if len(b.Operations) > 0 {
					dup := cloneOp(b.Operations[0])
					dup.Author = "fuzz-conflict"
					b.Operations = append(b.Operations, dup)
				}
			case 1:
				for i := range b.Operations {
					if b.Operations[i].CausalParent != nil {
						b.Operations[i].CausalParent = new("op-fuzz-missing")
						break
					}
				}
			case 2:
				for i := range b.Operations {
					if b.Operations[i].CausalParent != nil {
						b.Operations[i].HLC = crdt.HLC{PhysicalMS: 1}
						break
					}
				}
			case 3:
				b.Operations = append(b.Operations, crdt.Operation{
					OpID: "op-fuzz-dup-create", ReplicaID: "rep-f", HLC: crdt.HLC{PhysicalMS: 99999}, WallTimeMS: 99999,
					Author: "bob", TicketID: hist.tickets[0], OpType: crdt.OpTicketCreate,
					Payload: crdt.Payload{Title: "Dup", Priority: crdt.PriorityP2, State: crdt.StateOpen},
				})
			default:
				if len(b.Operations) > 1 {
					b.Operations[0].CausalParent = new(b.Operations[1].OpID)
				}
			}
			ob := toOracleBundle(b)
			wantOracle := runOracleSingle(t, oracleRequest{Mode: "bundle", Bundle: &ob})
			gotGo := evaluateGoBundle(b)
			assertOracleAgreement(t, "fuzz-mutated-bundle", wantOracle, gotGo)

		default:
			// Multi-bundle merge with prefix mismatch or cross-bundle collision.
			bs := splitHistoryIntoSelfContainedBundles(rng, hist, 2)
			if rng.IntN(2) == 0 {
				bs[1].Prefix = "ALT"
			} else if len(bs[0].Operations) > 0 {
				dup := cloneOp(bs[0].Operations[0])
				dup.Author = "fuzz-cross-conflict"
				bs[1].Operations = append(bs[1].Operations, dup)
			}
			obs := make([]oracleBundle, len(bs))
			for i, b := range bs {
				obs[i] = toOracleBundle(b)
			}
			wantOracle := runOracleSingle(t, oracleRequest{Mode: "merge", Bundles: obs})
			gotGo := evaluateGoMerge(bs)
			assertOracleAgreement(t, "fuzz-mutated-merge", wantOracle, gotGo)
		}
	})
}
