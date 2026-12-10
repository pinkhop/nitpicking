package np

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

const stdinHint = "Pipe a JSON object on stdin, e.g. <<'EOF' ... EOF or < payload.json."

func writeJSON(w io.Writer, v any) error {
	data, err := jsonv2.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

func writeStdout(rt Runtime, command string, v any) error {
	if err := writeJSON(rt.Stdout, v); err != nil {
		return storageErr(fmt.Sprintf("failed to write stdout JSON: %v", err), command)
	}
	return nil
}

func formatTimestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func readStdinJSONObject(rt Runtime, command string) (map[string]jsontext.Value, error) {
	if rt.StdinIsTTY {
		return nil, validationErrWithHint(
			"stdin is connected to a TTY; a JSON object payload is required on stdin",
			stdinHint,
			"stdin",
			"",
			command,
		)
	}
	if rt.Stdin == nil {
		return nil, validationErrWithHint(
			"stdin is empty; a JSON object payload is required on stdin",
			stdinHint,
			"stdin",
			"",
			command,
		)
	}
	raw, err := io.ReadAll(rt.Stdin)
	if err != nil {
		return nil, storageErr(fmt.Sprintf("failed to read stdin: %v", err), command)
	}
	if !utf8.Valid(raw) {
		return nil, validationErr("stdin payload must be valid UTF-8", "stdin", "", command)
	}
	if isWhitespaceOnly(string(raw)) {
		return nil, validationErrWithHint(
			"stdin is empty; a JSON object payload is required on stdin",
			stdinHint,
			"stdin",
			"",
			command,
		)
	}

	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, validationErr(fmt.Sprintf("invalid JSON on stdin: %v", err), "stdin", "", command)
	}
	if tok.Kind() != '{' {
		return nil, validationErr("stdin JSON payload must be a JSON object", "stdin", "", command)
	}

	dec2 := jsontext.NewDecoder(bytes.NewReader(raw))
	var obj map[string]jsontext.Value
	if err := jsonv2.UnmarshalDecode(dec2, &obj); err != nil {
		return nil, validationErr(fmt.Sprintf("invalid JSON object on stdin: %v", err), "stdin", "", command)
	}
	if _, err := dec2.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, validationErr("stdin must contain a single JSON object without trailing data", "stdin", "", command)
	}
	return obj, nil
}

func isWhitespaceOnly(s string) bool {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func decodeJSONString(raw jsontext.Value, field, command string) (string, error) {
	if raw.Kind() != '"' {
		return "", validationErr(fmt.Sprintf("field %q must be a string", field), field, "", command)
	}
	var s string
	if err := jsonv2.Unmarshal(raw, &s); err != nil {
		return "", validationErr(fmt.Sprintf("invalid string in field %q: %v", field, err), field, "", command)
	}
	return s, nil
}

func decodeCreateTicketPayload(rt Runtime, command string) (nitpicking.CreateTicketInput, error) {
	obj, err := readStdinJSONObject(rt, command)
	if err != nil {
		return nitpicking.CreateTicketInput{}, err
	}

	allowed := map[string]struct{}{
		"title":               {},
		"description":         {},
		"acceptance_criteria": {},
		"priority":            {},
		"state":               {},
		"parent":              {},
		"labels":              {},
	}
	for k := range obj {
		if _, ok := allowed[k]; !ok {
			return nitpicking.CreateTicketInput{}, validationErr(fmt.Sprintf("unrecognized field %q in stdin JSON", k), k, "", command)
		}
	}

	rawTitle, hasTitle := obj["title"]
	if !hasTitle || rawTitle.Kind() == 'n' {
		return nitpicking.CreateTicketInput{}, validationErr("field \"title\" is required and must be a non-null string", "title", "", command)
	}
	title, err := decodeJSONString(rawTitle, "title", command)
	if err != nil {
		return nitpicking.CreateTicketInput{}, err
	}
	if err := nitpicking.ValidateTitle(title); err != nil {
		return nitpicking.CreateTicketInput{}, toCLIError(err, command)
	}

	var description string
	if rawDesc, ok := obj["description"]; ok && rawDesc.Kind() != 'n' {
		description, err = decodeJSONString(rawDesc, "description", command)
		if err != nil {
			return nitpicking.CreateTicketInput{}, err
		}
		if err := nitpicking.ValidateAssignables(description, "description"); err != nil {
			return nitpicking.CreateTicketInput{}, toCLIError(err, command)
		}
	}

	var acceptance string
	if rawAC, ok := obj["acceptance_criteria"]; ok && rawAC.Kind() != 'n' {
		acceptance, err = decodeJSONString(rawAC, "acceptance_criteria", command)
		if err != nil {
			return nitpicking.CreateTicketInput{}, err
		}
		if err := nitpicking.ValidateAssignables(acceptance, "acceptance_criteria"); err != nil {
			return nitpicking.CreateTicketInput{}, toCLIError(err, command)
		}
	}

	priority := nitpicking.PriorityP2
	if rawPri, ok := obj["priority"]; ok {
		if rawPri.Kind() == 'n' {
			return nitpicking.CreateTicketInput{}, validationErr("field \"priority\" must not be null", "priority", "", command)
		}
		priStr, err := decodeJSONString(rawPri, "priority", command)
		if err != nil {
			return nitpicking.CreateTicketInput{}, err
		}
		priority, err = nitpicking.ParsePriority(priStr)
		if err != nil {
			return nitpicking.CreateTicketInput{}, toCLIError(err, command)
		}
	}

	state := nitpicking.StateOpen
	if rawState, ok := obj["state"]; ok {
		if rawState.Kind() == 'n' {
			return nitpicking.CreateTicketInput{}, validationErr("field \"state\" must not be null", "state", "", command)
		}
		stateStr, err := decodeJSONString(rawState, "state", command)
		if err != nil {
			return nitpicking.CreateTicketInput{}, err
		}
		if stateStr != string(nitpicking.StateOpen) && stateStr != string(nitpicking.StateDeferred) {
			return nitpicking.CreateTicketInput{}, validationErr("field \"state\" must be \"open\" or \"deferred\"", "state", "", command)
		}
		state = nitpicking.State(stateStr)
	}

	var parent *string
	if rawParent, ok := obj["parent"]; ok && rawParent.Kind() != 'n' {
		pStr, err := decodeJSONString(rawParent, "parent", command)
		if err != nil {
			return nitpicking.CreateTicketInput{}, err
		}
		if _, err := nitpicking.ParseTicketID(pStr, "", "parent"); err != nil {
			return nitpicking.CreateTicketInput{}, toCLIError(err, command)
		}
		parent = &pStr
	}

	var labels []nitpicking.Label
	if rawLabels, ok := obj["labels"]; ok {
		if rawLabels.Kind() != '{' {
			return nitpicking.CreateTicketInput{}, validationErr("field \"labels\" must be a non-null JSON object", "labels", "", command)
		}
		var labelMap map[string]jsontext.Value
		if err := jsonv2.Unmarshal(rawLabels, &labelMap); err != nil {
			return nitpicking.CreateTicketInput{}, validationErr(fmt.Sprintf("invalid \"labels\" object: %v", err), "labels", "", command)
		}
		seenFold := make(map[string]struct{}, len(labelMap))
		labels = make([]nitpicking.Label, 0, len(labelMap))
		for k, rawVal := range labelMap {
			if err := nitpicking.ValidateLabelKey(k, "labels"); err != nil {
				return nitpicking.CreateTicketInput{}, toCLIError(err, command)
			}
			fold := nitpicking.LabelKeyFold(k)
			if _, dup := seenFold[fold]; dup {
				return nitpicking.CreateTicketInput{}, validationErr(fmt.Sprintf("duplicate label key %q under case-insensitive comparison", k), "labels", "", command)
			}
			seenFold[fold] = struct{}{}
			val, err := decodeJSONString(rawVal, "labels", command)
			if err != nil {
				return nitpicking.CreateTicketInput{}, err
			}
			if err := nitpicking.ValidateLabelValue(val, "labels"); err != nil {
				return nitpicking.CreateTicketInput{}, toCLIError(err, command)
			}
			labels = append(labels, nitpicking.Label{Key: k, Value: val})
		}
	}

	return nitpicking.CreateTicketInput{
		Title:              title,
		Description:        description,
		AcceptanceCriteria: acceptance,
		Priority:           priority,
		InitialState:       state,
		Parent:             parent,
		Labels:             labels,
	}, nil
}

func decodeUpdateTicketPayload(rt Runtime, command string) (nitpicking.UpdateTicketPatch, *string, error) {
	obj, err := readStdinJSONObject(rt, command)
	if err != nil {
		return nitpicking.UpdateTicketPatch{}, nil, err
	}
	if len(obj) == 0 {
		return nitpicking.UpdateTicketPatch{}, nil, validationErr("update patch must contain at least one field", "stdin", "", command)
	}

	allowed := map[string]struct{}{
		"title":               {},
		"description":         {},
		"acceptance_criteria": {},
		"priority":            {},
		"parent":              {},
	}
	for k := range obj {
		if _, ok := allowed[k]; !ok {
			return nitpicking.UpdateTicketPatch{}, nil, validationErr(fmt.Sprintf("unrecognized field %q in stdin JSON", k), k, "", command)
		}
	}

	var patch nitpicking.UpdateTicketPatch
	if rawTitle, ok := obj["title"]; ok {
		if rawTitle.Kind() == 'n' {
			return nitpicking.UpdateTicketPatch{}, nil, validationErr("field \"title\" must not be null", "title", "", command)
		}
		s, err := decodeJSONString(rawTitle, "title", command)
		if err != nil {
			return nitpicking.UpdateTicketPatch{}, nil, err
		}
		if err := nitpicking.ValidateTitle(s); err != nil {
			return nitpicking.UpdateTicketPatch{}, nil, toCLIError(err, command)
		}
		patch.Title = nitpicking.SetField(s)
	}

	if rawDesc, ok := obj["description"]; ok {
		if rawDesc.Kind() == 'n' {
			patch.Description = nitpicking.ClearField[string]()
		} else {
			s, err := decodeJSONString(rawDesc, "description", command)
			if err != nil {
				return nitpicking.UpdateTicketPatch{}, nil, err
			}
			if err := nitpicking.ValidateAssignables(s, "description"); err != nil {
				return nitpicking.UpdateTicketPatch{}, nil, toCLIError(err, command)
			}
			patch.Description = nitpicking.SetField(s)
		}
	}

	if rawAC, ok := obj["acceptance_criteria"]; ok {
		if rawAC.Kind() == 'n' {
			patch.AcceptanceCriteria = nitpicking.ClearField[string]()
		} else {
			s, err := decodeJSONString(rawAC, "acceptance_criteria", command)
			if err != nil {
				return nitpicking.UpdateTicketPatch{}, nil, err
			}
			if err := nitpicking.ValidateAssignables(s, "acceptance_criteria"); err != nil {
				return nitpicking.UpdateTicketPatch{}, nil, toCLIError(err, command)
			}
			patch.AcceptanceCriteria = nitpicking.SetField(s)
		}
	}

	if rawPri, ok := obj["priority"]; ok {
		if rawPri.Kind() == 'n' {
			return nitpicking.UpdateTicketPatch{}, nil, validationErr("field \"priority\" must not be null", "priority", "", command)
		}
		s, err := decodeJSONString(rawPri, "priority", command)
		if err != nil {
			return nitpicking.UpdateTicketPatch{}, nil, err
		}
		p, err := nitpicking.ParsePriority(s)
		if err != nil {
			return nitpicking.UpdateTicketPatch{}, nil, toCLIError(err, command)
		}
		patch.Priority = nitpicking.SetField(p)
	}

	var parentID *string
	if rawParent, ok := obj["parent"]; ok {
		if rawParent.Kind() == 'n' {
			patch.Parent = nitpicking.ClearField[string]()
		} else {
			s, err := decodeJSONString(rawParent, "parent", command)
			if err != nil {
				return nitpicking.UpdateTicketPatch{}, nil, err
			}
			if _, err := nitpicking.ParseTicketID(s, "", "parent"); err != nil {
				return nitpicking.UpdateTicketPatch{}, nil, toCLIError(err, command)
			}
			parentID = &s
			patch.Parent = nitpicking.SetField(s)
		}
	}

	return patch, parentID, nil
}

func decodeSingleRequiredTextPayload(rt Runtime, key, command string) (string, error) {
	obj, err := readStdinJSONObject(rt, command)
	if err != nil {
		return "", err
	}
	for k := range obj {
		if k != key {
			return "", validationErr(fmt.Sprintf("unrecognized field %q in stdin JSON", k), k, "", command)
		}
	}
	raw, ok := obj[key]
	if !ok || raw.Kind() == 'n' {
		return "", validationErr(fmt.Sprintf("field %q is required and must be a non-null string", key), key, "", command)
	}
	val, err := decodeJSONString(raw, key, command)
	if err != nil {
		return "", err
	}
	if err := nitpicking.ValidateNonWhitespaceText(val, key); err != nil {
		return "", toCLIError(err, command)
	}
	return val, nil
}

// --- Closed Output DTOs ---

type emptyObject struct{}

type ticketSummaryDTO struct {
	TicketID string              `json:"ticket_id"`
	Title    string              `json:"title"`
	Priority nitpicking.Priority `json:"priority"`
	State    nitpicking.State    `json:"state"`
	Ready    bool                `json:"ready"`
	Claimed  bool                `json:"claimed"`
}

func toTicketSummaryDTO(t nitpicking.Ticket) ticketSummaryDTO {
	return ticketSummaryDTO{
		TicketID: t.ID,
		Title:    t.Title,
		Priority: t.Priority,
		State:    t.State,
		Ready:    t.Ready,
		Claimed:  t.Claimed,
	}
}

func toTicketSummarySlice(tickets []nitpicking.Ticket) []ticketSummaryDTO {
	out := make([]ticketSummaryDTO, len(tickets))
	for i, t := range tickets {
		out[i] = toTicketSummaryDTO(t)
	}
	return out
}

type commentSummaryDTO struct {
	CommentID string `json:"comment_id"`
	Author    string `json:"author"`
	CreatedAt string `json:"created_at"`
}

func toCommentSummaryDTO(c nitpicking.Comment) commentSummaryDTO {
	return commentSummaryDTO{
		CommentID: c.ID,
		Author:    c.Author,
		CreatedAt: formatTimestamp(c.CreatedAt),
	}
}

type commentDTO struct {
	CommentID string `json:"comment_id"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

func toCommentDTO(c nitpicking.Comment) commentDTO {
	return commentDTO{
		CommentID: c.ID,
		Author:    c.Author,
		Body:      c.Body,
		CreatedAt: formatTimestamp(c.CreatedAt),
	}
}

type ticketDTO struct {
	TicketID           string                      `json:"ticket_id"`
	Title              string                      `json:"title"`
	Description        string                      `json:"description"`
	AcceptanceCriteria string                      `json:"acceptance_criteria"`
	Priority           nitpicking.Priority         `json:"priority"`
	State              nitpicking.State            `json:"state"`
	Author             string                      `json:"author"`
	Parent             *string                     `json:"parent"`
	Labels             map[string]string           `json:"labels"`
	CreatedAt          string                      `json:"created_at"`
	Ready              bool                        `json:"ready"`
	ReasonsNotReady    []nitpicking.ReasonNotReady `json:"reasons_not_ready"`
	Claimed            bool                        `json:"claimed"`
	ClaimAuthor        *string                     `json:"claim_author"`
	ClaimedAt          *string                     `json:"claimed_at"`
	BlockedBy          []string                    `json:"blocked_by"`
	Blocks             []string                    `json:"blocks"`
	RelatedTo          []string                    `json:"related_to"`
	Comments           any                         `json:"comments"`
	ChildCount         int                         `json:"child_count"`
}

func toTicketDTO(t nitpicking.Ticket, includeComments bool) ticketDTO {
	labels := make(map[string]string, len(t.Labels))
	for _, l := range t.Labels {
		labels[l.Key] = l.Value
	}
	var claimAuthor *string
	if t.Claimed {
		claimAuthor = new(t.ClaimAuthor)
	}
	var claimedAt *string
	if t.Claimed && t.ClaimedAt != nil {
		s := formatTimestamp(*t.ClaimedAt)
		claimedAt = &s
	}
	var comments any
	if includeComments {
		full := make([]commentDTO, len(t.Comments))
		for i, c := range t.Comments {
			full[i] = toCommentDTO(c)
		}
		comments = full
	} else {
		summaries := make([]commentSummaryDTO, len(t.Comments))
		for i, c := range t.Comments {
			summaries[i] = toCommentSummaryDTO(c)
		}
		comments = summaries
	}
	reasons := slices.Clone(t.ReasonsNotReady)
	if reasons == nil {
		reasons = []nitpicking.ReasonNotReady{}
	}
	blockedBy := slices.Clone(t.BlockedBy)
	if blockedBy == nil {
		blockedBy = []string{}
	}
	blocks := slices.Clone(t.Blocks)
	if blocks == nil {
		blocks = []string{}
	}
	relatedTo := slices.Clone(t.RelatedTo)
	if relatedTo == nil {
		relatedTo = []string{}
	}

	return ticketDTO{
		TicketID:           t.ID,
		Title:              t.Title,
		Description:        t.Description,
		AcceptanceCriteria: t.AcceptanceCriteria,
		Priority:           t.Priority,
		State:              t.State,
		Author:             t.Author,
		Parent:             t.Parent,
		Labels:             labels,
		CreatedAt:          formatTimestamp(t.CreatedAt),
		Ready:              t.Ready,
		ReasonsNotReady:    reasons,
		Claimed:            t.Claimed,
		ClaimAuthor:        claimAuthor,
		ClaimedAt:          claimedAt,
		BlockedBy:          blockedBy,
		Blocks:             blocks,
		RelatedTo:          relatedTo,
		Comments:           comments,
		ChildCount:         t.ChildCount,
	}
}

type createReceipt struct {
	TicketID  string `json:"ticket_id"`
	CreatedAt string `json:"created_at"`
}

type createClaimReceipt struct {
	TicketID   string `json:"ticket_id"`
	CreatedAt  string `json:"created_at"`
	ClaimToken string `json:"claim_token"`
	ClaimedAt  string `json:"claimed_at"`
}

type claimAcquireReceipt struct {
	ClaimToken string `json:"claim_token"`
	ClaimedAt  string `json:"claimed_at"`
}

type claimNextReceipt struct {
	TicketID   string `json:"ticket_id"`
	ClaimToken string `json:"claim_token"`
	ClaimedAt  string `json:"claimed_at"`
}

type commentAddReceipt struct {
	CommentID string `json:"comment_id"`
	CreatedAt string `json:"created_at"`
}

type stateTransitionResponse struct {
	TransitionedIDs   []string `json:"transitioned_ids"`
	SkippedClaimedIDs []string `json:"skipped_claimed_ids"`
}

type propagateLabelResponse struct {
	UpdatedIDs []string `json:"updated_ids"`
	SkippedIDs []string `json:"skipped_ids"`
}

type historyEntryDTO struct {
	OpID     string            `json:"op_id"`
	OpType   nitpicking.OpType `json:"op_type"`
	Author   string            `json:"author"`
	WallTime string            `json:"wall_time"`
	Payload  any               `json:"payload"`
}

type historyTicketCreatePayload struct {
	Title              string              `json:"title"`
	Description        string              `json:"description"`
	AcceptanceCriteria string              `json:"acceptance_criteria"`
	Priority           nitpicking.Priority `json:"priority"`
	State              nitpicking.State    `json:"state"`
	Parent             *string             `json:"parent"`
}

type historyFieldUpdatePayload struct {
	Field nitpicking.FieldName `json:"field"`
	Value *string              `json:"value"`
}

type historyStateSetPayload struct {
	State nitpicking.State `json:"state"`
}

type historyLabelSetPayload struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type historyLabelRemovePayload struct {
	Key string `json:"key"`
}

type historyRelPayload struct {
	RelType  nitpicking.RelationshipType `json:"rel_type"`
	TargetID string                      `json:"target_id"`
}

type historyCommentAddPayload struct {
	CommentID string `json:"comment_id"`
	Body      string `json:"body"`
}

func toHistoryEntryDTO(h nitpicking.HistoryEntry) historyEntryDTO {
	var payload any
	switch p := h.Payload.(type) {
	case nitpicking.TicketCreatePayload:
		payload = historyTicketCreatePayload{
			Title:              p.Title,
			Description:        p.Description,
			AcceptanceCriteria: p.AcceptanceCriteria,
			Priority:           p.Priority,
			State:              p.State,
			Parent:             p.Parent,
		}
	case nitpicking.FieldUpdatePayload:
		var val *string
		switch {
		case p.StringValue != nil:
			val = p.StringValue
		case p.PriorityValue != nil:
			val = new(string(*p.PriorityValue))
		case p.ParentValue != nil:
			val = p.ParentValue
		}
		payload = historyFieldUpdatePayload{Field: p.Field, Value: val}
	case nitpicking.StateSetPayload:
		payload = historyStateSetPayload{State: p.State}
	case nitpicking.LabelSetPayload:
		payload = historyLabelSetPayload{Key: p.Key, Value: p.Value}
	case nitpicking.LabelRemovePayload:
		payload = historyLabelRemovePayload{Key: p.Key}
	case nitpicking.RelAddPayload:
		payload = historyRelPayload{RelType: p.RelType, TargetID: p.TargetID}
	case nitpicking.RelRemovePayload:
		payload = historyRelPayload{RelType: p.RelType, TargetID: p.TargetID}
	case nitpicking.CommentAddPayload:
		payload = historyCommentAddPayload{CommentID: p.CommentID, Body: p.Body}
	}

	return historyEntryDTO{
		OpID:     h.OpID,
		OpType:   h.OpType,
		Author:   h.Author,
		WallTime: formatTimestamp(h.WallTime),
		Payload:  payload,
	}
}

type progressResponse struct {
	TicketID          string `json:"ticket_id"`
	Open              int    `json:"open"`
	Deferred          int    `json:"deferred"`
	Closed            int    `json:"closed"`
	Total             int    `json:"total"`
	DescendantsClosed bool   `json:"descendants_closed"`
}

type blockedTicketDTO struct {
	TicketID            string              `json:"ticket_id"`
	Title               string              `json:"title"`
	Priority            nitpicking.Priority `json:"priority"`
	Claimed             bool                `json:"claimed"`
	DirectBlockerIDs    []string            `json:"direct_blocker_ids"`
	InheritedBlockerIDs []string            `json:"inherited_blocker_ids"`
}

type tallyByStateDTO struct {
	Open     int `json:"open"`
	Deferred int `json:"deferred"`
	Closed   int `json:"closed"`
}

type tallyReasonsDTO struct {
	Claimed             int `json:"claimed"`
	Blocked             int `json:"blocked"`
	AncestorBlocked     int `json:"ancestor_blocked"`
	AncestorClosed      int `json:"ancestor_closed"`
	AncestorDeferred    int `json:"ancestor_deferred"`
	AncestorMissing     int `json:"ancestor_missing"`
	AncestorCycle       int `json:"ancestor_cycle"`
	DescendantsOpen     int `json:"descendants_open"`
	DescendantsDeferred int `json:"descendants_deferred"`
	DescendantsClosed   int `json:"descendants_closed"`
	Deferred            int `json:"deferred"`
	Closed              int `json:"closed"`
}

type tallyResponse struct {
	Total           int             `json:"total"`
	ByState         tallyByStateDTO `json:"by_state"`
	Ready           int             `json:"ready"`
	Claimed         int             `json:"claimed"`
	ReasonsNotReady tallyReasonsDTO `json:"reasons_not_ready"`
}

type hierarchyEdgeDTO struct {
	ChildID  string `json:"child_id"`
	ParentID string `json:"parent_id"`
	Dangling bool   `json:"dangling"`
}

type hierarchyComponentDTO struct {
	RootIDs           []string           `json:"root_ids"`
	MemberIDs         []string           `json:"member_ids"`
	Edges             []hierarchyEdgeDTO `json:"edges"`
	HasCycle          bool               `json:"has_cycle"`
	HasDanglingParent bool               `json:"has_dangling_parent"`
}

type blockingEdgeDTO struct {
	BlockedID string `json:"blocked_id"`
	BlockerID string `json:"blocker_id"`
}

type blockingChainDTO struct {
	MemberIDs    []string          `json:"member_ids"`
	Edges        []blockingEdgeDTO `json:"edges"`
	BlockerCycle bool              `json:"blocker_cycle"`
}

type relatedClusterDTO struct {
	MemberIDs []string `json:"member_ids"`
}

type relSummaryResponse struct {
	Hierarchies     []hierarchyComponentDTO `json:"hierarchies"`
	BlockingChains  []blockingChainDTO      `json:"blocking_chains"`
	RelatedClusters []relatedClusterDTO     `json:"related_clusters"`
}

type graphEdgeDTO struct {
	EdgeType nitpicking.GraphEdgeType `json:"edge_type"`
	SourceID string                   `json:"source_id"`
	TargetID string                   `json:"target_id"`
	Dangling bool                     `json:"dangling"`
}

type graphResponse struct {
	Nodes []ticketSummaryDTO `json:"nodes"`
	Edges []graphEdgeDTO     `json:"edges"`
}

type treeNodeDTO struct {
	TicketID   string              `json:"ticket_id"`
	Title      string              `json:"title"`
	Priority   nitpicking.Priority `json:"priority"`
	State      nitpicking.State    `json:"state"`
	Ready      bool                `json:"ready"`
	Claimed    bool                `json:"claimed"`
	ChildCount int                 `json:"child_count"`
	Focused    bool                `json:"focused"`
	Expanded   bool                `json:"expanded"`
	Children   []treeNodeDTO       `json:"children"`
}

type treeResponse struct {
	Root             treeNodeDTO `json:"root"`
	FocusedID        string      `json:"focused_id"`
	DanglingParentID *string     `json:"dangling_parent_id"`
	CycleDetected    bool        `json:"cycle_detected"`
	Expand           string      `json:"expand"`
}

type labelValueCountDTO struct {
	Value    string `json:"value"`
	Total    int    `json:"total"`
	Open     int    `json:"open"`
	Deferred int    `json:"deferred"`
	Closed   int    `json:"closed"`
}

type labelSummaryDTO struct {
	Key    string               `json:"key"`
	Values []labelValueCountDTO `json:"values"`
}

type commentSearchResultDTO struct {
	TicketID string     `json:"ticket_id"`
	Comment  commentDTO `json:"comment"`
}

type workspaceInfoResponse struct {
	WorkspacePath string `json:"workspace_path"`
	Prefix        string `json:"prefix"`
	ReplicaID     string `json:"replica_id"`
}

type diagnosticFindingDTO struct {
	CheckID      nitpicking.DiagnosticCheckID  `json:"check_id"`
	Category     nitpicking.DiagnosticCategory `json:"category"`
	Severity     nitpicking.DiagnosticSeverity `json:"severity"`
	TicketIDs    []string                      `json:"ticket_ids"`
	Message      string                        `json:"message"`
	WhyItMatters string                        `json:"why_it_matters"`
	Remediation  string                        `json:"remediation"`
	Fixable      bool                          `json:"fixable"`
}

type doctorReportResponse struct {
	WorkspacePath string                 `json:"workspace_path"`
	Healthy       bool                   `json:"healthy"`
	Findings      []diagnosticFindingDTO `json:"findings"`
}

type modifiedTicketDTO struct {
	TicketID        string `json:"ticket_id"`
	ClearedParentID string `json:"cleared_parent_id"`
}

type fixResultResponse struct {
	AppliedCount    int                 `json:"applied_count"`
	ModifiedTickets []modifiedTicketDTO `json:"modified_tickets"`
}

type authorResponse struct {
	Author string `json:"author"`
}

type versionResponse struct {
	Version             string `json:"version"`
	CoreContractVersion string `json:"core_contract_version"`
	BundleVersion       int    `json:"bundle_version"`
	OS                  string `json:"os"`
	Arch                string `json:"arch"`
	VCSRevision         string `json:"vcs_revision,omitempty"`
	VCSTime             string `json:"vcs_time,omitempty"`
	VCSModified         *bool  `json:"vcs_modified,omitempty"`
	GoVersion           string `json:"go_version,omitempty"`
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return slices.Clone(in)
}

func isValidSemver(v string) bool {
	if v == "" || v == "(devel)" {
		return false
	}
	corePart, _, _ := strings.Cut(v, "+")
	versionCore, _, _ := strings.Cut(corePart, "-")
	parts := strings.Split(versionCore, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		if len(p) > 1 && p[0] == '0' {
			return false
		}
		for i := range len(p) {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	return true
}
