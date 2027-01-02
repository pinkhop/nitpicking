package core_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// forgeOperations stores operations as they are, as a forged database would hold them.
// Unlike appendToWorkspace, it accepts a history that no valid workspace could hold.
func forgeOperations(t *testing.T, store *memory.Store, ops ...crdt.Operation) {
	t.Helper()
	err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: workspacePath}, func(w core.WriteSession) error {
		return w.AppendOperations(ops, ops[len(ops)-1].HLC)
	})
	if err != nil {
		t.Fatalf("precondition failed: forge operations: %v", err)
	}
}

// forgeClaim stores a claim as it is, without checking its author.
func forgeClaim(t *testing.T, store *memory.Store, ticketID, claimAuthor string) {
	t.Helper()
	err := store.OpenWrite(t.Context(), core.DiscoveryOptions{ExplicitWorkspace: workspacePath}, func(w core.WriteSession) error {
		return w.PutClaim(core.ClaimRecord{
			TicketID:    ticketID,
			TokenDigest: core.HashClaimToken(ticketID, "token"),
			ClaimAuthor: claimAuthor,
			ClaimedAtMS: 1_700_000_000_000,
		})
	})
	if err != nil {
		t.Fatalf("precondition failed: forge claim: %v", err)
	}
}

// operationAfterSeed returns an operation that follows every seeded operation.
func operationAfterSeed(id, author, ticketID string, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
	at := seedStartMS + 1000
	op := crdt.Operation{
		OpID:       id,
		ReplicaID:  "seed-replica",
		HLC:        crdt.HLC{PhysicalMS: at},
		WallTimeMS: at,
		Author:     author,
		TicketID:   ticketID,
		OpType:     opType,
		Payload:    payload,
	}
	if opType != crdt.OpTicketCreate {
		op.CausalParent = new(opID("create", ticketID))
	}
	return op
}

// serviceCommand runs one command and returns its error.
type serviceCommand func(context.Context, *core.Service) error

func showTicket(ticketID string) serviceCommand {
	return func(ctx context.Context, svc *core.Service) error {
		_, err := svc.TicketShow(ctx, human(), ticketID)
		return err
	}
}

func listTickets(ctx context.Context, svc *core.Service) error {
	_, err := svc.QueryList(ctx, core.QueryListRequest{Shared: human()})
	return err
}

func showHistory(ticketID string) serviceCommand {
	return func(ctx context.Context, svc *core.Service) error {
		_, err := svc.TicketHistory(ctx, human(), ticketID)
		return err
	}
}

// requireIllegalTextError fails the test unless err is a storage error that names place, and
// whose text contains none of the forged characters.
func requireIllegalTextError(t *testing.T, err error, place, forgedCharacters string) {
	t.Helper()
	refusal := asRefusal(t, err)
	if refusal.Category != core.CategoryStorageError || refusal.Reason != "workspace_corrupt" {
		t.Errorf("expected storage_error (workspace_corrupt), got %v", refusal)
	}
	if !strings.Contains(refusal.Detail, place) {
		t.Errorf("expected the detail to name %q, got %q", place, refusal.Detail)
	}
	if strings.ContainsAny(refusal.Detail+refusal.Title+refusal.Hint, forgedCharacters) {
		t.Errorf("the error repeats a forged character: %q", refusal.Detail)
	}
	if !strings.Contains(refusal.Hint, "workspace doctor") {
		t.Errorf("expected the hint to suggest workspace doctor, got %q", refusal.Hint)
	}
}

func TestService_ForgedOperationText_CommandsThatDisplayItFail(t *testing.T) {
	t.Parallel()

	const (
		ticketID  = "APP-ffffff"
		commentID = "APP-aaaaaa-c111111"
	)
	create := func(author string, payload crdt.Payload) crdt.Operation {
		payload.Priority = crdt.PriorityP2
		payload.State = crdt.StateOpen
		return operationAfterSeed("op-forged", author, ticketID, crdt.OpTicketCreate, payload)
	}
	showComment := func(ctx context.Context, svc *core.Service) error {
		_, err := svc.CommentShow(ctx, human(), commentID)
		return err
	}
	searchComments := func(ctx context.Context, svc *core.Service) error {
		_, err := svc.CommentSearch(ctx, core.CommentSearchRequest{Shared: human(), Query: "findme"})
		return err
	}

	cases := []struct {
		name      string
		forged    crdt.Operation
		character string
		place     string
		commands  map[string]serviceCommand
	}{
		{
			name:      "title",
			forged:    create("mallory", crdt.Payload{Title: "findme \x1b]52;c;AAAA"}),
			character: "\x1b",
			place:     "APP-ffffff title",
			commands: map[string]serviceCommand{
				"ticket show":    showTicket(ticketID),
				"ticket history": showHistory(ticketID),
				"query list":     listTickets,
				"ready": func(ctx context.Context, svc *core.Service) error {
					_, err := svc.Ready(ctx, core.ReadyRequest{Shared: human()})
					return err
				},
				"query search": func(ctx context.Context, svc *core.Service) error {
					_, err := svc.QuerySearch(ctx, core.QuerySearchRequest{Shared: human(), Query: "findme"})
					return err
				},
				"rel tree": func(ctx context.Context, svc *core.Service) error {
					_, err := svc.RelTree(ctx, human(), ticketID, core.ExpandTarget)
					return err
				},
				"rel graph": func(ctx context.Context, svc *core.Service) error {
					_, err := svc.RelGraph(ctx, human(), true)
					return err
				},
				"bundle create": func(ctx context.Context, svc *core.Service) error {
					_, err := svc.BundleCreate(ctx, human(), "out.npb", true, false)
					return err
				},
			},
		},
		{
			name:      "ticket author",
			forged:    create("mal\u009b2Jlory", crdt.Payload{Title: "Forged"}),
			character: "\u009b",
			place:     "APP-ffffff author",
			commands:  map[string]serviceCommand{"ticket show": showTicket(ticketID), "query list": listTickets},
		},
		{
			name:      "description",
			forged:    create("mallory", crdt.Payload{Title: "Forged", Description: "a\x7fb"}),
			character: "\x7f",
			place:     "APP-ffffff description",
			commands:  map[string]serviceCommand{"ticket show": showTicket(ticketID), "ticket history": showHistory(ticketID)},
		},
		{
			name:      "acceptance criteria",
			forged:    create("mallory", crdt.Payload{Title: "Forged", AcceptanceCriteria: "a\x00b"}),
			character: "\x00",
			place:     "APP-ffffff acceptance_criteria",
			commands:  map[string]serviceCommand{"ticket show": showTicket(ticketID), "ticket history": showHistory(ticketID)},
		},
		{
			name: "updated title",
			forged: operationAfterSeed("op-forged", "mallory", "APP-aaaaaa", crdt.OpFieldUpdate,
				crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("a\x1b[2Jb")}),
			character: "\x1b",
			place:     "APP-aaaaaa title",
			commands:  map[string]serviceCommand{"ticket show": showTicket("APP-aaaaaa"), "ticket history": showHistory("APP-aaaaaa")},
		},
		{
			name: "label value",
			forged: operationAfterSeed("op-forged", "mallory", "APP-aaaaaa", crdt.OpLabelSet,
				crdt.Payload{LabelKey: "area", LabelValue: "core\x1b[2J"}),
			character: "\x1b",
			place:     `label "area" value`,
			commands: map[string]serviceCommand{
				"ticket show":    showTicket("APP-aaaaaa"),
				"ticket history": showHistory("APP-aaaaaa"),
				"label list": func(ctx context.Context, svc *core.Service) error {
					_, err := svc.LabelList(ctx, core.LabelListRequest{Shared: human()})
					return err
				},
				"label propagate": func(ctx context.Context, svc *core.Service) error {
					_, err := svc.LabelPropagate(ctx, human(), "area", "APP-aaaaaa")
					return err
				},
			},
		},
		{
			name: "label key",
			forged: operationAfterSeed("op-forged", "mallory", "APP-aaaaaa", crdt.OpLabelSet,
				crdt.Payload{LabelKey: "area\x1b[2J", LabelValue: "core"}),
			character: "\x1b",
			place:     "label key",
			commands: map[string]serviceCommand{
				"ticket show": showTicket("APP-aaaaaa"),
				"label list": func(ctx context.Context, svc *core.Service) error {
					_, err := svc.LabelList(ctx, core.LabelListRequest{Shared: human()})
					return err
				},
			},
		},
		{
			name: "comment body",
			forged: operationAfterSeed("op-forged", "mallory", "APP-aaaaaa", crdt.OpCommentAdd,
				crdt.Payload{CommentID: commentID, CommentBody: "findme \x1b[2J"}),
			character: "\x1b",
			place:     "APP-aaaaaa-c111111 body",
			commands: map[string]serviceCommand{
				"ticket show":    showTicket("APP-aaaaaa"),
				"ticket history": showHistory("APP-aaaaaa"),
				"comment show":   showComment,
				"comment search": searchComments,
			},
		},
		{
			name: "comment author",
			forged: operationAfterSeed("op-forged", "mal\x1blory", "APP-aaaaaa", crdt.OpCommentAdd,
				crdt.Payload{CommentID: commentID, CommentBody: "findme"}),
			character: "\x1b",
			place:     "APP-aaaaaa-c111111 author",
			commands: map[string]serviceCommand{
				"ticket history": showHistory("APP-aaaaaa"),
				"comment show":   showComment,
				"comment search": searchComments,
			},
		},
		{
			name: "author of another operation",
			forged: operationAfterSeed("op-forged", "mal\x1blory", "APP-aaaaaa", crdt.OpStateSet,
				crdt.Payload{State: crdt.StateDeferred}),
			character: "\x1b",
			place:     "APP-aaaaaa state_set author",
			commands:  map[string]serviceCommand{"ticket history": showHistory("APP-aaaaaa")},
		},
	}
	for _, tc := range cases {
		for commandName, command := range tc.commands {
			t.Run(tc.name+" in "+commandName, func(t *testing.T) {
				t.Parallel()

				// Given: a workspace with one valid ticket and one forged operation.
				svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
				forgeOperations(t, store, tc.forged)

				// When
				err := command(t.Context(), svc)

				// Then
				requireIllegalTextError(t, err, tc.place, tc.character)
			})
		}
	}
}

func TestService_ForgedClaimAuthor_CommandsThatReadItFail(t *testing.T) {
	t.Parallel()

	commands := map[string]serviceCommand{
		"ticket show": showTicket("APP-aaaaaa"),
		"claim list": func(ctx context.Context, svc *core.Service) error {
			_, err := svc.ClaimList(ctx, core.ClaimListRequest{Shared: human()})
			return err
		},
		// The refusal of a claimed ticket names the claim's author.
		"claim acquire": func(ctx context.Context, svc *core.Service) error {
			_, err := svc.ClaimAcquire(ctx, core.ClaimAcquireRequest{Shared: human(), TicketID: "APP-aaaaaa"})
			return err
		},
		"claim release": func(ctx context.Context, svc *core.Service) error {
			_, err := svc.ClaimRelease(ctx, human(), "APP-aaaaaa", tokenOf("wrong"))
			return err
		},
		"claim break": func(ctx context.Context, svc *core.Service) error {
			_, err := svc.ClaimBreak(ctx, human(), "APP-aaaaaa")
			return err
		},
	}
	for name, command := range commands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: a claim whose author contains an escape sequence.
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			forgeClaim(t, store, "APP-aaaaaa", "mal\x1b[2Jlory")

			// When
			err := command(t.Context(), svc)

			// Then
			requireIllegalTextError(t, err, "APP-aaaaaa claim author", "\x1b")
		})
	}
}

func TestService_ForgedTitleSupersededByValidTitle_HistoryFails(t *testing.T) {
	t.Parallel()

	// Given: a forged title that a later update replaced, so only the history still has it.
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	forged := operationAfterSeed("op-forged", "mallory", "APP-aaaaaa", crdt.OpFieldUpdate,
		crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("a\x1b[2Jb")})
	replacement := operationAfterSeed("op-replacement", "alice", "APP-aaaaaa", crdt.OpFieldUpdate,
		crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Valid again")})
	replacement.CausalParent = new("op-forged")
	replacement.HLC.PhysicalMS++
	replacement.WallTimeMS++
	forgeOperations(t, store, forged, replacement)

	// When
	_, err := svc.TicketHistory(t.Context(), human(), "APP-aaaaaa")

	// Then
	requireIllegalTextError(t, err, "APP-aaaaaa title", "\x1b")
}

func TestService_ForgedTitle_NitHintDoesNotNameTheOtherCLI(t *testing.T) {
	t.Parallel()

	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	forgeOperations(t, store, operationAfterSeed("op-forged", "mallory", "APP-ffffff", crdt.OpTicketCreate,
		crdt.Payload{Title: "a\x1bb", Priority: crdt.PriorityP2, State: crdt.StateOpen}))
	shared := human()
	shared.Mode = core.ModeNit

	// When
	_, err := svc.TicketShow(t.Context(), shared, "APP-ffffff")

	// Then
	requireIllegalTextError(t, err, "APP-ffffff title", "\x1b")
	if refusal := asRefusal(t, err); strings.Contains(refusal.Hint+refusal.Detail, "nitpicking") {
		t.Errorf("the error names the other CLI: %v, hint %q", refusal, refusal.Hint)
	}
}

func TestService_LegalStoredText_IsReturnedUnchanged(t *testing.T) {
	t.Parallel()

	const (
		title       = "Tab\tand \u202eoverride"
		description = "Line one\r\nline two\n\U0001F469\u200d\U0001F4BB \u05e9\u05dc\u05d5\u05dd \u0645\u0631\u062d\u0628\u0627"
		body        = "First\n\nsecond \u202e \u2028 end"
	)
	// Given
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	comment := operationAfterSeed("op-comment", "\u05e9\u05dc\u05d5\u05dd", "APP-ffffff", crdt.OpCommentAdd,
		crdt.Payload{CommentID: "APP-ffffff-c111111", CommentBody: body, ObservedSlotOps: []string{"op-create"}})
	comment.CausalParent = new("op-create")
	comment.HLC.PhysicalMS++
	comment.WallTimeMS++
	forgeOperations(t, store,
		operationAfterSeed("op-create", "jos\u00e9", "APP-ffffff", crdt.OpTicketCreate,
			crdt.Payload{Title: title, Description: description, Priority: crdt.PriorityP2, State: crdt.StateOpen}),
		comment)

	// When
	view, err := svc.TicketShow(t.Context(), human(), "APP-ffffff")
	// Then
	if err != nil {
		t.Fatalf("TicketShow: %v", err)
	}
	got := []string{view.Title, view.Author, view.Description, view.Comments[0].Author, view.Comments[0].Body}
	want := []string{title, "jos\u00e9", description, "\u05e9\u05dc\u05d5\u05dd", body}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("stored text changed (-want +got):\n%s", diff)
	}
}

func TestService_WorkspaceDoctor_ForgedText_NamesEachTicketAndField(t *testing.T) {
	t.Parallel()

	comment := func(id, author, body string) crdt.Operation {
		return operationAfterSeed("op-forged", author, "APP-aaaaaa", crdt.OpCommentAdd,
			crdt.Payload{CommentID: id, CommentBody: body})
	}
	cases := []struct {
		name   string
		forge  func(*testing.T, *memory.Store)
		places []string
	}{
		{
			name: "every field of a ticket",
			forge: func(t *testing.T, store *memory.Store) {
				forgeOperations(t, store, operationAfterSeed("op-forged", "mal\x1blory", "APP-ffffff", crdt.OpTicketCreate,
					crdt.Payload{Title: "a\x1bb", Description: "a\x7fb", AcceptanceCriteria: "a\u009bb", Priority: crdt.PriorityP2, State: crdt.StateOpen}))
			},
			places: []string{
				"APP-ffffff acceptance_criteria (disallowed C1 control character U+009B)",
				"APP-ffffff author (disallowed C0 control character U+001B)",
				"APP-ffffff description (disallowed DEL character U+007F)",
				"APP-ffffff title (disallowed C0 control character U+001B)",
			},
		},
		{
			name: "label value",
			forge: func(t *testing.T, store *memory.Store) {
				forgeOperations(t, store, operationAfterSeed("op-forged", "mallory", "APP-aaaaaa", crdt.OpLabelSet,
					crdt.Payload{LabelKey: "area", LabelValue: "core\x1b"}))
			},
			places: []string{`APP-aaaaaa label "area" value (disallowed C0 control character U+001B)`},
		},
		{
			name: "comment",
			forge: func(t *testing.T, store *memory.Store) {
				forgeOperations(t, store, comment("APP-aaaaaa-c111111", "mal\x1blory", "a\x1bb"))
			},
			places: []string{
				"APP-aaaaaa-c111111 author (disallowed C0 control character U+001B)",
				"APP-aaaaaa-c111111 body (disallowed C0 control character U+001B)",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			tc.forge(t, store)

			// When
			report, err := svc.WorkspaceDoctor(t.Context(), human())
			// Then
			if err != nil {
				t.Fatalf("WorkspaceDoctor: %v", err)
			}
			if report.Healthy || len(report.Findings) != 1 {
				t.Fatalf("expected an unhealthy report with one finding, got %+v", report)
			}
			finding := report.Findings[0]
			if finding.CheckID != "workspace_integrity" || finding.Severity != "error" || len(finding.TicketIDs) != 0 || finding.Fixable {
				t.Errorf("unexpected finding: %+v", finding)
			}
			wantMessage := "stored text contains characters that are never valid: " + strings.Join(tc.places, ", ")
			if diff := cmp.Diff(wantMessage, finding.Message); diff != "" {
				t.Errorf("message (-want +got):\n%s", diff)
			}
		})
	}
}

func TestService_WorkspaceDoctor_ManyForgedFields_CountsThoseItDoesNotName(t *testing.T) {
	t.Parallel()

	// Given: seven tickets with a forged title.
	svc, store := newSeededWorkspace(t)
	for _, suffix := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		forgeOperations(t, store, operationAfterSeed("op-"+suffix, "mallory", "APP-"+strings.Repeat(suffix, 6), crdt.OpTicketCreate,
			crdt.Payload{Title: "a\x1bb", Priority: crdt.PriorityP2, State: crdt.StateOpen}))
	}

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), human())
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("expected one finding, got %+v", report.Findings)
	}
	message := report.Findings[0].Message
	if !strings.Contains(message, "APP-eeeeee title") || strings.Contains(message, "APP-ffffff") || !strings.HasSuffix(message, ", and 2 more") {
		t.Errorf("expected five named places and a count of the rest, got %q", message)
	}
}

func TestService_WorkspaceDoctor_ForgedText_OtherChecksStillRun(t *testing.T) {
	t.Parallel()

	// Given: a forged title, and a ticket whose parent does not exist.
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", Parent: "APP-zzzzzz"})
	forgeOperations(t, store, operationAfterSeed("op-forged", "mallory", "APP-ffffff", crdt.OpTicketCreate,
		crdt.Payload{Title: "a\x1bb", Priority: crdt.PriorityP2, State: crdt.StateOpen}))

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), human())
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	var checks []string
	for _, finding := range report.Findings {
		checks = append(checks, finding.CheckID)
	}
	if diff := cmp.Diff([]string{"dangling_parent", "workspace_integrity"}, checks); diff != "" {
		t.Errorf("checks (-want +got):\n%s", diff)
	}
}

func TestService_WorkspaceDoctor_ForgedTextOnlyInHistory_NamesIt(t *testing.T) {
	t.Parallel()

	// Given: a forged title that a later update replaced, so no stored row has it.
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	forged := operationAfterSeed("op-forged", "mallory", "APP-aaaaaa", crdt.OpFieldUpdate,
		crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("a\x1b[2Jb")})
	replacement := operationAfterSeed("op-replacement", "alice", "APP-aaaaaa", crdt.OpFieldUpdate,
		crdt.Payload{Field: crdt.FieldTitle, FieldValue: new("Valid again")})
	replacement.CausalParent = new("op-forged")
	replacement.HLC.PhysicalMS++
	replacement.WallTimeMS++
	forgeOperations(t, store, forged, replacement)

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), human())
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	if report.Healthy || len(report.Findings) != 1 || !strings.Contains(report.Findings[0].Message, "APP-aaaaaa title") {
		t.Errorf("expected one finding that names the title, got %+v", report)
	}
}

func TestService_ForgedRelationshipAuthor_HistoryFails(t *testing.T) {
	t.Parallel()

	// Given: a relationship, which belongs to two tickets, with a forged author.
	svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb"})
	forged := operationAfterSeed("op-forged", "mal\x1blory", "", crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedPresent})
	forged.CausalParent = nil
	forged.Endpoints = [2]string{"APP-aaaaaa", "APP-bbbbbb"}
	forgeOperations(t, store, forged)

	// When
	_, err := svc.TicketHistory(t.Context(), human(), "APP-bbbbbb")

	// Then
	requireIllegalTextError(t, err, "APP-aaaaaa and APP-bbbbbb related_set author", "\x1b")
}

// A comment lists the labels that changed without its author knowing, so the key of a label that
// no ticket has anymore can still be displayed.
func TestService_ForgedKeyOfRemovedLabel_CommandsThatDisplayTheCommentFail(t *testing.T) {
	t.Parallel()

	const commentID = "APP-aaaaaa-c111111"
	commands := map[string]serviceCommand{
		"ticket show": showTicket("APP-aaaaaa"),
		"comment show": func(ctx context.Context, svc *core.Service) error {
			_, err := svc.CommentShow(ctx, human(), commentID)
			return err
		},
		"comment search": func(ctx context.Context, svc *core.Service) error {
			_, err := svc.CommentSearch(ctx, core.CommentSearchRequest{Shared: human(), Query: "findme"})
			return err
		},
	}
	for name, command := range commands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Given: a forged label, a comment that does not know about it, and the label's removal.
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			labelSet := operationAfterSeed("op-1-set", "mallory", "APP-aaaaaa", crdt.OpLabelSet,
				crdt.Payload{LabelKey: "a\u009b2Jb", LabelValue: "core"})
			comment := operationAfterSeed("op-2-comment", "alice", "APP-aaaaaa", crdt.OpCommentAdd,
				crdt.Payload{CommentID: commentID, CommentBody: "findme", ObservedSlotOps: []string{opID("create", "APP-aaaaaa")}})
			comment.HLC.PhysicalMS++
			labelRemove := operationAfterSeed("op-3-remove", "mallory", "APP-aaaaaa", crdt.OpLabelRemove,
				crdt.Payload{LabelKey: "a\u009b2Jb"})
			labelRemove.CausalParent = new("op-1-set")
			labelRemove.HLC.PhysicalMS += 2
			forgeOperations(t, store, labelSet, comment, labelRemove)

			// When
			err := command(t.Context(), svc)

			// Then
			requireIllegalTextError(t, err, "APP-aaaaaa-c111111 possibly_diverged_slots", "\u009b")
		})
	}
}

// failingLabelsStore is a workspace whose labels cannot be read during inspection.
type failingLabelsStore struct {
	*memory.Store
	labelsErr error
}

type failingLabelsSession struct {
	core.ReadSession
	labelsErr error
}

func (s failingLabelsSession) LoadLabels([]string) (map[string]map[string]string, error) {
	return nil, s.labelsErr
}

func (s failingLabelsStore) InspectWorkspace(ctx context.Context, opts core.DiscoveryOptions, fn func(core.IntegrityReport, core.ReadSession) error) error {
	return s.Store.InspectWorkspace(ctx, opts, func(integrity core.IntegrityReport, r core.ReadSession) error {
		return fn(integrity, failingLabelsSession{ReadSession: r, labelsErr: s.labelsErr})
	})
}

func TestService_WorkspaceDoctor_StoredRowsCannotBeRead_ReportsIt(t *testing.T) {
	t.Parallel()

	// Given
	_, mem := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	store := failingLabelsStore{Store: mem, labelsErr: &core.StorageError{Kind: core.StorageWorkspaceCorrupt, Message: "labels unreadable"}}
	svc := core.NewService(mem, store, mem, mem, mem, fixedClock{}, cryptoRNG{})

	// When
	report, err := svc.WorkspaceDoctor(t.Context(), human())
	// Then
	if err != nil {
		t.Fatalf("WorkspaceDoctor: %v", err)
	}
	if report.Healthy || len(report.Findings) != 1 {
		t.Fatalf("expected an unhealthy report with one finding, got %+v", report)
	}
	if finding := report.Findings[0]; finding.CheckID != "workspace_integrity" || finding.Message != "labels unreadable" {
		t.Errorf("unexpected finding: %+v", finding)
	}
}

func TestService_WorkspaceDoctor_LockTimeoutReadingStoredRows_Fails(t *testing.T) {
	t.Parallel()

	// Given
	_, mem := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
	store := failingLabelsStore{Store: mem, labelsErr: &core.StorageError{Kind: core.StorageLockTimeout, Message: "busy"}}
	svc := core.NewService(mem, store, mem, mem, mem, fixedClock{}, cryptoRNG{})

	// When
	_, err := svc.WorkspaceDoctor(t.Context(), human())

	// Then
	if refusal := asRefusal(t, err); refusal.Reason != "lock_timeout" {
		t.Errorf("expected lock_timeout, got %v", refusal)
	}
}
