package core

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// Text is validated before it is stored, so stored text that NPB1-TYPE-001 does not allow is
// corruption. The storage adapter cannot detect it: anyone who can edit the database file can
// also compute valid MACs for it. The sessions in this file therefore check text when it is read,
// so that no command can display an escape sequence from a forged database.

// storedText is one stored value that a user wrote, and where it is stored.
type storedText struct {
	owner    string // The ticket or comment that has the value. Empty if it is not known.
	field    string
	labelKey string // Set only for the value of a label.
	value    string
}

// place names where the text is stored, without showing the text itself. The other values in the
// name can be forged too, so characters that a terminal may not show as themselves are escaped.
func (t storedText) place() string {
	field := t.field
	if t.labelKey != "" {
		field = fmt.Sprintf("label %s value", strconv.QuoteToASCII(t.labelKey))
	}
	place := strings.TrimSpace(t.owner + " " + field)
	if !isSafeToDisplay(place) {
		return strconv.QuoteToASCII(place)
	}
	return place
}

func ticketTexts(ticket StoredTicket) []storedText {
	return []storedText{
		{owner: ticket.TicketID, field: "title", value: ticket.Title},
		{owner: ticket.TicketID, field: "author", value: ticket.Author},
		{owner: ticket.TicketID, field: "description", value: ticket.Description},
		{owner: ticket.TicketID, field: "acceptance_criteria", value: ticket.AcceptanceCriteria},
	}
}

// commentTexts includes the slots that the comment lists as possibly diverged, because the name of
// a label slot contains the label's key.
func commentTexts(comment StoredComment) []storedText {
	texts := []storedText{
		{owner: comment.CommentID, field: "author", value: comment.Author},
		{owner: comment.CommentID, field: "body", value: comment.Body},
	}
	for _, slot := range comment.PossiblyDivergedSlots {
		texts = append(texts, storedText{owner: comment.CommentID, field: "possibly_diverged_slots", value: slot})
	}
	return texts
}

// labelTexts returns the key and the value of one label. ticketID is empty for a label that is
// counted over several tickets.
func labelTexts(ticketID, key, value string) []storedText {
	return []storedText{
		{owner: ticketID, field: "label key", value: key},
		{owner: ticketID, field: "label value", labelKey: key, value: value},
	}
}

// claimTexts leaves out the owner if the claim's ticket ID is not one. Someone who forged the claim
// may have put any text there.
func claimTexts(claim ClaimRecord) []storedText {
	owner := ""
	if IsCanonicalTicketID(claim.TicketID) {
		owner = claim.TicketID
	}
	return []storedText{{owner: owner, field: "claim author", value: claim.ClaimAuthor}}
}

// RequireLegalClaimText fails with StorageWorkspaceCorrupt if claim contains text that NPB1-TYPE-001
// does not allow. No command can read such a claim, so a storage adapter must report it as damage.
func RequireLegalClaimText(claim ClaimRecord) error {
	return requireLegalText(slices.Values(claimTexts(claim)))
}

func labelCountTexts(count StoredLabelCount) []storedText {
	return labelTexts("", count.KeyLower, count.Value)
}

// operationTexts returns the text in one operation, named like the stored values that it
// produces. It checks every text field whatever the operation type is, because a forged operation
// can have any of them.
func operationTexts(op crdt.Operation) []storedText {
	owner := op.TicketID
	isPairScoped := op.Endpoints != [2]string{}
	if isPairScoped {
		owner = op.Endpoints[0] + " and " + op.Endpoints[1]
	}
	author := storedText{owner: owner, field: string(op.OpType) + " author", value: op.Author}
	switch op.OpType {
	case crdt.OpTicketCreate:
		author.field = "author"
	case crdt.OpCommentAdd:
		author.owner, author.field = op.Payload.CommentID, "author"
	default:
	}

	payload := op.Payload
	texts := []storedText{
		author,
		{owner: owner, field: "title", value: payload.Title},
		{owner: owner, field: "description", value: payload.Description},
		{owner: owner, field: "acceptance_criteria", value: payload.AcceptanceCriteria},
		{owner: payload.CommentID, field: "body", value: payload.CommentBody},
	}
	if payload.FieldValue != nil {
		texts = append(texts, storedText{owner: owner, field: string(payload.Field), value: *payload.FieldValue})
	}
	return append(texts, labelTexts(owner, payload.LabelKey, payload.LabelValue)...)
}

// textsOfAll yields the text of each row in order.
func textsOfAll[Row any](rows iter.Seq[Row], textsOf func(Row) []storedText) iter.Seq[storedText] {
	return func(yield func(storedText) bool) {
		for row := range rows {
			for _, text := range textsOf(row) {
				if !yield(text) {
					return
				}
			}
		}
	}
}

// rowsByID yields the values of rows in the order of their keys, so that the same workspace always
// gives the same error.
func rowsByID[Row any](rows map[string]Row) iter.Seq[Row] {
	return func(yield func(Row) bool) {
		for _, id := range slices.Sorted(maps.Keys(rows)) {
			if !yield(rows[id]) {
				return
			}
		}
	}
}

func textsOfLabelsByTicket(labelsByTicket map[string]map[string]string) iter.Seq[storedText] {
	return func(yield func(storedText) bool) {
		for _, ticketID := range slices.Sorted(maps.Keys(labelsByTicket)) {
			labels := labelsByTicket[ticketID]
			for _, key := range slices.Sorted(maps.Keys(labels)) {
				for _, text := range labelTexts(ticketID, key, labels[key]) {
					if !yield(text) {
						return
					}
				}
			}
		}
	}
}

func textsOfCommentsByTicket(commentsByTicket map[string][]StoredComment) iter.Seq[storedText] {
	return textsOfAll(rowsByID(commentsByTicket), func(comments []StoredComment) []storedText {
		return slices.Collect(textsOfAll(slices.Values(comments), commentTexts))
	})
}

// requireLegalText fails with StorageWorkspaceCorrupt if a text contains a character that
// NPB1-TYPE-001 does not allow. The error does not show the text.
func requireLegalText(texts iter.Seq[storedText]) error {
	for text := range texts {
		if err := crdt.ValidateAssignables(text.value); err != nil {
			return &StorageError{
				Kind:    StorageWorkspaceCorrupt,
				Message: fmt.Sprintf("stored text is not valid: %s (%v)", text.place(), err),
			}
		}
	}
	return nil
}

// legalTextReadSession is a ReadSession that fails instead of returning text that NPB1-TYPE-001
// does not allow. It does not embed the session, because a method added to ReadSession would then
// return unchecked text without anyone noticing.
type legalTextReadSession struct {
	unchecked ReadSession
}

var _ ReadSession = legalTextReadSession{}

func (s legalTextReadSession) Metadata() WorkspaceInfo {
	return s.unchecked.Metadata()
}

func (s legalTextReadSession) GetTickets(ticketIDs []string) (map[string]StoredTicket, error) {
	tickets, err := s.unchecked.GetTickets(ticketIDs)
	if err != nil {
		return nil, err
	}
	return tickets, requireLegalText(textsOfAll(rowsByID(tickets), ticketTexts))
}

func (s legalTextReadSession) HasTicketIDInHistory(ticketID string) (bool, error) {
	return s.unchecked.HasTicketIDInHistory(ticketID)
}

func (s legalTextReadSession) QueryTickets(q TicketQuery) ([]StoredTicket, error) {
	tickets, err := s.unchecked.QueryTickets(q)
	if err != nil {
		return nil, err
	}
	return tickets, requireLegalText(textsOfAll(slices.Values(tickets), ticketTexts))
}

func (s legalTextReadSession) LoadAncestors(ticketIDs []string) (map[string]StoredTicket, error) {
	tickets, err := s.unchecked.LoadAncestors(ticketIDs)
	if err != nil {
		return nil, err
	}
	return tickets, requireLegalText(textsOfAll(rowsByID(tickets), ticketTexts))
}

func (s legalTextReadSession) LoadSubtrees(rootIDs []string, maxDepth int) (map[string]StoredTicket, error) {
	tickets, err := s.unchecked.LoadSubtrees(rootIDs, maxDepth)
	if err != nil {
		return nil, err
	}
	return tickets, requireLegalText(textsOfAll(rowsByID(tickets), ticketTexts))
}

func (s legalTextReadSession) LoadRelationships(ticketIDs []string) (map[string]TicketRelationships, error) {
	return s.unchecked.LoadRelationships(ticketIDs)
}

func (s legalTextReadSession) LoadActiveGraph() (ActiveGraph, error) {
	graph, err := s.unchecked.LoadActiveGraph()
	if err != nil {
		return ActiveGraph{}, err
	}
	return graph, requireLegalText(textsOfAll(rowsByID(graph.Tickets), ticketTexts))
}

func (s legalTextReadSession) LoadLabels(ticketIDs []string) (map[string]map[string]string, error) {
	labelsByTicket, err := s.unchecked.LoadLabels(ticketIDs)
	if err != nil {
		return nil, err
	}
	return labelsByTicket, requireLegalText(textsOfLabelsByTicket(labelsByTicket))
}

func (s legalTextReadSession) ListLabels(ancestors, descendants PresenceFilter) ([]StoredLabelCount, error) {
	counts, err := s.unchecked.ListLabels(ancestors, descendants)
	if err != nil {
		return nil, err
	}
	return counts, requireLegalText(textsOfAll(slices.Values(counts), labelCountTexts))
}

func (s legalTextReadSession) GetComment(commentID string) (StoredComment, bool, error) {
	comment, found, err := s.unchecked.GetComment(commentID)
	if err != nil || !found {
		return StoredComment{}, false, err
	}
	return comment, true, requireLegalText(slices.Values(commentTexts(comment)))
}

func (s legalTextReadSession) LoadComments(ticketIDs []string) (map[string][]StoredComment, error) {
	commentsByTicket, err := s.unchecked.LoadComments(ticketIDs)
	if err != nil {
		return nil, err
	}
	return commentsByTicket, requireLegalText(textsOfCommentsByTicket(commentsByTicket))
}

func (s legalTextReadSession) SearchComments(q CommentQuery) ([]StoredComment, error) {
	comments, err := s.unchecked.SearchComments(q)
	if err != nil {
		return nil, err
	}
	return comments, requireLegalText(textsOfAll(slices.Values(comments), commentTexts))
}

func (s legalTextReadSession) GetClaim(ticketID string) (ClaimRecord, bool, error) {
	claim, found, err := s.unchecked.GetClaim(ticketID)
	if err != nil || !found {
		return ClaimRecord{}, false, err
	}
	return claim, true, requireLegalText(slices.Values(claimTexts(claim)))
}

func (s legalTextReadSession) LoadClaims(ticketIDs []string) (map[string]ClaimRecord, error) {
	claims, err := s.unchecked.LoadClaims(ticketIDs)
	if err != nil {
		return nil, err
	}
	return claims, requireLegalText(textsOfAll(rowsByID(claims), claimTexts))
}

func (s legalTextReadSession) ListClaims() ([]ClaimRecord, error) {
	claims, err := s.unchecked.ListClaims()
	if err != nil {
		return nil, err
	}
	return claims, requireLegalText(textsOfAll(slices.Values(claims), claimTexts))
}

func (s legalTextReadSession) ReadTallies() (WorkspaceTallies, error) {
	return s.unchecked.ReadTallies()
}

func (s legalTextReadSession) OperationsForTickets(ticketIDs []string) ([]crdt.Operation, error) {
	ops, err := s.unchecked.OperationsForTickets(ticketIDs)
	if err != nil {
		return nil, err
	}
	return ops, requireLegalText(textsOfAll(slices.Values(ops), operationTexts))
}

func (s legalTextReadSession) AllOperations() ([]crdt.Operation, error) {
	ops, err := s.unchecked.AllOperations()
	if err != nil {
		return nil, err
	}
	return ops, requireLegalText(textsOfAll(slices.Values(ops), operationTexts))
}

// legalTextWriteSession is legalTextReadSession for a write session. It does not check what it
// writes, because each command validates its own input.
type legalTextWriteSession struct {
	legalTextReadSession
	writer WriteSession
}

var _ WriteSession = legalTextWriteSession{}

func newLegalTextWriteSession(w WriteSession) legalTextWriteSession {
	return legalTextWriteSession{legalTextReadSession: legalTextReadSession{unchecked: w}, writer: w}
}

func (s legalTextWriteSession) AppendOperations(ops []crdt.Operation, newHLC crdt.HLC) error {
	return s.writer.AppendOperations(ops, newHLC)
}

func (s legalTextWriteSession) ReplaceAllOperations(ops []crdt.Operation, newReplicaID string, newHLC crdt.HLC) error {
	return s.writer.ReplaceAllOperations(ops, newReplicaID, newHLC)
}

func (s legalTextWriteSession) PutClaim(claim ClaimRecord) error {
	return s.writer.PutClaim(claim)
}

func (s legalTextWriteSession) DeleteClaim(ticketID string) error {
	return s.writer.DeleteClaim(ticketID)
}

func (s legalTextWriteSession) ClearAllClaims() error {
	return s.writer.ClearAllClaims()
}

// maxPlacesInIllegalTextMessage limits how many places one illegal text finding names.
const maxPlacesInIllegalTextMessage = 5

// describeIllegalText names the places in a workspace whose text NPB1-TYPE-001 does not allow, and
// is empty if there are none. r must be an unchecked session, and ops all that it has.
// The stored rows are checked as well as the operations, because a forged row can differ from the
// operations that it should come from. drifts adds the tickets of rows that belong to no stored
// ticket. Claims are left out, because the storage adapter checks them with RequireLegalClaimText.
//
// The description names the tickets because the finding's own ticket_ids must be empty
// (NP-DIAGNOSTICS-002).
func describeIllegalText(r ReadSession, drifts []MaterializedTableDrift, ops []crdt.Operation) (string, error) {
	graph, err := r.LoadActiveGraph()
	if err != nil {
		return "", err
	}
	ticketIDs := slices.Collect(maps.Keys(graph.Tickets))
	for _, drift := range drifts {
		ticketIDs = append(ticketIDs, drift.TicketIDs...)
	}
	slices.Sort(ticketIDs)
	ticketIDs = slices.Compact(ticketIDs)

	labelsByTicket, err := r.LoadLabels(ticketIDs)
	if err != nil {
		return "", err
	}
	commentsByTicket, err := r.LoadComments(ticketIDs)
	if err != nil {
		return "", err
	}

	sources := []iter.Seq[storedText]{
		textsOfAll(slices.Values(ops), operationTexts),
		textsOfAll(rowsByID(graph.Tickets), ticketTexts),
		textsOfLabelsByTicket(labelsByTicket),
		textsOfCommentsByTicket(commentsByTicket),
	}
	// An operation and the row that it produced have the same text, so a place can occur twice.
	places := make(map[string]bool)
	for _, texts := range sources {
		for text := range texts {
			if err := crdt.ValidateAssignables(text.value); err != nil {
				places[fmt.Sprintf("%s (%v)", text.place(), err)] = true
			}
		}
	}
	if len(places) == 0 {
		return "", nil
	}

	sorted := slices.Sorted(maps.Keys(places))
	named := strings.Join(sorted[:min(len(sorted), maxPlacesInIllegalTextMessage)], ", ")
	if unnamed := len(sorted) - maxPlacesInIllegalTextMessage; unnamed > 0 {
		named += fmt.Sprintf(", and %d more", unnamed)
	}
	return "stored text contains characters that are never valid: " + named, nil
}
