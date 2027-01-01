//go:build boundary

package sqlite_test

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/filesystem"
	"github.com/pinkhop/nitpicking/internal/adapters/driven/sqlite"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

type fixedServiceClock struct {
	t time.Time
}

func (c fixedServiceClock) NowUTC() time.Time { return c.t }

// nonCollidingRNG generates random bytes whose derived OpID ("op-<hex>"),
// TicketID ("<prefix>-<crockford6>"), and CommentID ("<ticketID>-c<crockford6>")
// avoid specified tampered buckets.
type nonCollidingRNG struct {
	prefix           string
	ticketID         string
	forbiddenTicketB map[int]bool
	forbiddenOpB     map[int]bool
	forbiddenCmtB    map[int]bool
}

func (r *nonCollidingRNG) Read(p []byte) error {
	for range 10000 {
		if _, err := io.ReadFull(rand.Reader, p); err != nil {
			return err
		}
		switch len(p) {
		case 16:
			opID := "op-" + hex.EncodeToString(p)
			if !r.forbiddenOpB[testBucketOf(opID)] {
				return nil
			}
		case 6:
			var suf [6]byte
			for i := range 6 {
				suf[i] = crdt.CrockfordAlphabet[p[i]&0x1F]
			}
			tid := r.prefix + "-" + string(suf[:])
			cid := r.ticketID + "-c" + string(suf[:])
			if !r.forbiddenTicketB[testBucketOf(tid)] && !r.forbiddenCmtB[testBucketOf(cid)] {
				return nil
			}
		default:
			return nil
		}
	}
	return fmt.Errorf("failed to sample non-colliding random bytes of len %d", len(p))
}

func pickDistinctID(prefix string, forbidden map[int]bool, salt int) string {
	const alpha = crdt.CrockfordAlphabet
	for i := salt; i < salt+100000; i++ {
		var suf [6]byte
		v := i
		for j := 5; j >= 0; j-- {
			suf[j] = alpha[v%len(alpha)]
			v /= len(alpha)
		}
		id := prefix + "-" + string(suf[:])
		if !forbidden[testBucketOf(id)] {
			return id
		}
	}
	panic("failed to find non-colliding ID")
}

func TestService_SQLite_SelectiveBucketAccessUnderUnrelatedClosedTicketTamper(t *testing.T) {
	// Given: a real SQLite workspace wired to core.Service containing an unrelated closed
	// ticket (with a comment and label) and two open tickets in strictly disjoint MAC buckets.
	dir := t.TempDir()
	store := sqlite.NewStore()
	info, err := store.InitWorkspace(t.Context(), dir, "APP", "rep-init", randBytes(t, 32))
	if err != nil {
		t.Fatalf("given InitWorkspace: %v", err)
	}

	const closedID = "APP-000001"
	closedTicketB := testBucketOf(closedID)
	closedCreateOp := "op-closed-create"
	closedStateOp := "op-closed-state"
	closedCommentID := closedID + "-c000001"
	closedCommentOp := "op-closed-cmt"
	closedLabelOp := "op-closed-lbl"

	forbiddenTicketB := map[int]bool{closedTicketB: true}
	activeID := pickDistinctID("APP", forbiddenTicketB, 10)
	forbiddenTicketB[testBucketOf(activeID)] = true
	claimableID := pickDistinctID("APP", forbiddenTicketB, 500)

	forbiddenOpB := map[int]bool{
		testBucketOf(closedCreateOp):  true,
		testBucketOf(closedStateOp):   true,
		testBucketOf(closedCommentOp): true,
		testBucketOf(closedLabelOp):   true,
	}
	pickOpID := func(tag string) string {
		for i := range 10000 {
			cand := fmt.Sprintf("op-%s-%d", tag, i)
			if !forbiddenOpB[testBucketOf(cand)] {
				return cand
			}
		}
		t.Fatalf("failed to pick non-colliding op ID for %s", tag)
		return ""
	}
	activeCreateOp := pickOpID("active")
	claimableCreateOp := pickOpID("claimable")

	// Append closed ticket ops FIRST and open ticket ops LAST so the tail op (MAX(seq))
	// checked by AppendOperations lives in an untampered bucket.
	seedOps := []crdt.Operation{
		{
			OpID: closedCreateOp, ReplicaID: "rep-init", HLC: crdt.HLC{PhysicalMS: 1000}, WallTimeMS: 1000,
			Author: "alice", TicketID: closedID, OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Closed Archive", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
		{
			OpID: closedLabelOp, CausalParent: new(closedCreateOp), ReplicaID: "rep-init", HLC: crdt.HLC{PhysicalMS: 1001}, WallTimeMS: 1001,
			Author: "alice", TicketID: closedID, OpType: crdt.OpLabelSet,
			Payload: crdt.Payload{LabelKey: "archive", LabelValue: "yes"},
		},
		{
			OpID: closedStateOp, CausalParent: new(closedCreateOp), ReplicaID: "rep-init", HLC: crdt.HLC{PhysicalMS: 1002}, WallTimeMS: 1002,
			Author: "alice", TicketID: closedID, OpType: crdt.OpStateSet,
			Payload: crdt.Payload{State: crdt.StateClosed},
		},
		{
			OpID: closedCommentOp, CausalParent: new(closedCreateOp), ReplicaID: "rep-init", HLC: crdt.HLC{PhysicalMS: 1003}, WallTimeMS: 1003,
			Author: "alice", TicketID: closedID, OpType: crdt.OpCommentAdd,
			Payload: crdt.Payload{CommentID: closedCommentID, CommentBody: "Archive closing note"},
		},
		{
			OpID: activeCreateOp, ReplicaID: "rep-init", HLC: crdt.HLC{PhysicalMS: 1004}, WallTimeMS: 1004,
			Author: "alice", TicketID: activeID, OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Active Work", Priority: crdt.PriorityP1, State: crdt.StateOpen},
		},
		{
			OpID: claimableCreateOp, ReplicaID: "rep-init", HLC: crdt.HLC{PhysicalMS: 1005}, WallTimeMS: 1005,
			Author: "alice", TicketID: claimableID, OpType: crdt.OpTicketCreate,
			Payload: crdt.Payload{Title: "Claimable Work", Priority: crdt.PriorityP2, State: crdt.StateOpen},
		},
	}
	if err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: info.Path}, func(w core.WriteSession) error {
		return w.AppendOperations(seedOps, crdt.HLC{PhysicalMS: 1005})
	}); err != nil {
		t.Fatalf("given seed AppendOperations: %v", err)
	}

	// Out-of-band tamper the unrelated closed ticket's rows in tickets, operations, and ticket_comments.
	dbPath := filepath.Join(info.Path, "replica.npdb")
	execRawSQL(t, dbPath, `UPDATE tickets SET title = 'TAMPERED_CLOSED' WHERE ticket_id = ?;`, closedID)
	execRawSQL(t, dbPath, `UPDATE operations SET op_blob = X'deadbeef' WHERE op_id = ?;`, closedCreateOp)
	execRawSQL(t, dbPath, `UPDATE ticket_comments SET body = 'TAMPERED_COMMENT' WHERE comment_id = ?;`, closedCommentID)

	rng := &nonCollidingRNG{
		prefix:           "APP",
		ticketID:         activeID,
		forbiddenTicketB: map[int]bool{closedTicketB: true},
		forbiddenOpB:     forbiddenOpB,
		forbiddenCmtB:    map[int]bool{testBucketOf(closedCommentID): true},
	}
	svc := core.NewService(
		store, store, store, store,
		filesystem.BundleFiles{},
		fixedServiceClock{t: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)},
		rng,
	)
	shared := core.SharedOptions{Mode: core.ModeNitpicking, Author: "bob", CWD: dir}

	// When / Then: operations touching only untampered buckets succeed cleanly.
	if wsInfo, err := svc.WorkspaceInfo(t.Context(), shared); err != nil || wsInfo.Prefix != "APP" {
		t.Fatalf("WorkspaceInfo should succeed despite unrelated closed tamper, got info=%+v err=%v", wsInfo, err)
	}
	if tv, err := svc.TicketShow(t.Context(), shared, activeID); err != nil || tv.TicketID != activeID {
		t.Fatalf("TicketShow(active) should succeed despite unrelated closed tamper, got tv=%+v err=%v", tv, err)
	}
	if hist, err := svc.TicketHistory(t.Context(), shared, activeID); err != nil || len(hist) != 1 {
		t.Fatalf("TicketHistory(active) should succeed despite unrelated closed tamper, got len=%d err=%v", len(hist), err)
	}
	if ready, err := svc.Ready(t.Context(), core.ReadyRequest{Shared: shared}); err != nil || len(ready) != 2 {
		t.Fatalf("Ready should succeed despite unrelated closed tamper, got len=%d err=%v", len(ready), err)
	}
	if tally, err := svc.QueryTally(t.Context(), shared); err != nil || tally.Total != 3 || tally.Open != 2 || tally.Closed != 1 || tally.Ready != 2 {
		t.Fatalf("QueryTally should succeed despite unrelated closed tamper, got tally=%+v err=%v", tally, err)
	}
	if cmtRes, err := svc.CommentAdd(t.Context(), shared, activeID, "selective append works"); err != nil || cmtRes.CommentID == "" {
		t.Fatalf("CommentAdd(active) should succeed despite unrelated closed tamper, got res=%+v err=%v", cmtRes, err)
	}
	if clRes, err := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{Shared: shared, TicketID: claimableID, Ready: true}); err != nil || clRes.ClaimToken == "" {
		t.Fatalf("ClaimAcquire(claimable) should succeed despite unrelated closed tamper, got res=%+v err=%v", clRes, err)
	}

	// Exercise remaining migrated write command families under the same unrelated closed-ticket tamper.
	createdParent, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: shared, Title: "Selective Parent"})
	if err != nil {
		t.Fatalf("TicketCreate(parent) should succeed despite unrelated closed tamper: %v", err)
	}
	createdChild, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: shared, Title: "Selective Child", Parent: new(createdParent.TicketID)})
	if err != nil {
		t.Fatalf("TicketCreate(child) should succeed despite unrelated closed tamper: %v", err)
	}
	if _, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{Shared: shared, TicketID: createdChild.TicketID, Title: new("Selective Child Updated")}); err != nil {
		t.Fatalf("TicketUpdate should succeed despite unrelated closed tamper: %v", err)
	}
	if _, _, _, err := svc.LabelSet(t.Context(), shared, "area:selective", createdParent.TicketID); err != nil {
		t.Fatalf("LabelSet should succeed despite unrelated closed tamper: %v", err)
	}
	if _, err := svc.LabelPropagate(t.Context(), shared, "area", createdParent.TicketID); err != nil {
		t.Fatalf("LabelPropagate should succeed despite unrelated closed tamper: %v", err)
	}
	if _, _, err := svc.LabelRemove(t.Context(), shared, "area", createdChild.TicketID); err != nil {
		t.Fatalf("LabelRemove should succeed despite unrelated closed tamper: %v", err)
	}
	if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{Shared: shared, Source: createdChild.TicketID, Type: core.RelBlockedBy, Target: activeID}); err != nil {
		t.Fatalf("RelAdd should succeed despite unrelated closed tamper: %v", err)
	}
	if _, err := svc.RelRemove(t.Context(), core.RelMutateRequest{Shared: shared, Source: createdChild.TicketID, Type: core.RelBlockedBy, Target: activeID}); err != nil {
		t.Fatalf("RelRemove should succeed despite unrelated closed tamper: %v", err)
	}
	nextRes, err := svc.ClaimNext(t.Context(), core.ClaimNextRequest{Shared: shared, Parent: createdParent.TicketID, ParentSet: true})
	if err != nil || nextRes.TicketID != createdChild.TicketID {
		t.Fatalf("ClaimNext should succeed despite unrelated closed tamper, got res=%+v err=%v", nextRes, err)
	}
	if _, err := svc.StateDefer(t.Context(), core.StateDeferRequest{Shared: shared, TicketID: createdChild.TicketID, Token: core.OptionalToken{Present: true, Value: nextRes.ClaimToken}}); err != nil {
		t.Fatalf("StateDefer should succeed despite unrelated closed tamper: %v", err)
	}
	if _, err := svc.StateUndefer(t.Context(), core.StateUndeferRequest{Shared: shared, TicketID: createdChild.TicketID, TicketIDSet: true}); err != nil {
		t.Fatalf("StateUndefer should succeed despite unrelated closed tamper: %v", err)
	}
	rng.ticketID = createdChild.TicketID
	if _, err := svc.StateClose(t.Context(), core.StateCloseRequest{Shared: shared, TicketID: createdChild.TicketID, ClosingReason: "child done"}); err != nil {
		t.Fatalf("StateClose should succeed despite unrelated closed tamper: %v", err)
	}
	rng.ticketID = createdParent.TicketID
	if _, err := svc.StateCloseCompleted(t.Context(), core.StateCloseCompletedRequest{Shared: shared, Parent: "", Labels: []string{"area:selective"}}); err != nil {
		t.Fatalf("StateCloseCompleted should succeed despite unrelated closed tamper: %v", err)
	}
	ephemeral, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{Shared: shared, Title: "Delete Me"})
	if err != nil {
		t.Fatalf("TicketCreate(ephemeral) should succeed despite unrelated closed tamper: %v", err)
	}
	if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{Shared: shared, TicketID: ephemeral.TicketID}); err != nil {
		t.Fatalf("TicketDelete should succeed despite unrelated closed tamper: %v", err)
	}
	rng.ticketID = activeID

	// When / Then: WorkspaceDoctor performs full inspection and detects all 3 unrelated tampered tables.
	docRep, docErr := svc.WorkspaceDoctor(t.Context(), shared)
	if docErr != nil {
		t.Fatalf("WorkspaceDoctor: %v", docErr)
	}
	if docRep.Healthy {
		t.Fatalf("expected WorkspaceDoctor Healthy=false with tampered closed rows, got %+v", docRep)
	}
	var integrityFindings int
	for _, f := range docRep.Findings {
		if f.CheckID == "workspace_integrity" {
			integrityFindings++
		}
	}
	if integrityFindings != 3 {
		t.Fatalf("expected 3 workspace_integrity findings (operations, tickets, ticket_comments), got %d: %+v", integrityFindings, docRep.Findings)
	}

	// When: tamper activeID's own tickets row in a touched bucket.
	execRawSQL(t, dbPath, `UPDATE tickets SET title = 'TAMPERED_ACTIVE' WHERE ticket_id = ?;`, activeID)

	// Then: reading or mutating activeID fails immediately with workspace_tampered.
	assertTampered := func(name string, err error) {
		t.Helper()
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryStorageError || ce.Reason != "workspace_tampered" {
			t.Fatalf("%s: expected storage_error/workspace_tampered, got %v", name, err)
		}
	}
	_, showErr := svc.TicketShow(t.Context(), shared, activeID)
	assertTampered("TicketShow(active)", showErr)
	_, cmtErr := svc.CommentAdd(t.Context(), shared, activeID, "should fail")
	assertTampered("CommentAdd(active)", cmtErr)
	_, clErr := svc.ClaimAcquire(t.Context(), core.ClaimAcquireRequest{Shared: shared, TicketID: activeID})
	assertTampered("ClaimAcquire(active)", clErr)
}
