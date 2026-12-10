package np

import (
	"context"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildCommentGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"comment",
		"Append, inspect, and search immutable ticket comments",
		buildCommentAddCommand(state),
		buildCommentShowCommand(state),
		buildCommentSearchCommand(state),
	)
}

func buildCommentAddCommand(state *runState) *cli.Command {
	return newLeafCommand(
		state,
		"add",
		"Append an immutable GFM comment body from stdin JSON to any non-deleted ticket",
		true,
		[]cli.Flag{
			&cli.StringFlag{Name: "ticket", Required: true, Usage: "Target ticket ID"},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "comment add"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			body, err := decodeSingleRequiredTextPayload(st.rt, "body", command)
			if err != nil {
				return err
			}
			ticketID := cmd.String("ticket")

			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: ticketID, Field: "ticket_id"}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close after command completion.
				_ = ws.Close()
			}()

			c, err := ws.AddComment(ctx, ticketID, body, sf.Author)
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, commentAddReceipt{
				CommentID: c.ID,
				CreatedAt: formatTimestamp(c.CreatedAt),
			})
		},
	)
}

func buildCommentShowCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"show",
		"Retrieve a single immutable comment by comment ID (body is verbatim GFM)",
		positionalArg{usage: "<comment_id>", field: "comment_id", required: true},
		false,
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "comment show"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			commentID := cmd.Args().First()
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{{Raw: commentID, Field: "comment_id", IsComment: true}}, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			rec, err := ws.GetComment(ctx, commentID)
			if err != nil {
				return toCLIError(err, command)
			}
			return writeStdout(st.rt, command, commentSearchResultDTO{
				TicketID: rec.TicketID,
				Comment:  toCommentDTO(rec.Comment),
			})
		},
	)
}

func buildCommentSearchCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"search",
		"Search comment bodies across non-deleted tickets",
		positionalArg{usage: "<query>", field: "query", required: true},
		false,
		[]cli.Flag{
			&cli.StringFlag{Name: "ticket", Usage: "Scope to comments on ticket ID"},
			&cli.StringFlag{Name: "comment-author", Usage: "Scope to comments by author"},
			&cli.StringSliceFlag{Name: "label", Usage: "Scope by ticket label (key:value or key:*); repeatable"},
			&cli.StringFlag{Name: "parent", Usage: "Scope to direct children of parent ticket ID"},
			&cli.StringFlag{Name: "tree", Usage: "Scope to ticket and its descendants"},
			&cli.StringFlag{Name: "related-to", Usage: "Scope to tickets related to ticket ID"},
		},
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "comment search"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			query := cmd.Args().First()
			if err := nitpicking.ValidateNonWhitespaceText(query, "query"); err != nil {
				return toCLIError(err, command)
			}
			labels, err := parseLabelFilters(cmd.StringSlice("label"), command)
			if err != nil {
				return err
			}

			var commentAuthor string
			if cmd.IsSet("comment-author") {
				commentAuthor = cmd.String("comment-author")
				if err := nitpicking.ValidateAuthor(commentAuthor); err != nil {
					return toCLIError(err, command)
				}
			}

			var ids []idRef
			scope := nitpicking.SearchCommentsScope{
				Author: commentAuthor,
				Labels: labels,
			}
			if cmd.IsSet("ticket") {
				scope.TicketID = cmd.String("ticket")
				ids = append(ids, idRef{Raw: scope.TicketID, Field: "ticket_id"})
			}
			if cmd.IsSet("parent") {
				scope.ParentID = cmd.String("parent")
				ids = append(ids, idRef{Raw: scope.ParentID, Field: "parent_id"})
			}
			if cmd.IsSet("tree") {
				scope.TreeRootID = cmd.String("tree")
				ids = append(ids, idRef{Raw: scope.TreeRootID, Field: "tree_root_id"})
			}
			if cmd.IsSet("related-to") {
				scope.RelatedToID = cmd.String("related-to")
				ids = append(ids, idRef{Raw: scope.RelatedToID, Field: "related_to_id"})
			}

			ws, err := openWorkspace(ctx, st.rt, sf, ids, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			results, err := ws.SearchComments(ctx, query, scope)
			if err != nil {
				return toCLIError(err, command)
			}
			out := make([]commentSearchResultDTO, len(results))
			for i, r := range results {
				out[i] = commentSearchResultDTO{
					TicketID: r.TicketID,
					Comment:  toCommentDTO(r.Comment),
				}
			}
			return writeStdout(st.rt, command, out)
		},
	)
}
