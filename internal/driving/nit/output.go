package nit

import (
	"encoding/json/v2"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

type errorContextJSON struct {
	TicketID       string   `json:"ticket_id,omitempty"`
	CommentID      string   `json:"comment_id,omitempty"`
	TicketIDs      []string `json:"ticket_ids,omitempty"`
	ExpectedPrefix string   `json:"expected_prefix,omitempty"`
	ActualPrefix   string   `json:"actual_prefix,omitempty"`
	OpID           string   `json:"op_id,omitempty"`
	ClaimAuthor    string   `json:"claim_author,omitempty"`
	ClaimedAt      string   `json:"claimed_at,omitempty"`
}

type errorEnvelopeJSON struct {
	Category  string            `json:"category"`
	Reason    string            `json:"reason"`
	Title     string            `json:"title"`
	Detail    string            `json:"detail"`
	ExitCode  int               `json:"exit_code"`
	Retryable *bool             `json:"retryable,omitempty"`
	Context   *errorContextJSON `json:"context,omitempty"`
	Hint      string            `json:"hint,omitempty"`
}

func formatErrorJSON(ce *core.Error) []byte {
	env := errorEnvelopeJSON{
		Category: ce.Category.String(),
		Reason:   ce.Reason,
		Title:    ce.Title,
		Detail:   ce.Detail,
		ExitCode: ce.Category.ExitCode(),
		Hint:     ce.Hint,
	}
	if ce.Category == core.CategoryStorageError {
		env.Retryable = new(ce.Retryable)
	}
	if ce.Context != nil {
		ctx := &errorContextJSON{
			TicketID:       ce.Context.TicketID,
			CommentID:      ce.Context.CommentID,
			TicketIDs:      ce.Context.TicketIDs,
			ExpectedPrefix: ce.Context.ExpectedPrefix,
			ActualPrefix:   ce.Context.ActualPrefix,
			OpID:           ce.Context.OpID,
			ClaimAuthor:    ce.Context.ClaimAuthor,
		}
		if ce.Context.ClaimedAtMS != nil {
			ctx.ClaimedAt = core.FormatTimestampRFC3339Millis(*ce.Context.ClaimedAtMS)
		}
		if ctx.TicketID != "" || ctx.CommentID != "" || len(ctx.TicketIDs) > 0 ||
			ctx.ExpectedPrefix != "" || ctx.ActualPrefix != "" || ctx.OpID != "" ||
			ctx.ClaimAuthor != "" || ctx.ClaimedAt != "" {
			env.Context = ctx
		}
	}
	b, err := marshalJSONLineBytes(env)
	if err != nil {
		return []byte(`{"category":"storage_error","reason":"json_marshal_error","title":"Internal error","detail":"failed to serialize error","exit_code":1}` + "\n")
	}
	return b
}

func marshalJSONLine(v any) ([]byte, error) {
	b, err := marshalJSONLineBytes(v)
	if err != nil {
		return nil, core.NewIOError("marshal JSON response", err)
	}
	return b, nil
}

func marshalJSONLineBytes(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append(escapeJSONForDisplay(b), '\n'), nil
}

// escapeJSONForDisplay replaces any DEL, C1 control, or invisible character reported by
// shared.IsUnsafeToDisplay in valid RFC 8259 JSON bytes with RFC 8259 \uXXXX escapes
// (using UTF-16 surrogate pairs for runes above U+FFFF).
//
// In valid RFC 8259 JSON, C0 controls (U+0000..U+001F) inside strings are already escaped by
// the JSON encoder, and no character at or above U+007F can appear outside a JSON string.
// Skipping bytes below 0x7F preserves insignificant JSON whitespace while escaping every
// unsafe display character that encoding/json/v2 emits raw inside JSON strings.
//
// When encoded contains no characters that need escaping, it is returned unchanged.
func escapeJSONForDisplay(encoded []byte) []byte {
	start := firstJSONRuneToEscape(encoded)
	if start < 0 {
		return encoded
	}
	out := make([]byte, 0, len(encoded)+16)
	out = append(out, encoded[:start]...)
	for i := start; i < len(encoded); {
		b := encoded[i]
		if b < 0x7F {
			out = append(out, b)
			i++
			continue
		}
		r, size := utf8.DecodeRune(encoded[i:])
		if isUnsafeJSONDisplayRune(r) {
			out = appendJSONUnicodeEscape(out, r)
		} else {
			out = append(out, encoded[i:i+size]...)
		}
		i += size
	}
	return out
}

func isUnsafeJSONDisplayRune(r rune) bool {
	return r >= 0x7F && shared.IsUnsafeToDisplay(r)
}

func firstJSONRuneToEscape(encoded []byte) int {
	for i := 0; i < len(encoded); {
		b := encoded[i]
		if b < 0x7F {
			i++
			continue
		}
		r, size := utf8.DecodeRune(encoded[i:])
		if isUnsafeJSONDisplayRune(r) {
			return i
		}
		i += size
	}
	return -1
}

const lowerHexDigits = "0123456789abcdef"

func appendJSONUnicodeEscape(dst []byte, r rune) []byte {
	if r <= 0xFFFF {
		return appendHexEscape4(dst, r)
	}
	r1, r2 := utf16.EncodeRune(r)
	dst = appendHexEscape4(dst, r1)
	return appendHexEscape4(dst, r2)
}

func appendHexEscape4(dst []byte, r rune) []byte {
	return append(dst,
		'\\', 'u',
		lowerHexDigits[(r>>12)&0xF],
		lowerHexDigits[(r>>8)&0xF],
		lowerHexDigits[(r>>4)&0xF],
		lowerHexDigits[r&0xF],
	)
}

type ticketSummaryJSON struct {
	TicketID   string `json:"ticket_id"`
	Title      string `json:"title"`
	Priority   string `json:"priority"`
	State      string `json:"state"`
	Ready      bool   `json:"ready"`
	Claimed    bool   `json:"claimed"`
	ChildCount int    `json:"child_count"`
}

func toTicketSummariesJSON(list []*core.TicketView) []ticketSummaryJSON {
	out := make([]ticketSummaryJSON, len(list))
	for i, tv := range list {
		out[i] = ticketSummaryJSON{
			TicketID:   tv.TicketID,
			Title:      tv.Title,
			Priority:   string(tv.Priority),
			State:      string(tv.State),
			Ready:      tv.Ready,
			Claimed:    tv.Claimed,
			ChildCount: tv.ChildCount,
		}
	}
	return out
}

type commentSummaryJSON struct {
	CommentID             string   `json:"comment_id"`
	Author                string   `json:"author"`
	Body                  *string  `json:"body,omitempty"`
	CreatedAt             string   `json:"created_at"`
	PossiblyDivergedSlots []string `json:"possibly_diverged_slots"`
}

type ticketShowJSON struct {
	TicketID           string               `json:"ticket_id"`
	Title              string               `json:"title"`
	Description        string               `json:"description"`
	AcceptanceCriteria string               `json:"acceptance_criteria"`
	Priority           string               `json:"priority"`
	State              string               `json:"state"`
	Author             string               `json:"author"`
	Parent             *string              `json:"parent"`
	Labels             map[string]string    `json:"labels"`
	CreatedAt          string               `json:"created_at"`
	Ready              bool                 `json:"ready"`
	ReasonsNotReady    []string             `json:"reasons_not_ready"`
	Claimed            bool                 `json:"claimed"`
	ClaimAuthor        *string              `json:"claim_author"`
	ClaimedAt          *string              `json:"claimed_at"`
	BlockedBy          []string             `json:"blocked_by"`
	Blocks             []string             `json:"blocks"`
	RelatedTo          []string             `json:"related_to"`
	Comments           []commentSummaryJSON `json:"comments"`
	ChildCount         int                  `json:"child_count"`
}

func toTicketShowJSON(tv *core.TicketView, includeComments bool) ticketShowJSON {
	var claimedAt *string
	if tv.ClaimedAtMS != nil {
		claimedAt = new(core.FormatTimestampRFC3339Millis(*tv.ClaimedAtMS))
	}
	cmts := make([]commentSummaryJSON, len(tv.Comments))
	for i, c := range tv.Comments {
		var bodyPtr *string
		if includeComments {
			bodyPtr = new(c.Body)
		}
		cmts[i] = commentSummaryJSON{
			CommentID:             c.CommentID,
			Author:                c.Author,
			Body:                  bodyPtr,
			CreatedAt:             core.FormatTimestampRFC3339Millis(c.CreatedAtMS),
			PossiblyDivergedSlots: c.PossiblyDivergedSlots,
		}
	}
	return ticketShowJSON{
		TicketID:           tv.TicketID,
		Title:              tv.Title,
		Description:        tv.Description,
		AcceptanceCriteria: tv.AcceptanceCriteria,
		Priority:           string(tv.Priority),
		State:              string(tv.State),
		Author:             tv.Author,
		Parent:             tv.Parent,
		Labels:             tv.Labels,
		CreatedAt:          core.FormatTimestampRFC3339Millis(tv.CreatedAtMS),
		Ready:              tv.Ready,
		ReasonsNotReady:    tv.ReasonsNotReady,
		Claimed:            tv.Claimed,
		ClaimAuthor:        tv.ClaimAuthor,
		ClaimedAt:          claimedAt,
		BlockedBy:          tv.BlockedBy,
		Blocks:             tv.Blocks,
		RelatedTo:          tv.RelatedTo,
		Comments:           cmts,
		ChildCount:         tv.ChildCount,
	}
}

type ticketCreateJSON struct {
	TicketID    string `json:"ticket_id"`
	CreatedAt   string `json:"created_at"`
	ClaimToken  string `json:"claim_token,omitempty"`
	ClaimAuthor string `json:"claim_author,omitempty"`
	ClaimedAt   string `json:"claimed_at,omitempty"`
}

type historyEntryJSON struct {
	OpID     string `json:"op_id"`
	OpType   string `json:"op_type"`
	Author   string `json:"author"`
	WallTime string `json:"wall_time"`
	Payload  any    `json:"payload"`
}

func toHistoryJSON(entries []crdt.HistoryEntry) []historyEntryJSON {
	out := make([]historyEntryJSON, len(entries))
	for i, e := range entries {
		var payload any
		switch e.OpType {
		case crdt.OpTicketCreate:
			payload = struct {
				Title              string  `json:"title"`
				Description        string  `json:"description"`
				AcceptanceCriteria string  `json:"acceptance_criteria"`
				Priority           string  `json:"priority"`
				State              string  `json:"state"`
				Parent             *string `json:"parent"`
			}{
				Title:              e.Payload.Title,
				Description:        e.Payload.Description,
				AcceptanceCriteria: e.Payload.AcceptanceCriteria,
				Priority:           string(e.Payload.Priority),
				State:              string(e.Payload.State),
				Parent:             e.Payload.Parent,
			}
		case crdt.OpFieldUpdate:
			payload = struct {
				Field string  `json:"field"`
				Value *string `json:"value"`
			}{
				Field: string(e.Payload.Field),
				Value: e.Payload.FieldValue,
			}
		case crdt.OpStateSet:
			payload = struct {
				State string `json:"state"`
			}{State: string(e.Payload.State)}
		case crdt.OpLabelSet:
			payload = struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			}{Key: e.Payload.LabelKey, Value: e.Payload.LabelValue}
		case crdt.OpLabelRemove:
			payload = struct {
				Key string `json:"key"`
			}{Key: e.Payload.LabelKey}
		case crdt.OpBlockingSet:
			payload = struct {
				TargetID  string `json:"target_id"`
				Direction string `json:"direction"`
			}{TargetID: e.Payload.TargetID, Direction: e.Payload.Direction}
		case crdt.OpRelatedSet:
			payload = struct {
				TargetID string `json:"target_id"`
				State    string `json:"state"`
			}{TargetID: e.Payload.TargetID, State: e.Payload.RelState}
		case crdt.OpCommentAdd:
			obs := e.Payload.ObservedSlotOps
			if obs == nil {
				obs = []string{}
			}
			payload = struct {
				CommentID       string   `json:"comment_id"`
				Body            string   `json:"body"`
				ObservedSlotOps []string `json:"observed_slot_ops"`
			}{
				CommentID:       e.Payload.CommentID,
				Body:            e.Payload.CommentBody,
				ObservedSlotOps: obs,
			}
		case crdt.OpBranchDismiss:
			payload = struct {
				DismissedOpID string `json:"dismissed_op_id"`
			}{DismissedOpID: e.Payload.DismissedOpID}
		default:
			payload = struct{}{}
		}
		out[i] = historyEntryJSON{
			OpID:     e.OpID,
			OpType:   string(e.OpType),
			Author:   e.Author,
			WallTime: core.FormatTimestampRFC3339Millis(int64(e.WallTimeMS)), // #nosec G115 -- bounded by MaxSafeUint
			Payload:  payload,
		}
	}
	return out
}

type claimEntryJSON struct {
	TicketID    string `json:"ticket_id"`
	Title       string `json:"title"`
	Priority    string `json:"priority"`
	State       string `json:"state"`
	ClaimAuthor string `json:"claim_author"`
	ClaimedAt   string `json:"claimed_at"`
}

type claimReceiptJSON struct {
	TicketID    string `json:"ticket_id"`
	ClaimToken  string `json:"claim_token"`
	ClaimAuthor string `json:"claim_author"`
	ClaimedAt   string `json:"claimed_at"`
}

type queryBlockedJSON struct {
	TicketID            string   `json:"ticket_id"`
	Title               string   `json:"title"`
	Priority            string   `json:"priority"`
	Claimed             bool     `json:"claimed"`
	DirectBlockerIDs    []string `json:"direct_blocker_ids"`
	InheritedBlockerIDs []string `json:"inherited_blocker_ids"`
}

type treeNodeJSON struct {
	TicketID   string          `json:"ticket_id"`
	Title      string          `json:"title"`
	Priority   string          `json:"priority"`
	State      string          `json:"state"`
	Ready      bool            `json:"ready"`
	Claimed    bool            `json:"claimed"`
	ChildCount int             `json:"child_count"`
	Focused    bool            `json:"focused"`
	Expanded   bool            `json:"expanded"`
	Children   []*treeNodeJSON `json:"children"`
}

func toTreeNodeJSON(n *core.TreeNode) *treeNodeJSON {
	children := make([]*treeNodeJSON, len(n.Children))
	for i, c := range n.Children {
		children[i] = toTreeNodeJSON(c)
	}
	return &treeNodeJSON{
		TicketID:   n.TicketID,
		Title:      n.Title,
		Priority:   string(n.Priority),
		State:      string(n.State),
		Ready:      n.Ready,
		Claimed:    n.Claimed,
		ChildCount: n.ChildCount,
		Focused:    n.Focused,
		Expanded:   n.Expanded,
		Children:   children,
	}
}

type commentMatchJSON struct {
	TicketID string             `json:"ticket_id"`
	Comment  commentSummaryJSON `json:"comment"`
}

func toCommentMatchJSON(m core.CommentMatch) commentMatchJSON {
	return commentMatchJSON{
		TicketID: m.TicketID,
		Comment: commentSummaryJSON{
			CommentID:             m.Comment.CommentID,
			Author:                m.Comment.Author,
			Body:                  new(m.Comment.Body),
			CreatedAt:             core.FormatTimestampRFC3339Millis(m.Comment.CreatedAtMS),
			PossiblyDivergedSlots: m.Comment.PossiblyDivergedSlots,
		},
	}
}
