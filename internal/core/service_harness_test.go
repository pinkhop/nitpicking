package core_test

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/bundle"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

const (
	projectDir    = "/repo"
	workspacePath = "/repo/.np"
)

// seedStartMS is the HLC and wall time of the first seeded operation. It is
// about an hour before the clock that newTestService fixes.
var seedStartMS = uint64(time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC).UnixMilli())

// seedTicket describes one ticket that exists before the command under test runs.
type seedTicket struct {
	ID         string
	Parent     string
	Author     string        // "seeder" when empty.
	Priority   crdt.Priority // P2 when empty.
	State      crdt.State    // Open when empty.
	Labels     map[string]string
	ClaimToken string // The ticket is claimed when this is not empty.
	Deleted    bool
}

// human returns the options of a nitpicking user named alice working in the project.
func human() core.SharedOptions {
	return core.SharedOptions{Mode: core.ModeNitpicking, Author: "alice", CWD: projectDir}
}

func tokenOf(value string) core.OptionalToken {
	return core.OptionalToken{Present: true, Value: value}
}

// opID names the seeded operation that performed action on a ticket.
func opID(action, ticketID string) string {
	return "seed-" + action + "-" + ticketID
}

// seedOperations returns a valid history that produces the given tickets. A
// state other than open is written by its own operation after the create, so a
// command that attaches to the create instead of the latest write is caught.
func seedOperations(tickets ...seedTicket) []crdt.Operation {
	var ops []crdt.Operation
	add := func(action, parentOpID string, ticket seedTicket, opType crdt.OpType, payload crdt.Payload) {
		at := seedStartMS + uint64(len(ops))
		author := ticket.Author
		if author == "" {
			author = "seeder"
		}
		op := crdt.Operation{
			OpID:       opID(action, ticket.ID),
			ReplicaID:  "seed-replica",
			HLC:        crdt.HLC{PhysicalMS: at},
			WallTimeMS: at,
			Author:     author,
			TicketID:   ticket.ID,
			OpType:     opType,
			Payload:    payload,
		}
		if parentOpID != "" {
			op.CausalParent = &parentOpID
		}
		ops = append(ops, op)
	}

	for _, ticket := range tickets {
		pri := ticket.Priority
		if pri == "" {
			pri = crdt.PriorityP2
		}
		created := crdt.Payload{Title: "Ticket " + ticket.ID, Priority: pri, State: crdt.StateOpen}
		if ticket.Parent != "" {
			created.Parent = &ticket.Parent
		}
		createOpID := opID("create", ticket.ID)
		add("create", "", ticket, crdt.OpTicketCreate, created)
		stateOpID := createOpID
		var leaves []string
		for _, key := range slices.Sorted(maps.Keys(ticket.Labels)) {
			add("label-"+key, createOpID, ticket, crdt.OpLabelSet, crdt.Payload{LabelKey: key, LabelValue: ticket.Labels[key]})
			leaves = append(leaves, opID("label-"+key, ticket.ID))
		}
		if ticket.State != "" && ticket.State != crdt.StateOpen {
			add("state", createOpID, ticket, crdt.OpStateSet, crdt.Payload{State: ticket.State})
			stateOpID = opID("state", ticket.ID)
			leaves = append(leaves, stateOpID)
		}
		if ticket.Deleted {
			if len(leaves) == 0 {
				leaves = []string{createOpID}
			}
			slices.Sort(leaves)
			add("delete", stateOpID, ticket, crdt.OpTicketDelete, crdt.Payload{ObservedLeafOps: leaves})
		}
	}
	return ops
}

// newSeededWorkspace returns a service and its store, holding an APP workspace
// with the given tickets. Claims are held by "claimant".
func newSeededWorkspace(t *testing.T, tickets ...seedTicket) (*core.Service, *memory.Store) {
	t.Helper()
	store := memory.NewStore()
	store.SeedDir(projectDir)
	if _, err := store.InitWorkspace(t.Context(), projectDir, "APP", "replica-before", make([]byte, 32)); err != nil {
		t.Fatalf("precondition failed: init workspace: %v", err)
	}
	appendToWorkspace(t, store, seedOperations(tickets...)...)

	err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: workspacePath}, func(w core.WriteSession) error {
		for _, ticket := range tickets {
			if ticket.ClaimToken == "" {
				continue
			}
			claim := core.ClaimRecord{
				TicketID:    ticket.ID,
				TokenDigest: core.HashClaimToken(ticket.ID, ticket.ClaimToken),
				ClaimAuthor: "claimant",
				ClaimedAtMS: 1_700_000_000_000,
			}
			if err := w.PutClaim(claim); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("precondition failed: seed claims: %v", err)
	}
	return newTestService(store), store
}

// appendToWorkspace adds operations to the workspace and fails the test when
// the result is not a history that a real workspace could hold.
func appendToWorkspace(t *testing.T, store *memory.Store, ops ...crdt.Operation) {
	t.Helper()
	err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: workspacePath}, func(w core.WriteSession) error {
		latest := w.Metadata().HLC
		for _, op := range ops {
			if crdt.CompareHLC(op.HLC, latest) > 0 {
				latest = op.HLC
			}
		}
		return w.AppendOperations(ops, latest)
	})
	if err != nil {
		t.Fatalf("precondition failed: append operations: %v", err)
	}
	requireValidHistory(t, takeSnapshot(t, store))
}

// writeBundle stores an APP bundle of the given operations and returns its path.
func writeBundle(t *testing.T, store *memory.Store, ops ...crdt.Operation) string {
	t.Helper()
	return writeBundleWithPrefix(t, store, "APP", ops...)
}

func writeBundleWithPrefix(t *testing.T, store *memory.Store, prefix string, ops ...crdt.Operation) string {
	t.Helper()
	return writeBundleAt(t, store, projectDir+"/incoming.npb", prefix, ops...)
}

func writeBundleAt(t *testing.T, store *memory.Store, path, prefix string, ops ...crdt.Operation) string {
	t.Helper()
	sorted := slices.SortedFunc(slices.Values(ops), crdt.CompareStamp)
	raw, err := bundle.Encode(crdt.Bundle{Version: 1, Prefix: prefix, Operations: sorted})
	if err != nil {
		t.Fatalf("precondition failed: encode bundle: %v", err)
	}
	if err := store.WriteFileAtomic(t.Context(), path, raw); err != nil {
		t.Fatalf("precondition failed: write bundle file: %v", err)
	}
	return path
}

func writeFile(t *testing.T, store *memory.Store, raw []byte) string {
	t.Helper()
	path := projectDir + "/incoming.npb"
	if err := store.WriteFileAtomic(t.Context(), path, raw); err != nil {
		t.Fatalf("precondition failed: write bundle file: %v", err)
	}
	return path
}

// workspaceSnapshot is everything a workspace holds, read directly from the store.
type workspaceSnapshot struct {
	Info       core.WorkspaceInfo
	Operations []crdt.Operation
	Claims     []core.ClaimRecord
}

func takeSnapshot(t *testing.T, store *memory.Store) workspaceSnapshot {
	t.Helper()
	var snap workspaceSnapshot
	err := store.OpenRead(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: workspacePath}, func(r core.ReadSession) error {
		ops, err := r.AllOperations()
		if err != nil {
			return err
		}
		claims, err := r.ListClaims()
		if err != nil {
			return err
		}
		snap = workspaceSnapshot{Info: r.Metadata(), Operations: ops, Claims: claims}
		return nil
	})
	if err != nil {
		t.Fatalf("read workspace: %v", err)
	}
	return snap
}

// states returns the state of every ticket that is not deleted.
func (s workspaceSnapshot) states() map[string]crdt.State {
	states := make(map[string]crdt.State)
	for ticketID, ticket := range crdt.Reduce(s.Operations).Tickets {
		states[ticketID] = ticket.State
	}
	return states
}

func (s workspaceSnapshot) claimedIDs() []string {
	ids := make([]string, 0, len(s.Claims))
	for _, claim := range s.Claims {
		ids = append(ids, claim.TicketID)
	}
	return ids
}

// operationsSince returns the operations that were added after an earlier snapshot.
func (s workspaceSnapshot) operationsSince(before workspaceSnapshot) []crdt.Operation {
	return s.Operations[len(before.Operations):]
}

// requireSame fails the test when got differs from want.
func requireSame(t *testing.T, what string, want, got any) {
	t.Helper()
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("%s mismatch (-want +got):\n%s", what, diff)
	}
}

// requireValidHistory fails the test when another replica would reject the
// workspace's operations.
func requireValidHistory(t *testing.T, snap workspaceSnapshot) {
	t.Helper()
	_, err := crdt.ValidateBundle(crdt.Bundle{Version: 1, Prefix: snap.Info.Prefix, Operations: snap.Operations})
	if err != nil {
		t.Fatalf("workspace holds an invalid history: %v", err)
	}
}

// asRefusal returns the core error behind a refused command.
func asRefusal(t *testing.T, err error) *core.Error {
	t.Helper()
	refusal, ok := errors.AsType[*core.Error](err)
	if !ok {
		t.Fatalf("expected a refusal, got error %v", err)
	}
	return refusal
}

// requireRefused fails the test unless the command failed with the given
// category and left operations, claims, HLC, and replica ID as they were.
func requireRefused(t *testing.T, err error, want core.Category, before, after workspaceSnapshot) {
	t.Helper()
	if refusal := asRefusal(t, err); refusal.Category != want {
		t.Fatalf("expected category %s, got %v", want, refusal)
	}
	requireSame(t, "workspace after a refusal", before, after)
}

// requireBlockedBy fails the test unless the refusal names exactly the given
// claimed tickets, in order.
func requireBlockedBy(t *testing.T, err error, want ...string) {
	t.Helper()
	refusal := asRefusal(t, err)
	if refusal.Context == nil {
		t.Fatalf("expected the refusal to name %v, got no context", want)
	}
	requireSame(t, "claimed tickets named by the refusal", want, refusal.Context.TicketIDs)
}

// requireEmitted compares the operations a command added, ignoring the
// generated op_id. requireClockAdvanced checks the HLC.
//
// Placeholders let the expected operations name each other: an op_id that the
// command generated reads as "new-<n>", counting from 1 in emission order, and
// comment IDs read as "new-comment". Generated IDs are random, so lists that
// hold them are sorted again by placeholder; requireValidHistory has already
// checked their real order.
func requireEmitted(t *testing.T, want []crdt.Operation, before, after workspaceSnapshot) {
	t.Helper()
	requireValidHistory(t, after)
	requireClockAdvanced(t, before, after)
	emitted := after.operationsSince(before)
	names := make(map[string]string)
	got := make([]crdt.Operation, 0, len(emitted))
	for i, op := range emitted {
		names[op.OpID] = "new-" + string(rune('1'+i))
		if op.CausalParent != nil && names[*op.CausalParent] != "" {
			op.CausalParent = new(names[*op.CausalParent])
		}
		var observed []string
		for _, observedID := range op.Payload.ObservedSlotOps {
			if name := names[observedID]; name != "" {
				observedID = name
			}
			observed = append(observed, observedID)
		}
		slices.Sort(observed)
		op.Payload.ObservedSlotOps = observed
		if op.Payload.CommentID != "" {
			op.Payload.CommentID = "new-comment"
		}
		got = append(got, op)
	}
	if diff := cmp.Diff(want, got, cmpopts.IgnoreFields(crdt.Operation{}, "OpID", "HLC")); diff != "" {
		t.Fatalf("emitted operations mismatch (-want +got):\n%s", diff)
	}
}

// byAlice is an operation that the caller of human() writes on a ticket.
func byAlice(ticketID, parentOpID string, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
	return crdt.Operation{
		CausalParent: &parentOpID,
		ReplicaID:    "replica-before",
		WallTimeMS:   nowMS,
		Author:       "alice",
		TicketID:     ticketID,
		OpType:       opType,
		Payload:      payload,
	}
}

// requireClockAdvanced fails the test unless every added operation is stamped
// later than everything before it, and the workspace clock ends at the last one.
func requireClockAdvanced(t *testing.T, before, after workspaceSnapshot) {
	t.Helper()
	emitted := after.operationsSince(before)
	if len(emitted) == 0 {
		t.Fatal("expected the command to add operations")
	}
	latest := before.Info.HLC
	for _, op := range emitted {
		if crdt.CompareHLC(op.HLC, latest) <= 0 {
			t.Fatalf("%s on %s is stamped %+v, which is not after %+v", op.OpType, op.TicketID, op.HLC, latest)
		}
		latest = op.HLC
	}
	requireSame(t, "workspace HLC", latest, after.Info.HLC)
}
