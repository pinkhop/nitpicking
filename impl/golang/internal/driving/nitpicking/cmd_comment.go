package nitpicking

import (
	"context"

	"github.com/pinkhop/nitpicking/impl/golang/internal/driving/nitpicking/render"
	domain "github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	"github.com/urfave/cli/v3"
)

func buildCommentGroup(state *runState) *cli.Command {
	return newGroupCommand(
		"comment",
		"Add, view, and search immutable ticket comments",
		buildCommentAddCommand(state),
		buildCommentShowCommand(state),
		buildCommentSearchCommand(state),
	)
}

func buildCommentAddCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "ticket", Required: true, Usage: "Ticket ID to comment on"},
		&cli.StringFlag{Name: "body", Category: flagCategoryRequired, Usage: "GFM comment body (required unless --interactive)"},
		&cli.BoolFlag{Name: "interactive", Usage: "Prompt for comment body on stderr"},
	}

	return newLeafCommand(
		state,
		"add",
		"Append an immutable comment to any non-deleted ticket",
		sharedFlagRequirements{author: true},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "comment add"
			sf, err := resolveSharedFlags(cmd, st.rt, true, command)
			if err != nil {
				return err
			}
			interactive := cmd.Bool("interactive")
			if interactive {
				if err := requireInteractiveTTY(st.rt, command, "Pass --body \"...\" for non-interactive comment creation."); err != nil {
					return err
				}
			}

			var body string
			if cmd.IsSet("body") {
				body = cmd.String("body")
				if err := domain.ValidateNonWhitespaceText(body, "body"); err != nil {
					return toCLIError(err, command)
				}
			} else if !interactive {
				return validationErrWithHint("--body is required", "Pass --body \"...\" or use --interactive on a TTY.", command)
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

			if interactive {
				body, err = st.rt.Prompter.PromptCommentAdd(ctx, ticketID, body)
				if err != nil {
					return toCLIError(err, command)
				}
			}

			cmt, err := ws.AddComment(ctx, ticketID, body, sf.Author)
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderCommentAdded(st.rt.Stdout, st.rt.displayConfig(), cmt), command)
		},
	)
}

func buildCommentShowCommand(state *runState) *cli.Command {
	return newPositionalLeafCommand(
		state,
		"show",
		"Display a single comment and its owning ticket ID (renders GFM body wrapped on TTY, verbatim when piped)",
		positionalArg{usage: "<comment_id>", field: "comment_id", required: true},
		sharedFlagRequirements{},
		nil,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "comment show"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			commentID := cmd.Args().First()
			ws, err := openWorkspace(ctx, st.rt, sf, []idRef{
				{Raw: commentID, Field: "comment_id", IsComment: true},
			}, command)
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
			return renderResult(render.RenderCommentShow(st.rt.Stdout, st.rt.displayConfig(), rec), command)
		},
	)
}

func buildCommentSearchCommand(state *runState) *cli.Command {
	flags := []cli.Flag{
		&cli.StringFlag{Name: "ticket", Usage: "Scope to comments on a specific ticket ID"},
		&cli.StringFlag{Name: "comment-author", Usage: "Filter by comment author"},
		&cli.StringSliceFlag{Name: "label", Usage: "Scope to tickets matching label (repeatable, AND semantics)"},
		&cli.StringFlag{Name: "parent", Usage: "Scope to direct children of parent ticket ID"},
		&cli.StringFlag{Name: "tree", Usage: "Scope to ticket and its descendants"},
		&cli.StringFlag{Name: "related-to", Usage: "Scope to tickets related_to target ticket ID"},
	}

	return newPositionalLeafCommand(
		state,
		"search",
		"Search comment bodies across optional ticket, author, label, and graph scopes (renders GFM bodies wrapped on TTY, verbatim TSV when piped)",
		positionalArg{usage: "<query>", field: "query", required: true},
		sharedFlagRequirements{},
		flags,
		func(ctx context.Context, cmd *cli.Command, st *runState) error {
			const command = "comment search"
			sf, err := resolveSharedFlags(cmd, st.rt, false, command)
			if err != nil {
				return err
			}
			query := cmd.Args().First()
			if err := domain.ValidateNonWhitespaceText(query, "query"); err != nil {
				return toCLIError(err, command)
			}
			labels, err := parseLabelFilters(cmd.StringSlice("label"), command)
			if err != nil {
				return err
			}

			var commentAuthor string
			if cmd.IsSet("comment-author") {
				commentAuthor = cmd.String("comment-author")
				if err := domain.ValidateAuthor(commentAuthor); err != nil {
					return toCLIError(err, command)
				}
			}

			var ids []idRef
			var ticketID, parentID, treeRootID, relatedToID string
			if cmd.IsSet("ticket") {
				ticketID = cmd.String("ticket")
				ids = append(ids, idRef{Raw: ticketID, Field: "ticket_id"})
			}
			if cmd.IsSet("parent") {
				parentID = cmd.String("parent")
				ids = append(ids, idRef{Raw: parentID, Field: "parent_id"})
			}
			if cmd.IsSet("tree") {
				treeRootID = cmd.String("tree")
				ids = append(ids, idRef{Raw: treeRootID, Field: "tree_root_id"})
			}
			if cmd.IsSet("related-to") {
				relatedToID = cmd.String("related-to")
				ids = append(ids, idRef{Raw: relatedToID, Field: "related_to_id"})
			}

			ws, err := openWorkspace(ctx, st.rt, sf, ids, command)
			if err != nil {
				return err
			}
			defer func() {
				// Best-effort close on read-only command.
				_ = ws.Close()
			}()

			results, err := ws.SearchComments(ctx, query, domain.SearchCommentsScope{
				TicketID:    ticketID,
				Author:      commentAuthor,
				Labels:      labels,
				ParentID:    parentID,
				TreeRootID:  treeRootID,
				RelatedToID: relatedToID,
			})
			if err != nil {
				return toCLIError(err, command)
			}
			return renderResult(render.RenderCommentSearch(st.rt.Stdout, st.rt.displayConfig(), results), command)
		},
	)
}
