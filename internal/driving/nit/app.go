package nit

import (
	"context"
	"errors"

	"github.com/urfave/cli/v3"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/driving/interrupt"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// Run executes the nit CLI with args and returns the process exit code (0..6).
func Run(
	ctx context.Context,
	svc TicketService,
	rng core.ForGeneratingRandomness,
	streams shared.IOStreams,
	env shared.EnvLookup,
	cwd string,
	args []string,
) int {
	// Bare invocation: zero args and zero flags -> plain Markdown orientation (NP-NIT-001).
	if len(args) <= 1 {
		return shared.WriteStdoutOrReport(streams.Stdout, streams.Stderr, []byte(bareOrientationMarkdown), "", formatErrorJSON)
	}

	// Commands refuse to read a terminal, so this does not need to be a terminal reader.
	streams.Stdin = interrupt.NewReader(ctx, streams.Stdin)

	var outBytes []byte
	var committedTicketID string

	root := buildRootCommand(svc, rng, streams, env, cwd, &outBytes, &committedTicketID)
	err := shared.ConfigureAndRun(ctx, root, args, streams)
	if err != nil {
		ce, ok := errors.AsType[*core.Error](err)
		if !ok {
			ce = core.NewError(core.CategoryValidationError, "invalid_cli_syntax", "Invalid command syntax", err.Error())
		}
		// A signal canceled the command, and the process is about to end by that signal.
		if ctx.Err() != nil {
			return ce.Category.ExitCode()
		}
		if streams.Stderr != nil {
			// Best-effort write of JSON error envelope before exiting with non-zero code.
			_, _ = streams.Stderr.Write(formatErrorJSON(ce))
		}
		return ce.Category.ExitCode()
	}

	if len(outBytes) > 0 {
		return shared.WriteStdoutOrReport(streams.Stdout, streams.Stderr, outBytes, committedTicketID, formatErrorJSON)
	}
	return 0
}

func buildRootCommand(
	svc TicketService,
	rng core.ForGeneratingRandomness,
	streams shared.IOStreams,
	env shared.EnvLookup,
	cwd string,
	outBytes *[]byte,
	committedTicketID *string,
) *cli.Command {
	sharedFlags := shared.SharedFlags()
	setJSON := func(v any) error {
		b, err := marshalJSONLine(v)
		if err != nil {
			return err
		}
		*outBytes = b
		return nil
	}

	root := &cli.Command{
		Name:  "nit",
		Usage: "Agent-safe JSON-only CLI for local .np/ ticket workspaces",
		Flags: sharedFlags,
		Commands: []*cli.Command{
			{
				Name:  "ready",
				Usage: "List ready leaf tickets",
				Flags: append(shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
					IncludeLabel:     true,
					IncludeParent:    true,
					IncludeAncestors: true,
					IncludePriority:  true,
					IncludeCreatedBy: true,
				}), &cli.StringSliceFlag{Name: "order-by", Usage: "Repeatable sort criterion (field[:asc|desc])"}),
				Action: func(ctx context.Context, cmd *cli.Command) error {
					if err := shared.CheckExactArgs(cmd, 0); err != nil {
						return err
					}
					sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
					if err != nil {
						return err
					}
					list, err := svc.Ready(ctx, core.ReadyRequest{
						Shared:       sh,
						Labels:       cmd.StringSlice("label"),
						Parent:       cmd.String("parent"),
						ParentSet:    cmd.IsSet("parent"),
						Ancestors:    shared.SingleStringFlagSlice(cmd, "ancestors"),
						Priorities:   cmd.StringSlice("priority"),
						CreatedBy:    cmd.String("created-by"),
						CreatedBySet: cmd.IsSet("created-by"),
						OrderBy:      cmd.StringSlice("order-by"),
					})
					if err != nil {
						return err
					}
					return setJSON(toTicketSummariesJSON(list))
				},
			},
			{
				Name:   "ticket",
				Usage:  "Create, inspect, update, and view ticket history or progress",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:  "create",
						Usage: "Create an open or deferred ticket from stdin JSON",
						Flags: []cli.Flag{
							shared.BoolWithInverse("claim", "Atomically claim the created ticket", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							req, err := parseTicketCreateStdin(streams)
							if err != nil {
								return err
							}
							req.Shared = sh
							req.Claim = cmd.Bool("claim")
							res, err := svc.TicketCreate(ctx, req)
							if err != nil {
								return err
							}
							*committedTicketID = res.TicketID
							out := ticketCreateJSON{
								TicketID:  res.TicketID,
								CreatedAt: core.FormatTimestampRFC3339Millis(res.CreatedAtMS),
							}
							if res.Claimed {
								out.ClaimToken = res.ClaimToken
								out.ClaimAuthor = res.ClaimAuthor
								out.ClaimedAt = core.FormatTimestampRFC3339Millis(res.ClaimedAtMS)
							}
							return setJSON(out)
						},
					},
					{
						Name:      "show",
						Usage:     "Show full ticket details",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							shared.BoolWithInverse("include-comments", "Include full comment bodies", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							tv, err := svc.TicketShow(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							return setJSON(toTicketShowJSON(tv, cmd.Bool("include-comments")))
						},
					},
					{
						Name:      "update",
						Usage:     "Partially update ticket fields or parent from stdin JSON",
						ArgsUsage: "<ticket_id>",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							req, err := parseTicketUpdateStdin(streams)
							if err != nil {
								return err
							}
							req.Shared = sh
							req.TicketID = cmd.Args().Get(0)
							if _, err := svc.TicketUpdate(ctx, req); err != nil {
								return err
							}
							return setJSON(struct{}{})
						},
					},
					{
						Name:      "history",
						Usage:     "Show immutable CRDT audit history for a ticket",
						ArgsUsage: "<ticket_id>",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							entries, err := svc.TicketHistory(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							return setJSON(toHistoryJSON(entries))
						},
					},
					{
						Name:      "progress",
						Usage:     "Show non-deleted descendant counts by state",
						ArgsUsage: "<ticket_id>",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.TicketProgress(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							return setJSON(struct {
								TicketID          string `json:"ticket_id"`
								Open              int    `json:"open"`
								Deferred          int    `json:"deferred"`
								Closed            int    `json:"closed"`
								Total             int    `json:"total"`
								DescendantsClosed bool   `json:"descendants_closed"`
							}{
								TicketID:          res.TicketID,
								Open:              res.Open,
								Deferred:          res.Deferred,
								Closed:            res.Closed,
								Total:             res.Total,
								DescendantsClosed: res.DescendantsClosed,
							})
						},
					},
				},
			},
			{
				Name:   "state",
				Usage:  "Close, defer, and undefer tickets",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:      "close",
						Usage:     "Close an open or deferred ticket with closing_reason on stdin",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "claim-token", Usage: "Claim token authorizing state transition"},
							shared.BoolWithInverse("retain-claim", "Keep active claim after closing", false),
							shared.BoolWithInverse("cascade", "Close all non-closed descendants", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							tok, err := shared.OptionalClaimToken(cmd)
							if err != nil {
								return err
							}
							reason, err := parseStateCloseStdin(streams)
							if err != nil {
								return err
							}
							res, err := svc.StateClose(ctx, core.StateCloseRequest{
								Shared:        sh,
								TicketID:      cmd.Args().Get(0),
								ClosingReason: reason,
								Token:         tok,
								RetainClaim:   cmd.Bool("retain-claim"),
								Cascade:       cmd.Bool("cascade"),
							})
							if err != nil {
								return err
							}
							return setJSON(struct {
								TransitionedIDs   []string `json:"transitioned_ids"`
								SkippedClaimedIDs []string `json:"skipped_claimed_ids"`
							}{
								TransitionedIDs:   res.TransitionedIDs,
								SkippedClaimedIDs: res.SkippedClaimedIDs,
							})
						},
					},
					{
						Name:      "defer",
						Usage:     "Transition an open ticket to deferred",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "claim-token", Usage: "Claim token authorizing state transition"},
							shared.BoolWithInverse("retain-claim", "Keep active claim after deferring", false),
							shared.BoolWithInverse("cascade", "Defer open descendants", false),
							&cli.StringFlag{Name: "on-claimed", Usage: "Handling for claimed descendants (fail|skip)", Value: "fail"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							tok, err := shared.OptionalClaimToken(cmd)
							if err != nil {
								return err
							}
							res, err := svc.StateDefer(ctx, core.StateDeferRequest{
								Shared:       sh,
								TicketID:     cmd.Args().Get(0),
								Token:        tok,
								RetainClaim:  cmd.Bool("retain-claim"),
								Cascade:      cmd.Bool("cascade"),
								OnClaimed:    core.OnClaimedMode(cmd.String("on-claimed")),
								OnClaimedSet: cmd.IsSet("on-claimed"),
							})
							if err != nil {
								return err
							}
							return setJSON(struct {
								TransitionedIDs   []string `json:"transitioned_ids"`
								SkippedClaimedIDs []string `json:"skipped_claimed_ids"`
							}{
								TransitionedIDs:   res.TransitionedIDs,
								SkippedClaimedIDs: res.SkippedClaimedIDs,
							})
						},
					},
					{
						Name:      "undefer",
						Usage:     "Transition deferred ticket(s) to open",
						ArgsUsage: "[<ticket_id>]",
						Flags: append(
							shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
								IncludeLabel:       true,
								IncludeParent:      true,
								IncludeAncestors:   true,
								IncludeDescendants: true,
								IncludePriority:    true,
								IncludeUnclaimed:   true,
								IncludeCreatedBy:   true,
							}),
							&cli.StringFlag{Name: "claim-token", Usage: "Claim token authorizing single-ticket transition"},
							shared.BoolWithInverse("retain-claim", "Keep active claim after undeferring", false),
							shared.BoolWithInverse("cascade", "Undefer deferred descendants", false),
							&cli.StringFlag{Name: "on-claimed", Usage: "Handling for claimed targets (fail|skip)", Value: "fail"},
						),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckMaxArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							tok, err := shared.OptionalClaimToken(cmd)
							if err != nil {
								return err
							}
							res, err := svc.StateUndefer(ctx, core.StateUndeferRequest{
								Shared:         sh,
								TicketID:       cmd.Args().Get(0),
								TicketIDSet:    cmd.Args().Len() > 0,
								Labels:         cmd.StringSlice("label"),
								Parent:         cmd.String("parent"),
								ParentSet:      cmd.IsSet("parent"),
								Ancestors:      shared.SingleStringFlagSlice(cmd, "ancestors"),
								Descendants:    shared.SingleStringFlagSlice(cmd, "descendants"),
								Priorities:     cmd.StringSlice("priority"),
								Unclaimed:      cmd.Bool("unclaimed"),
								CreatedBy:      cmd.String("created-by"),
								CreatedBySet:   cmd.IsSet("created-by"),
								Token:          tok,
								RetainClaim:    cmd.Bool("retain-claim"),
								RetainClaimSet: cmd.IsSet("retain-claim"),
								Cascade:        cmd.Bool("cascade"),
								OnClaimed:      core.OnClaimedMode(cmd.String("on-claimed")),
								OnClaimedSet:   cmd.IsSet("on-claimed"),
							})
							if err != nil {
								return err
							}
							return setJSON(struct {
								TransitionedIDs   []string `json:"transitioned_ids"`
								SkippedClaimedIDs []string `json:"skipped_claimed_ids"`
							}{
								TransitionedIDs:   res.TransitionedIDs,
								SkippedClaimedIDs: res.SkippedClaimedIDs,
							})
						},
					},
				},
			},
			{
				Name:   "claim",
				Usage:  "List, acquire, claim next ready, and release local claims",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:  "list",
						Usage: "List active local claims (omitting tokens)",
						Flags: append(shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeState:       true,
							IncludeLabel:       true,
							IncludePriority:    true,
							IncludeParent:      true,
							IncludeAncestors:   true,
							IncludeDescendants: true,
							IncludeReady:       true,
							IncludeCreatedBy:   true,
						}), &cli.StringSliceFlag{Name: "order-by", Usage: "Repeatable sort criterion (field[:asc|desc])"}),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							list, err := svc.ClaimList(ctx, core.ClaimListRequest{
								Shared:       sh,
								States:       cmd.StringSlice("state"),
								Labels:       cmd.StringSlice("label"),
								Priorities:   cmd.StringSlice("priority"),
								Parent:       cmd.String("parent"),
								ParentSet:    cmd.IsSet("parent"),
								Ancestors:    shared.SingleStringFlagSlice(cmd, "ancestors"),
								Descendants:  shared.SingleStringFlagSlice(cmd, "descendants"),
								Ready:        cmd.Bool("ready"),
								NotReady:     cmd.Bool("not-ready"),
								CreatedBy:    cmd.String("created-by"),
								CreatedBySet: cmd.IsSet("created-by"),
								OrderBy:      cmd.StringSlice("order-by"),
							})
							if err != nil {
								return err
							}
							out := make([]claimEntryJSON, len(list))
							for i, tv := range list {
								out[i] = claimEntryJSON{
									TicketID:    tv.TicketID,
									Title:       tv.Title,
									Priority:    string(tv.Priority),
									State:       string(tv.State),
									ClaimAuthor: *tv.ClaimAuthor,
									ClaimedAt:   core.FormatTimestampRFC3339Millis(*tv.ClaimedAtMS),
								}
							}
							return setJSON(out)
						},
					},
					{
						Name:      "acquire",
						Usage:     "Acquire an exclusive local claim on a ticket",
						ArgsUsage: "<ticket_id>",
						Flags: shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeState:       true,
							IncludeLabel:       true,
							IncludePriority:    true,
							IncludeParent:      true,
							IncludeAncestors:   true,
							IncludeDescendants: true,
							IncludeReady:       true,
							IncludeCreatedBy:   true,
						}),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							rec, err := svc.ClaimAcquire(ctx, core.ClaimAcquireRequest{
								Shared:       sh,
								TicketID:     cmd.Args().Get(0),
								States:       cmd.StringSlice("state"),
								Labels:       cmd.StringSlice("label"),
								Priorities:   cmd.StringSlice("priority"),
								Parent:       cmd.String("parent"),
								ParentSet:    cmd.IsSet("parent"),
								Ancestors:    shared.SingleStringFlagSlice(cmd, "ancestors"),
								Descendants:  shared.SingleStringFlagSlice(cmd, "descendants"),
								Ready:        cmd.Bool("ready"),
								NotReady:     cmd.Bool("not-ready"),
								CreatedBy:    cmd.String("created-by"),
								CreatedBySet: cmd.IsSet("created-by"),
							})
							if err != nil {
								return err
							}
							*committedTicketID = rec.TicketID
							return setJSON(claimReceiptJSON{
								TicketID:    rec.TicketID,
								ClaimToken:  rec.ClaimToken,
								ClaimAuthor: rec.ClaimAuthor,
								ClaimedAt:   core.FormatTimestampRFC3339Millis(rec.ClaimedAtMS),
							})
						},
					},
					{
						Name:  "next",
						Usage: "Atomically claim the first ready leaf ticket",
						Flags: shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeLabel:     true,
							IncludeParent:    true,
							IncludeAncestors: true,
							IncludePriority:  true,
							IncludeCreatedBy: true,
						}),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							rec, err := svc.ClaimNext(ctx, core.ClaimNextRequest{
								Shared:       sh,
								Labels:       cmd.StringSlice("label"),
								Parent:       cmd.String("parent"),
								ParentSet:    cmd.IsSet("parent"),
								Ancestors:    shared.SingleStringFlagSlice(cmd, "ancestors"),
								Priorities:   cmd.StringSlice("priority"),
								CreatedBy:    cmd.String("created-by"),
								CreatedBySet: cmd.IsSet("created-by"),
							})
							if err != nil {
								return err
							}
							*committedTicketID = rec.TicketID
							return setJSON(claimReceiptJSON{
								TicketID:    rec.TicketID,
								ClaimToken:  rec.ClaimToken,
								ClaimAuthor: rec.ClaimAuthor,
								ClaimedAt:   core.FormatTimestampRFC3339Millis(rec.ClaimedAtMS),
							})
						},
					},
					{
						Name:      "release",
						Usage:     "Release an active local claim using its token",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "claim-token", Usage: "Secret claim token"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							tok, err := shared.OptionalClaimToken(cmd)
							if err != nil {
								return err
							}
							if _, err := svc.ClaimRelease(ctx, sh, cmd.Args().Get(0), tok); err != nil {
								return err
							}
							return setJSON(struct{}{})
						},
					},
				},
			},
			{
				Name:   "query",
				Usage:  "Filter, search, and tally workspace tickets",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:  "list",
						Usage: "List tickets matching composable AND filters",
						Flags: append(shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeState:       true,
							IncludeLabel:       true,
							IncludePriority:    true,
							IncludeParent:      true,
							IncludeAncestors:   true,
							IncludeRoot:        true,
							IncludeDescendants: true,
							IncludeClaimed:     true,
							IncludeUnclaimed:   true,
							IncludeReady:       true,
							IncludeCreatedBy:   true,
						}), &cli.StringSliceFlag{Name: "order-by", Usage: "Repeatable sort criterion"}),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							list, err := svc.QueryList(ctx, core.QueryListRequest{
								Shared:       sh,
								States:       cmd.StringSlice("state"),
								Labels:       cmd.StringSlice("label"),
								Priorities:   cmd.StringSlice("priority"),
								Parent:       cmd.String("parent"),
								ParentSet:    cmd.IsSet("parent"),
								Ancestors:    shared.SingleStringFlagSlice(cmd, "ancestors"),
								Descendants:  shared.SingleStringFlagSlice(cmd, "descendants"),
								Root:         cmd.Bool("root"),
								Claimed:      cmd.Bool("claimed"),
								Unclaimed:    cmd.Bool("unclaimed"),
								Ready:        cmd.Bool("ready"),
								NotReady:     cmd.Bool("not-ready"),
								CreatedBy:    cmd.String("created-by"),
								CreatedBySet: cmd.IsSet("created-by"),
								OrderBy:      cmd.StringSlice("order-by"),
							})
							if err != nil {
								return err
							}
							return setJSON(toTicketSummariesJSON(list))
						},
					},
					{
						Name:  "blocked",
						Usage: "List open blocked tickets with direct and inherited blockers",
						Flags: append(shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeLabel:       true,
							IncludeParent:      true,
							IncludeAncestors:   true,
							IncludeDescendants: true,
							IncludePriority:    true,
							IncludeClaimed:     true,
							IncludeUnclaimed:   true,
							IncludeCreatedBy:   true,
						}), &cli.StringSliceFlag{Name: "order-by", Usage: "Repeatable sort criterion"}),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							list, err := svc.QueryBlocked(ctx, core.QueryBlockedRequest{
								Shared:       sh,
								Labels:       cmd.StringSlice("label"),
								Parent:       cmd.String("parent"),
								ParentSet:    cmd.IsSet("parent"),
								Ancestors:    shared.SingleStringFlagSlice(cmd, "ancestors"),
								Descendants:  shared.SingleStringFlagSlice(cmd, "descendants"),
								Priorities:   cmd.StringSlice("priority"),
								Claimed:      cmd.Bool("claimed"),
								Unclaimed:    cmd.Bool("unclaimed"),
								CreatedBy:    cmd.String("created-by"),
								CreatedBySet: cmd.IsSet("created-by"),
								OrderBy:      cmd.StringSlice("order-by"),
							})
							if err != nil {
								return err
							}
							out := make([]queryBlockedJSON, len(list))
							for i, tv := range list {
								d := tv.DirectBlockerIDs
								if d == nil {
									d = []string{}
								}
								inherited := tv.InheritedBlockerIDs
								if inherited == nil {
									inherited = []string{}
								}
								out[i] = queryBlockedJSON{
									TicketID:            tv.TicketID,
									Title:               tv.Title,
									Priority:            string(tv.Priority),
									Claimed:             tv.Claimed,
									DirectBlockerIDs:    d,
									InheritedBlockerIDs: inherited,
								}
							}
							return setJSON(out)
						},
					},
					{
						Name:  "closable",
						Usage: "List open parent tickets whose descendants are all closed",
						Flags: append(shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeLabel:     true,
							IncludeParent:    true,
							IncludeAncestors: true,
							IncludePriority:  true,
							IncludeClaimed:   true,
							IncludeUnclaimed: true,
							IncludeCreatedBy: true,
						}), &cli.StringSliceFlag{Name: "order-by", Usage: "Repeatable sort criterion"}),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							list, err := svc.QueryClosable(ctx, core.QueryClosableRequest{
								Shared:       sh,
								Labels:       cmd.StringSlice("label"),
								Parent:       cmd.String("parent"),
								ParentSet:    cmd.IsSet("parent"),
								Ancestors:    shared.SingleStringFlagSlice(cmd, "ancestors"),
								Priorities:   cmd.StringSlice("priority"),
								Claimed:      cmd.Bool("claimed"),
								Unclaimed:    cmd.Bool("unclaimed"),
								CreatedBy:    cmd.String("created-by"),
								CreatedBySet: cmd.IsSet("created-by"),
								OrderBy:      cmd.StringSlice("order-by"),
							})
							if err != nil {
								return err
							}
							return setJSON(toTicketSummariesJSON(list))
						},
					},
					{
						Name:      "search",
						Usage:     "Search tickets across text fields and optionally comments",
						ArgsUsage: "<query>",
						Flags: append([]cli.Flag{
							shared.BoolWithInverse("include-comments", "Include comment bodies and authors in search", false),
						}, shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeState:       true,
							IncludeLabel:       true,
							IncludePriority:    true,
							IncludeParent:      true,
							IncludeAncestors:   true,
							IncludeDescendants: true,
							IncludeClaimed:     true,
							IncludeUnclaimed:   true,
							IncludeReady:       true,
							IncludeCreatedBy:   true,
						})...),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							hits, err := svc.QuerySearch(ctx, core.QuerySearchRequest{
								Shared:          sh,
								Query:           cmd.Args().Get(0),
								IncludeComments: cmd.Bool("include-comments"),
								States:          cmd.StringSlice("state"),
								Labels:          cmd.StringSlice("label"),
								Priorities:      cmd.StringSlice("priority"),
								Parent:          cmd.String("parent"),
								ParentSet:       cmd.IsSet("parent"),
								Ancestors:       shared.SingleStringFlagSlice(cmd, "ancestors"),
								Descendants:     shared.SingleStringFlagSlice(cmd, "descendants"),
								Claimed:         cmd.Bool("claimed"),
								Unclaimed:       cmd.Bool("unclaimed"),
								Ready:           cmd.Bool("ready"),
								NotReady:        cmd.Bool("not-ready"),
								CreatedBy:       cmd.String("created-by"),
								CreatedBySet:    cmd.IsSet("created-by"),
							})
							if err != nil {
								return err
							}
							tickets := make([]*core.TicketView, len(hits))
							for i, h := range hits {
								tickets[i] = h.Ticket
							}
							return setJSON(toTicketSummariesJSON(tickets))
						},
					},
					{
						Name:  "tally",
						Usage: "Show aggregate workspace counts",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.QueryTally(ctx, sh)
							if err != nil {
								return err
							}
							return setJSON(struct {
								Total   int `json:"total"`
								ByState struct {
									Open     int `json:"open"`
									Deferred int `json:"deferred"`
									Closed   int `json:"closed"`
								} `json:"by_state"`
								Ready    int `json:"ready"`
								Claimed  int `json:"claimed"`
								Comments struct {
									Total   int `json:"total"`
									ByState struct {
										Open     int `json:"open"`
										Deferred int `json:"deferred"`
										Closed   int `json:"closed"`
									} `json:"by_state"`
								} `json:"comments"`
								ReasonsNotReady map[string]int `json:"reasons_not_ready"`
							}{
								Total: res.Total,
								ByState: struct {
									Open     int `json:"open"`
									Deferred int `json:"deferred"`
									Closed   int `json:"closed"`
								}{Open: res.Open, Deferred: res.Deferred, Closed: res.Closed},
								Ready:   res.Ready,
								Claimed: res.Claimed,
								Comments: struct {
									Total   int `json:"total"`
									ByState struct {
										Open     int `json:"open"`
										Deferred int `json:"deferred"`
										Closed   int `json:"closed"`
									} `json:"by_state"`
								}{
									Total: res.Comments.Total,
									ByState: struct {
										Open     int `json:"open"`
										Deferred int `json:"deferred"`
										Closed   int `json:"closed"`
									}{Open: res.Comments.Open, Deferred: res.Comments.Deferred, Closed: res.Comments.Closed},
								},
								ReasonsNotReady: res.ReasonsNotReady,
							})
						},
					},
				},
			},
			{
				Name:   "rel",
				Usage:  "Manage and inspect ticket relationships",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:  "add",
						Usage: "Add a blocked_by, blocks, or related_to relationship",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "source", Required: true, Usage: "Source ticket ID"},
							&cli.StringFlag{Name: "type", Required: true, Usage: "Relationship type (blocked_by|blocks|related_to)"},
							&cli.StringFlag{Name: "target", Required: true, Usage: "Target ticket ID"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							if _, err := svc.RelAdd(ctx, core.RelMutateRequest{
								Shared: sh,
								Source: cmd.String("source"),
								Type:   core.RelType(cmd.String("type")),
								Target: cmd.String("target"),
							}); err != nil {
								return err
							}
							return setJSON(struct{}{})
						},
					},
					{
						Name:  "remove",
						Usage: "Remove a relationship",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "source", Required: true, Usage: "Source ticket ID"},
							&cli.StringFlag{Name: "type", Required: true, Usage: "Relationship type (blocked_by|blocks|related_to)"},
							&cli.StringFlag{Name: "target", Required: true, Usage: "Target ticket ID"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							if _, err := svc.RelRemove(ctx, core.RelMutateRequest{
								Shared: sh,
								Source: cmd.String("source"),
								Type:   core.RelType(cmd.String("type")),
								Target: cmd.String("target"),
							}); err != nil {
								return err
							}
							return setJSON(struct{}{})
						},
					},
					{
						Name:  "summary",
						Usage: "Show grouped hierarchies, blocking chains, and related clusters",
						Flags: []cli.Flag{
							shared.BoolWithInverse("include-closed", "Include closed tickets", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.RelSummary(ctx, sh, cmd.Bool("include-closed"))
							if err != nil {
								return err
							}
							return setJSON(toRelSummaryJSON(res))
						},
					},
					{
						Name:  "graph",
						Usage: "Show active relationship graph",
						Flags: []cli.Flag{
							shared.BoolWithInverse("include-closed", "Include closed tickets", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.RelGraph(ctx, sh, cmd.Bool("include-closed"))
							if err != nil {
								return err
							}
							edges := make([]struct {
								EdgeType string `json:"edge_type"`
								SourceID string `json:"source_id"`
								TargetID string `json:"target_id"`
								Dangling bool   `json:"dangling"`
							}, len(res.Edges))
							for i, e := range res.Edges {
								edges[i] = struct {
									EdgeType string `json:"edge_type"`
									SourceID string `json:"source_id"`
									TargetID string `json:"target_id"`
									Dangling bool   `json:"dangling"`
								}{EdgeType: e.EdgeType, SourceID: e.SourceID, TargetID: e.TargetID, Dangling: e.Dangling}
							}
							return setJSON(struct {
								Nodes []ticketSummaryJSON `json:"nodes"`
								Edges any                 `json:"edges"`
							}{
								Nodes: toTicketSummariesJSON(res.Nodes),
								Edges: edges,
							})
						},
					},
					{
						Name:      "tree",
						Usage:     "Show cycle-safe focused hierarchy tree",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "ticket", Hidden: true, Usage: "Deprecated alias for positional <ticket_id>"},
							&cli.StringFlag{Name: "expand", Value: "target", Usage: "Sibling expansion mode (target|siblings|all)"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							tid, _, err := shared.ResolvePositionalOrDeprecatedTicketID(cmd)
							if err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.RelTree(ctx, sh, tid, core.ExpandMode(cmd.String("expand")))
							if err != nil {
								return err
							}
							return setJSON(struct {
								Root             *treeNodeJSON `json:"root"`
								FocusedID        string        `json:"focused_id"`
								DanglingParentID *string       `json:"dangling_parent_id"`
								CycleDetected    bool          `json:"cycle_detected"`
								Expand           string        `json:"expand"`
							}{
								Root:             toTreeNodeJSON(res.Root),
								FocusedID:        res.FocusedID,
								DanglingParentID: res.DanglingParentID,
								CycleDetected:    res.CycleDetected,
								Expand:           string(res.Expand),
							})
						},
					},
				},
			},
			{
				Name:   "label",
				Usage:  "Set, remove, propagate, and list labels",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:      "set",
						Usage:     "Attach or replace a key:value label",
						ArgsUsage: "<label>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "ticket", Required: true, Usage: "Target ticket ID"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							if _, _, _, err := svc.LabelSet(ctx, sh, cmd.Args().Get(0), cmd.String("ticket")); err != nil {
								return err
							}
							return setJSON(struct{}{})
						},
					},
					{
						Name:      "remove",
						Usage:     "Remove a label key",
						ArgsUsage: "<key>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "ticket", Required: true, Usage: "Target ticket ID"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							if _, _, err := svc.LabelRemove(ctx, sh, cmd.Args().Get(0), cmd.String("ticket")); err != nil {
								return err
							}
							return setJSON(struct{}{})
						},
					},
					{
						Name:      "propagate",
						Usage:     "Propagate a ticket's label to its descendants",
						ArgsUsage: "<key>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "ticket", Required: true, Usage: "Source ticket ID"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.LabelPropagate(ctx, sh, cmd.Args().Get(0), cmd.String("ticket"))
							if err != nil {
								return err
							}
							return setJSON(struct {
								UpdatedIDs []string `json:"updated_ids"`
								SkippedIDs []string `json:"skipped_ids"`
							}{
								UpdatedIDs: res.UpdatedIDs,
								SkippedIDs: res.SkippedIDs,
							})
						},
					},
					{
						Name:  "list",
						Usage: "List all in-use label keys and value counts",
						Flags: shared.HierarchyPresenceFlags(),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							groups, err := svc.LabelList(ctx, core.LabelListRequest{
								Shared:      sh,
								Ancestors:   shared.SingleStringFlagSlice(cmd, "ancestors"),
								Descendants: shared.SingleStringFlagSlice(cmd, "descendants"),
							})
							if err != nil {
								return err
							}
							return setJSON(toLabelListJSON(groups))
						},
					},
				},
			},
			{
				Name:   "comment",
				Usage:  "Add, inspect, and search comments",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:      "add",
						Usage:     "Append an immutable comment from stdin JSON",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "ticket", Hidden: true, Usage: "Deprecated alias for positional <ticket_id>"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							tid, _, err := shared.ResolvePositionalOrDeprecatedTicketID(cmd)
							if err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							body, err := parseCommentAddStdin(streams)
							if err != nil {
								return err
							}
							res, err := svc.CommentAdd(ctx, sh, tid, body)
							if err != nil {
								return err
							}
							return setJSON(struct {
								CommentID string `json:"comment_id"`
								CreatedAt string `json:"created_at"`
							}{
								CommentID: res.CommentID,
								CreatedAt: core.FormatTimestampRFC3339Millis(res.CreatedAtMS),
							})
						},
					},
					{
						Name:      "show",
						Usage:     "Show a single comment by ID",
						ArgsUsage: "<comment_id>",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							m, err := svc.CommentShow(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							return setJSON(toCommentMatchJSON(m))
						},
					},
					{
						Name:      "search",
						Usage:     "Search comment bodies and authors",
						ArgsUsage: "<query>",
						Flags: append(append([]cli.Flag{
							&cli.StringFlag{Name: "ticket", Usage: "Restrict to ticket ID"},
							&cli.StringFlag{Name: "comment-author", Usage: "Filter by comment author"},
						}, shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeState:       true,
							IncludeLabel:       true,
							IncludePriority:    true,
							IncludeParent:      true,
							IncludeAncestors:   true,
							IncludeDescendants: true,
							IncludeClaimed:     true,
							IncludeUnclaimed:   true,
							IncludeReady:       true,
							IncludeCreatedBy:   true,
						})...),
							&cli.StringFlag{Name: "tree", Usage: "Ticket and its descendants"},
							&cli.StringFlag{Name: "related-to", Usage: "1-hop related_to neighbors"},
						),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							matches, err := svc.CommentSearch(ctx, core.CommentSearchRequest{
								Shared:           sh,
								Query:            cmd.Args().Get(0),
								TicketID:         cmd.String("ticket"),
								TicketIDSet:      cmd.IsSet("ticket"),
								CommentAuthor:    cmd.String("comment-author"),
								CommentAuthorSet: cmd.IsSet("comment-author"),
								Labels:           cmd.StringSlice("label"),
								Parent:           cmd.String("parent"),
								ParentSet:        cmd.IsSet("parent"),
								Ancestors:        shared.SingleStringFlagSlice(cmd, "ancestors"),
								Descendants:      shared.SingleStringFlagSlice(cmd, "descendants"),
								States:           cmd.StringSlice("state"),
								Priorities:       cmd.StringSlice("priority"),
								Claimed:          cmd.Bool("claimed"),
								Unclaimed:        cmd.Bool("unclaimed"),
								Ready:            cmd.Bool("ready"),
								NotReady:         cmd.Bool("not-ready"),
								CreatedBy:        cmd.String("created-by"),
								CreatedBySet:     cmd.IsSet("created-by"),
								Tree:             cmd.String("tree"),
								TreeSet:          cmd.IsSet("tree"),
								RelatedTo:        cmd.String("related-to"),
								RelatedToSet:     cmd.IsSet("related-to"),
							})
							if err != nil {
								return err
							}
							out := make([]commentMatchJSON, len(matches))
							for i, m := range matches {
								out[i] = toCommentMatchJSON(m)
							}
							return setJSON(out)
						},
					},
				},
			},
			{
				Name:   "workspace",
				Usage:  "Inspect workspace info, run diagnostics, and apply allowlisted fixes",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:  "info",
						Usage: "Show resolved workspace path, prefix, and replica ID",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							info, err := svc.WorkspaceInfo(ctx, sh)
							if err != nil {
								return err
							}
							return setJSON(struct {
								WorkspacePath string `json:"workspace_path"`
								Prefix        string `json:"prefix"`
								ReplicaID     string `json:"replica_id"`
							}{
								WorkspacePath: info.Path,
								Prefix:        info.Prefix,
								ReplicaID:     info.ReplicaID,
							})
						},
					},
					{
						Name:  "doctor",
						Usage: "Run read-only workspace health diagnostics",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							rep, err := svc.WorkspaceDoctor(ctx, sh)
							if err != nil {
								return err
							}
							return setJSON(toDoctorJSON(rep))
						},
					},
					{
						Name:      "fix",
						Usage:     "Preview or apply one allowlisted structural fix",
						ArgsUsage: "<check_id>",
						Flags: []cli.Flag{
							shared.BoolWithInverse("dry-run", "Preview planned repairs without modifying state", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNit, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.WorkspaceFix(ctx, sh, cmd.Args().Get(0), cmd.Bool("dry-run"))
							if err != nil {
								return err
							}
							mods := make([]struct {
								TicketID        string `json:"ticket_id"`
								ClearedParentID string `json:"cleared_parent_id"`
							}, len(res.ModifiedTickets))
							for i, m := range res.ModifiedTickets {
								mods[i] = struct {
									TicketID        string `json:"ticket_id"`
									ClearedParentID string `json:"cleared_parent_id"`
								}{TicketID: m.TicketID, ClearedParentID: m.ClearedParentID}
							}
							return setJSON(struct {
								DryRun          bool `json:"dry_run"`
								AppliedCount    int  `json:"applied_count"`
								ModifiedTickets any  `json:"modified_tickets"`
							}{
								DryRun:          res.DryRun,
								AppliedCount:    res.AppliedCount,
								ModifiedTickets: mods,
							})
						},
					},
				},
			},
			{
				Name:  "author",
				Usage: "Generate a valid session author name",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "seed", Usage: "Deterministic seed string"},
				},
				Action: func(_ context.Context, cmd *cli.Command) error {
					if err := shared.CheckExactArgs(cmd, 0); err != nil {
						return err
					}
					var seedPtr *string
					if cmd.IsSet("seed") {
						seedPtr = new(cmd.String("seed"))
					}
					author, err := core.GenerateAuthor(seedPtr, rng)
					if err != nil {
						return err
					}
					return setJSON(struct {
						Author string `json:"author"`
					}{Author: author})
				},
			},
			{
				Name:  "version",
				Usage: "Show CLI, spec, and bundle version metadata",
				Action: func(_ context.Context, cmd *cli.Command) error {
					if err := shared.CheckExactArgs(cmd, 0); err != nil {
						return err
					}
					v := core.GetVersionInfo()
					return setJSON(struct {
						Version        string `json:"version"`
						SpecVersion    string `json:"spec_version"`
						BundleVersions []int  `json:"bundle_versions"`
						OS             string `json:"os"`
						Arch           string `json:"arch"`
						Commit         string `json:"commit,omitempty"`
						Dirty          *bool  `json:"dirty,omitempty"`
					}{
						Version:        v.Version,
						SpecVersion:    v.SpecVersion,
						BundleVersions: v.BundleVersions,
						OS:             v.OS,
						Arch:           v.Arch,
						Commit:         v.Commit,
						Dirty:          v.Dirty,
					})
				},
			},
		},
	}
	return root
}

func toRelSummaryJSON(res core.RelSummaryResult) any {
	type hEdge struct {
		ChildID  string `json:"child_id"`
		ParentID string `json:"parent_id"`
		Dangling bool   `json:"dangling"`
	}
	type hComp struct {
		RootIDs           []string `json:"root_ids"`
		MemberIDs         []string `json:"member_ids"`
		Edges             []hEdge  `json:"edges"`
		HasCycle          bool     `json:"has_cycle"`
		HasDanglingParent bool     `json:"has_dangling_parent"`
	}
	type bEdge struct {
		BlockedID string `json:"blocked_id"`
		BlockerID string `json:"blocker_id"`
	}
	type bComp struct {
		MemberIDs    []string `json:"member_ids"`
		Edges        []bEdge  `json:"edges"`
		BlockerCycle bool     `json:"blocker_cycle"`
	}
	type rComp struct {
		MemberIDs []string `json:"member_ids"`
	}

	hiers := make([]hComp, len(res.Hierarchies))
	for i, h := range res.Hierarchies {
		edges := make([]hEdge, len(h.Edges))
		for j, e := range h.Edges {
			edges[j] = hEdge{ChildID: e.ChildID, ParentID: e.ParentID, Dangling: e.Dangling}
		}
		hiers[i] = hComp{
			RootIDs:           h.RootIDs,
			MemberIDs:         h.MemberIDs,
			Edges:             edges,
			HasCycle:          h.HasCycle,
			HasDanglingParent: h.HasDanglingParent,
		}
	}
	bChains := make([]bComp, len(res.BlockingChains))
	for i, b := range res.BlockingChains {
		edges := make([]bEdge, len(b.Edges))
		for j, e := range b.Edges {
			edges[j] = bEdge{BlockedID: e.BlockedID, BlockerID: e.BlockerID}
		}
		bChains[i] = bComp{
			MemberIDs:    b.MemberIDs,
			Edges:        edges,
			BlockerCycle: b.BlockerCycle,
		}
	}
	rClusters := make([]rComp, len(res.RelatedClusters))
	for i, r := range res.RelatedClusters {
		rClusters[i] = rComp{MemberIDs: r.MemberIDs}
	}
	return struct {
		Hierarchies     []hComp `json:"hierarchies"`
		BlockingChains  []bComp `json:"blocking_chains"`
		RelatedClusters []rComp `json:"related_clusters"`
	}{
		Hierarchies:     hiers,
		BlockingChains:  bChains,
		RelatedClusters: rClusters,
	}
}

func toLabelListJSON(groups []core.LabelListGroup) any {
	type valStat struct {
		Value    string `json:"value"`
		Total    int    `json:"total"`
		Open     int    `json:"open"`
		Deferred int    `json:"deferred"`
		Closed   int    `json:"closed"`
	}
	type grp struct {
		Key    string    `json:"key"`
		Values []valStat `json:"values"`
	}
	out := make([]grp, len(groups))
	for i, g := range groups {
		vals := make([]valStat, len(g.Values))
		for j, v := range g.Values {
			vals[j] = valStat{
				Value:    v.Value,
				Total:    v.Total,
				Open:     v.Open,
				Deferred: v.Deferred,
				Closed:   v.Closed,
			}
		}
		out[i] = grp{Key: g.Key, Values: vals}
	}
	return out
}

func toDoctorJSON(rep core.DoctorReport) any {
	type findingJSON struct {
		CheckID      string   `json:"check_id"`
		Category     string   `json:"category"`
		Severity     string   `json:"severity"`
		TicketIDs    []string `json:"ticket_ids"`
		Message      string   `json:"message"`
		WhyItMatters string   `json:"why_it_matters"`
		Remediation  string   `json:"remediation"`
		Fixable      bool     `json:"fixable"`
	}
	fs := make([]findingJSON, len(rep.Findings))
	for i, f := range rep.Findings {
		tids := f.TicketIDs
		if tids == nil {
			tids = []string{}
		}
		fs[i] = findingJSON{
			CheckID:      f.CheckID,
			Category:     f.Category,
			Severity:     f.Severity,
			TicketIDs:    tids,
			Message:      f.Message,
			WhyItMatters: f.WhyItMatters,
			Remediation:  f.Remediation,
			Fixable:      f.Fixable,
		}
	}
	return struct {
		WorkspacePath string        `json:"workspace_path"`
		Healthy       bool          `json:"healthy"`
		Findings      []findingJSON `json:"findings"`
	}{
		WorkspacePath: rep.WorkspacePath,
		Healthy:       rep.Healthy,
		Findings:      fs,
	}
}
