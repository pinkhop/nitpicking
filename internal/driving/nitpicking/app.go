package nitpicking

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

// Run executes the nitpicking CLI with args and returns the process exit code (0..7).
func Run(
	ctx context.Context,
	svc Service,
	clock core.ForTellingTime,
	rng core.ForGeneratingRandomness,
	streams shared.IOStreams,
	env shared.EnvLookup,
	cwd string,
	args []string,
) int {
	return RunWithTerminalOpener(ctx, svc, clock, rng, streams, env, cwd, args, openControllingTerminal)
}

// RunWithTerminalOpener executes the nitpicking CLI using opener to acquire
// the controlling terminal for challenge confirmation on privileged mutating
// commands.
func RunWithTerminalOpener(
	ctx context.Context,
	svc Service,
	clock core.ForTellingTime,
	rng core.ForGeneratingRandomness,
	streams shared.IOStreams,
	env shared.EnvLookup,
	cwd string,
	args []string,
	opener TerminalOpener,
) int {
	cfg := ui.ResolveDisplayConfig(streams, env)
	theme := ui.NewThemeForConfig(cfg)
	formatErr := func(ce *core.Error) []byte {
		return []byte(ui.RenderError(ce, cfg))
	}

	if len(args) <= 1 {
		return shared.WriteStdoutOrReport(streams.Stdout, streams.Stderr, []byte(ui.BareOrientation(theme)), "", formatErr)
	}

	var outText string
	var committedTicketID string

	root := buildRootCommand(svc, clock, rng, streams, env, cwd, cfg, theme, opener, &outText, &committedTicketID)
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
			// Best-effort write of human error block before exiting with non-zero code.
			_, _ = streams.Stderr.Write(formatErr(ce))
		}
		return ce.Category.ExitCode()
	}

	if outText != "" {
		return shared.WriteStdoutOrReport(streams.Stdout, streams.Stderr, []byte(outText), committedTicketID, formatErr)
	}
	return 0
}

func buildRootCommand(
	svc Service,
	clock core.ForTellingTime,
	rng core.ForGeneratingRandomness,
	streams shared.IOStreams,
	env shared.EnvLookup,
	cwd string,
	cfg ui.DisplayConfig,
	theme ui.Theme,
	opener TerminalOpener,
	outText *string,
	committedTicketID *string,
) *cli.Command {
	sharedFlags := shared.SharedFlags()
	truncDefault := cfg.IsTTY
	ttyTheme := ui.NewTheme(cfg.TTYColor)
	now := clock.NowUTC()

	return &cli.Command{
		Name:  "nitpicking",
		Usage: "Local-first, daemon-free issue tracker for developers and coding agents",
		Description: "COMMON COMMANDS:\n" +
			"  workspace init <your-project-prefix>, query list, ready, ticket show,\n" +
			"  ticket create, comment add, state close, state defer, state undefer",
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
				}),
					shared.OrderByFlag(),
					shared.BoolWithInverse("trunc", "Truncate long titles to terminal width", truncDefault),
				),
				Action: func(ctx context.Context, cmd *cli.Command) error {
					if err := shared.CheckExactArgs(cmd, 0); err != nil {
						return err
					}
					sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
					if err != nil {
						return err
					}
					orderBy := cmd.StringSlice("order-by")
					list, err := svc.Ready(ctx, core.ReadyRequest{
						Shared:       sh,
						Labels:       cmd.StringSlice("label"),
						Parent:       cmd.String("parent"),
						ParentSet:    cmd.IsSet("parent"),
						Ancestors:    shared.SingleStringFlagSlice(cmd, "ancestors"),
						Priorities:   cmd.StringSlice("priority"),
						CreatedBy:    cmd.String("created-by"),
						CreatedBySet: cmd.IsSet("created-by"),
						OrderBy:      orderBy,
					})
					if err != nil {
						return err
					}
					*outText = ui.RenderReady(list, orderBy, cmd.Bool("trunc"), cfg, theme)
					return nil
				},
			},
			{
				Name:   "ticket",
				Usage:  "Create, show, update, delete, and inspect tickets",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:  "create",
						Usage: "Create an open or deferred ticket",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "title", Usage: "Ticket title"},
							&cli.StringFlag{Name: "description", Usage: "Ticket description (GFM Markdown)"},
							&cli.StringFlag{Name: "acceptance-criteria", Usage: "Acceptance criteria (GFM Markdown)"},
							&cli.StringFlag{Name: "priority", Usage: "Priority (P0..P4, default P2)"},
							&cli.StringFlag{Name: "state", Usage: "Initial state (open|deferred, default open)"},
							&cli.StringFlag{Name: "parent", Usage: "Parent ticket ID"},
							&cli.StringSliceFlag{Name: "label", Usage: "Repeatable label (key:value)"},
							shared.BoolWithInverse("claim", "Atomically claim the created ticket", false),
							&cli.BoolFlag{Name: "interactive", Usage: "Open inline interactive authoring form on stderr"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							req := core.TicketCreateRequest{
								Shared:             sh,
								Title:              cmd.String("title"),
								Description:        cmd.String("description"),
								AcceptanceCriteria: cmd.String("acceptance-criteria"),
								Claim:              cmd.Bool("claim"),
							}
							if cmd.IsSet("priority") {
								pri, err := core.ParsePriority(cmd.String("priority"))
								if err != nil {
									return err
								}
								req.Priority = pri
							}
							if cmd.IsSet("state") {
								req.State = crdt.State(cmd.String("state"))
							}
							if cmd.IsSet("parent") {
								p := cmd.String("parent")
								if p == "" {
									return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid --parent", "--parent cannot be empty")
								}
								req.Parent = &p
							}
							for _, rawL := range cmd.StringSlice("label") {
								k, v, err := core.ParseLabelAssignment(rawL)
								if err != nil {
									return err
								}
								req.Labels = append(req.Labels, core.LabelPair{Key: k, Value: v})
							}
							if cmd.Bool("interactive") {
								var wsLabels []string
								if groups, lErr := svc.LabelList(ctx, core.LabelListRequest{Shared: sh}); lErr == nil {
									for _, g := range groups {
										for _, v := range g.Values {
											if !core.IsReservedLabelKey(g.Key) {
												wsLabels = append(wsLabels, g.Key+":"+v.Value)
											}
										}
									}
								}
								if err := ui.RunTicketCreateForm(ctx, streams, cfg, &req, wsLabels); err != nil {
									return err
								}
							}
							res, err := svc.TicketCreate(ctx, req)
							if err != nil {
								return err
							}
							*committedTicketID = res.TicketID
							*outText = ui.RenderTicketCreate(res, cfg, theme)
							return nil
						},
					},
					{
						Name:      "show",
						Usage:     "Show full ticket details",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							shared.BoolWithInverse("include-comments", "Display full comment bodies", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							tv, err := svc.TicketShow(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							*outText = ui.RenderTicketShow(tv, cmd.Bool("include-comments"), now, cfg, theme)
							return nil
						},
					},
					{
						Name:      "update",
						Usage:     "Partially update ticket fields or parent",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "title", Usage: "New title"},
							&cli.StringFlag{Name: "description", Usage: "New description"},
							&cli.BoolFlag{Name: "clear-description", Usage: "Clear description"},
							&cli.StringFlag{Name: "acceptance-criteria", Usage: "New acceptance criteria"},
							&cli.BoolFlag{Name: "clear-acceptance-criteria", Usage: "Clear acceptance criteria"},
							&cli.StringFlag{Name: "priority", Usage: "New priority (P0..P4)"},
							&cli.StringFlag{Name: "parent", Usage: "New parent ticket ID"},
							&cli.BoolFlag{Name: "clear-parent", Usage: "Clear parent link"},
							&cli.BoolFlag{Name: "interactive", Usage: "Open inline interactive form on stderr"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							if cmd.IsSet("description") && cmd.Bool("clear-description") {
								return core.NewError(core.CategoryValidationError, "invalid_flag_combination", "Conflicting flags",
									"--description and --clear-description cannot be used together")
							}
							if cmd.IsSet("acceptance-criteria") && cmd.Bool("clear-acceptance-criteria") {
								return core.NewError(core.CategoryValidationError, "invalid_flag_combination", "Conflicting flags",
									"--acceptance-criteria and --clear-acceptance-criteria cannot be used together")
							}
							if cmd.IsSet("parent") && cmd.Bool("clear-parent") {
								return core.NewError(core.CategoryValidationError, "invalid_flag_combination", "Conflicting flags",
									"--parent and --clear-parent cannot be used together")
							}

							tidArg := cmd.Args().Get(0)
							req := core.TicketUpdateRequest{Shared: sh, TicketID: tidArg}
							if cmd.IsSet("title") {
								req.Title = new(cmd.String("title"))
							}
							if cmd.Bool("clear-description") {
								req.Description = new("")
							} else if cmd.IsSet("description") {
								req.Description = new(cmd.String("description"))
							}
							if cmd.Bool("clear-acceptance-criteria") {
								req.AcceptanceCriteria = new("")
							} else if cmd.IsSet("acceptance-criteria") {
								req.AcceptanceCriteria = new(cmd.String("acceptance-criteria"))
							}
							if cmd.IsSet("priority") {
								pri, err := core.ParsePriority(cmd.String("priority"))
								if err != nil {
									return err
								}
								req.Priority = &pri
							}
							if cmd.Bool("clear-parent") {
								req.ParentSet = true
								req.Parent = nil
							} else if cmd.IsSet("parent") {
								req.ParentSet = true
								req.Parent = new(cmd.String("parent"))
							}

							if cmd.Bool("interactive") {
								cur, err := svc.TicketShow(ctx, sh, tidArg)
								if err != nil {
									return err
								}
								if err := ui.RunTicketUpdateForm(ctx, streams, cfg, cur, &req); err != nil {
									return err
								}
							}

							res, err := svc.TicketUpdate(ctx, req)
							if err != nil {
								return err
							}
							*outText = ui.RenderTicketUpdate(res, cfg, theme)
							return nil
						},
					},
					{
						Name:      "delete",
						Usage:     "Permanently delete a ticket",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "children", Usage: "Child handling when deleting a parent (delete|detach)"},
							&cli.StringFlag{Name: "claim-token", Usage: "Claim token authorizing deletion"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							tok, err := shared.OptionalClaimToken(cmd)
							if err != nil {
								return err
							}
							if err := validateAuthorPresent(sh); err != nil {
								return err
							}
							if err := validateWorkspacePathAndPrefix(sh); err != nil {
								return err
							}
							_, canonicalID, err := core.ParseTicketID(cmd.Args().Get(0))
							if err != nil {
								return err
							}
							childrenMode := core.ChildrenDeleteMode(cmd.String("children"))
							switch childrenMode {
							case core.ChildrenUnset, core.ChildrenDelete, core.ChildrenDetach:
							default:
								return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid --children mode",
									"--children must be delete or detach")
							}
							if err := confirmAction(ctx, rng, opener, ttyTheme, "ticket delete "+canonicalID); err != nil {
								return err
							}
							res, err := svc.TicketDelete(ctx, core.TicketDeleteRequest{
								Shared:   sh,
								TicketID: cmd.Args().Get(0),
								Children: childrenMode,
								Token:    tok,
							})
							if err != nil {
								return err
							}
							*outText = ui.RenderTicketDelete(res, cfg, theme)
							return nil
						},
					},
					{
						Name:      "history",
						Usage:     "Show immutable CRDT audit history for a ticket",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.BoolFlag{Name: "oneline", Usage: "Render one compact line per event"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							entries, err := svc.TicketHistory(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							*outText = ui.RenderTicketHistory(entries, cmd.Bool("oneline"), cfg, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.TicketProgress(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							*outText = ui.RenderTicketProgress(res, theme)
							return nil
						},
					},
				},
			},
			{
				Name:   "state",
				Usage:  "Close, close-completed, defer, and undefer tickets",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:      "close",
						Usage:     "Close an open or deferred ticket",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "reason", Usage: "Closing reason"},
							&cli.StringFlag{Name: "claim-token", Usage: "Claim token authorizing close"},
							shared.BoolWithInverse("retain-claim", "Keep active claim after closing", false),
							shared.BoolWithInverse("cascade", "Close all non-closed descendants", false),
							&cli.BoolFlag{Name: "interactive", Usage: "Open inline interactive closing reason form on stderr"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							tok, err := shared.OptionalClaimToken(cmd)
							if err != nil {
								return err
							}
							reason := cmd.String("reason")
							tid := cmd.Args().Get(0)
							if cmd.Bool("interactive") {
								_, canonicalID, err := core.ParseTicketID(tid)
								if err != nil {
									return err
								}
								if err := ui.RunStateCloseForm(ctx, streams, cfg, canonicalID, &reason); err != nil {
									return err
								}
							}
							res, err := svc.StateClose(ctx, core.StateCloseRequest{
								Shared:        sh,
								TicketID:      tid,
								ClosingReason: reason,
								Token:         tok,
								RetainClaim:   cmd.Bool("retain-claim"),
								Cascade:       cmd.Bool("cascade"),
							})
							if err != nil {
								return err
							}
							*outText = ui.RenderStateTransition(res, crdt.StateClosed, cmd.Bool("cascade"), cfg, theme)
							return nil
						},
					},
					{
						Name:  "close-completed",
						Usage: "Batch-close open parent tickets whose descendants are all closed",
						Flags: append(
							append(
								[]cli.Flag{
									&cli.StringFlag{Name: "reason", Usage: "Closing reason (defaults to \"Closed because all descendant tickets are closed.\")"},
								},
								shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
									IncludeLabel:     true,
									IncludeParent:    true,
									IncludeAncestors: true,
									IncludePriority:  true,
									IncludeUnclaimed: true,
									IncludeCreatedBy: true,
								})...,
							),
							&cli.StringFlag{Name: "on-claimed", Value: "fail", Usage: "Handling for claimed candidates (fail|skip)"},
							shared.BoolWithInverse("dry-run", "Preview candidates without modifying state", false),
						),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							dryRun := cmd.Bool("dry-run")
							labels := cmd.StringSlice("label")
							parent := cmd.String("parent")
							parentSet := cmd.IsSet("parent")
							ancestors := shared.SingleStringFlagSlice(cmd, "ancestors")
							priorities := cmd.StringSlice("priority")
							unclaimed := cmd.Bool("unclaimed")
							createdBy := cmd.String("created-by")
							createdBySet := cmd.IsSet("created-by")
							onClaimed := core.OnClaimedMode(cmd.String("on-claimed"))
							reasonSet := cmd.IsSet("reason")
							reason := cmd.String("reason")
							if !dryRun {
								if err := validateAuthorPresent(sh); err != nil {
									return err
								}
								if err := validateWorkspacePathAndPrefix(sh); err != nil {
									return err
								}
								if reasonSet {
									if err := crdt.ValidateCommentBody(reason); err != nil {
										return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid closing reason", err.Error())
									}
								}
								if _, err := core.CompileTicketFilter(core.TicketFilter{
									Labels:       labels,
									Parent:       parent,
									ParentSet:    parentSet,
									Ancestors:    ancestors,
									Priorities:   priorities,
									Unclaimed:    unclaimed,
									CreatedBy:    createdBy,
									CreatedBySet: createdBySet,
								}); err != nil {
									return err
								}
								if onClaimed == "" {
									onClaimed = core.OnClaimedFail
								}
								if onClaimed != core.OnClaimedFail && onClaimed != core.OnClaimedSkip {
									return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid --on-claimed",
										"--on-claimed must be fail or skip")
								}
								if err := confirmAction(ctx, rng, opener, ttyTheme, "state close-completed"); err != nil {
									return err
								}
							}
							res, err := svc.StateCloseCompleted(ctx, core.StateCloseCompletedRequest{
								Shared:           sh,
								ClosingReason:    reason,
								ClosingReasonSet: reasonSet,
								Labels:           labels,
								Parent:           parent,
								ParentSet:        parentSet,
								Ancestors:        ancestors,
								Priorities:       priorities,
								Unclaimed:        unclaimed,
								CreatedBy:        createdBy,
								CreatedBySet:     createdBySet,
								OnClaimed:        onClaimed,
								DryRun:           dryRun,
							})
							if err != nil {
								return err
							}
							*outText = ui.RenderStateCloseCompleted(res, cfg, theme)
							return nil
						},
					},
					{
						Name:      "defer",
						Usage:     "Transition an open ticket to deferred",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "claim-token", Usage: "Claim token authorizing defer"},
							shared.BoolWithInverse("retain-claim", "Keep active claim after deferring", false),
							shared.BoolWithInverse("cascade", "Defer open descendants", false),
							&cli.StringFlag{Name: "on-claimed", Value: "fail", Usage: "Handling for claimed descendants (fail|skip)"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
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
							*outText = ui.RenderStateTransition(res, crdt.StateDeferred, cmd.Bool("cascade"), cfg, theme)
							return nil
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
							&cli.StringFlag{Name: "claim-token", Usage: "Claim token authorizing single-ticket undefer"},
							shared.BoolWithInverse("retain-claim", "Keep active claim after undeferring", false),
							shared.BoolWithInverse("cascade", "Undefer deferred descendants", false),
							&cli.StringFlag{Name: "on-claimed", Value: "fail", Usage: "Handling for claimed targets (fail|skip)"},
						),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckMaxArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							tok, err := shared.OptionalClaimToken(cmd)
							if err != nil {
								return err
							}
							req := core.StateUndeferRequest{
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
							}
							res, err := svc.StateUndefer(ctx, req)
							if err != nil {
								return err
							}
							*outText = ui.RenderStateTransition(res, crdt.StateOpen, cmd.Bool("cascade") || req.HasBatchFilter(), cfg, theme)
							return nil
						},
					},
				},
			},
			{
				Name:   "claim",
				Usage:  "Manage local claims",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:  "list",
						Usage: "List active local claims",
						Flags: append(shared.TicketFilterFlags(shared.TicketFilterFlagOptions{
							IncludeState:       true,
							IncludeLabel:       true,
							IncludePriority:    true,
							IncludeParent:      true,
							IncludeAncestors:   true,
							IncludeDescendants: true,
							IncludeReady:       true,
							IncludeCreatedBy:   true,
						}), shared.OrderByFlag()),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							orderBy := cmd.StringSlice("order-by")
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
								OrderBy:      orderBy,
							})
							if err != nil {
								return err
							}
							*outText = ui.RenderClaimList(list, orderBy, now, cfg, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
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
							*outText = ui.RenderClaimReceipt(rec, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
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
							*outText = ui.RenderClaimReceipt(rec, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							tok, err := shared.OptionalClaimToken(cmd)
							if err != nil {
								return err
							}
							tid, err := svc.ClaimRelease(ctx, sh, cmd.Args().Get(0), tok)
							if err != nil {
								return err
							}
							*outText = ui.RenderClaimRelease(tid, theme)
							return nil
						},
					},
					{
						Name:      "break",
						Usage:     "Force-release a stuck local claim without its token",
						ArgsUsage: "<ticket_id>",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							if err := validateWorkspacePathAndPrefix(sh); err != nil {
								return err
							}
							_, canonicalID, err := core.ParseTicketID(cmd.Args().Get(0))
							if err != nil {
								return err
							}
							if err := confirmAction(ctx, rng, opener, ttyTheme, "claim break "+canonicalID); err != nil {
								return err
							}
							res, err := svc.ClaimBreak(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							*outText = ui.RenderClaimBreak(res, cfg, theme)
							return nil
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
						}),
							shared.OrderByFlag(),
							shared.BoolWithInverse("trunc", "Truncate long titles to terminal width", truncDefault),
						),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							orderBy := cmd.StringSlice("order-by")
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
								OrderBy:      orderBy,
							})
							if err != nil {
								return err
							}
							if cmd.Bool("root") && streams.Stderr != nil {
								// Best-effort deprecation warning on stderr while keeping stdout clean (NP-NITPICKING-005).
								_, _ = fmt.Fprintln(streams.Stderr, "Warning: --root is deprecated; use --ancestors=none instead.")
							}
							*outText = ui.RenderQueryList(list, orderBy, cmd.Bool("trunc"), "No tickets matched.", cfg, theme)
							return nil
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
						}),
							shared.OrderByFlag(),
							shared.BoolWithInverse("trunc", "Truncate long titles to terminal width", truncDefault),
						),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							orderBy := cmd.StringSlice("order-by")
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
								OrderBy:      orderBy,
							})
							if err != nil {
								return err
							}
							*outText = ui.RenderQueryBlocked(list, orderBy, cmd.Bool("trunc"), cfg, theme)
							return nil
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
						}),
							shared.OrderByFlag(),
							shared.BoolWithInverse("trunc", "Truncate long titles to terminal width", truncDefault),
						),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							orderBy := cmd.StringSlice("order-by")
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
								OrderBy:      orderBy,
							})
							if err != nil {
								return err
							}
							*outText = ui.RenderQueryList(list, orderBy, cmd.Bool("trunc"), "No closable tickets matched.", cfg, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							q := cmd.Args().Get(0)
							inc := cmd.Bool("include-comments")
							hits, err := svc.QuerySearch(ctx, core.QuerySearchRequest{
								Shared:          sh,
								Query:           q,
								IncludeComments: inc,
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
							*outText = ui.RenderQuerySearch(hits, q, inc, cfg, theme)
							return nil
						},
					},
					{
						Name:  "tally",
						Usage: "Show aggregate workspace counts",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.QueryTally(ctx, sh)
							if err != nil {
								return err
							}
							*outText = ui.RenderQueryTally(res, cfg, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.RelAdd(ctx, core.RelMutateRequest{
								Shared: sh,
								Source: cmd.String("source"),
								Type:   core.RelType(cmd.String("type")),
								Target: cmd.String("target"),
							})
							if err != nil {
								return err
							}
							*outText = ui.RenderRelMutate("Added", res, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.RelRemove(ctx, core.RelMutateRequest{
								Shared: sh,
								Source: cmd.String("source"),
								Type:   core.RelType(cmd.String("type")),
								Target: cmd.String("target"),
							})
							if err != nil {
								return err
							}
							*outText = ui.RenderRelMutate("Removed", res, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.RelSummary(ctx, sh, cmd.Bool("include-closed"))
							if err != nil {
								return err
							}
							*outText = ui.RenderRelSummary(res, cfg, theme)
							return nil
						},
					},
					{
						Name:  "graph",
						Usage: "Show active relationship graph",
						Flags: []cli.Flag{
							shared.BoolWithInverse("include-closed", "Include closed tickets", false),
							shared.BoolWithInverse("trunc", "Truncate long titles to terminal width", truncDefault),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.RelGraph(ctx, sh, cmd.Bool("include-closed"))
							if err != nil {
								return err
							}
							*outText = ui.RenderRelGraph(res, cmd.Bool("trunc"), cfg, theme)
							return nil
						},
					},
					{
						Name:      "tree",
						Usage:     "Show cycle-safe focused hierarchy tree",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "ticket", Hidden: true, Usage: "Deprecated alias for positional <ticket_id>"},
							&cli.StringFlag{Name: "expand", Value: "target", Usage: "Sibling expansion mode (target|siblings|all)"},
							shared.BoolWithInverse("trunc", "Truncate long titles to terminal width", truncDefault),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							tid, usedDeprecatedTicket, err := shared.ResolvePositionalOrDeprecatedTicketID(cmd)
							if err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.RelTree(ctx, sh, tid, core.ExpandMode(cmd.String("expand")))
							if err != nil {
								return err
							}
							if usedDeprecatedTicket && streams.Stderr != nil {
								// Best-effort deprecation warning on stderr while keeping stdout clean (NP-NITPICKING-005).
								_, _ = fmt.Fprintln(streams.Stderr, "Warning: --ticket is deprecated on rel tree; pass <ticket_id> as a positional argument instead.")
							}
							*outText = ui.RenderRelTree(res, cmd.Bool("trunc"), cfg, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							tid, k, v, err := svc.LabelSet(ctx, sh, cmd.Args().Get(0), cmd.String("ticket"))
							if err != nil {
								return err
							}
							*outText = ui.RenderLabelSet(tid, k, v, cfg, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							tid, k, err := svc.LabelRemove(ctx, sh, cmd.Args().Get(0), cmd.String("ticket"))
							if err != nil {
								return err
							}
							*outText = ui.RenderLabelRemove(tid, k, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.LabelPropagate(ctx, sh, cmd.Args().Get(0), cmd.String("ticket"))
							if err != nil {
								return err
							}
							*outText = ui.RenderLabelPropagate(res, cfg, theme)
							return nil
						},
					},
					{
						Name:  "list",
						Usage: "List all in-use label keys and value counts",
						Flags: append(shared.HierarchyPresenceFlags(),
							shared.BoolWithInverse("trunc", "Truncate long labels to column width", truncDefault),
						),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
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
							*outText = ui.RenderLabelList(groups, cmd.Bool("trunc"), cfg, theme)
							return nil
						},
					},
				},
			},
			{
				Name:   "comment",
				Usage:  "Add, show, and search comments",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:      "add",
						Usage:     "Append an immutable comment to a ticket",
						ArgsUsage: "<ticket_id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "ticket", Hidden: true, Usage: "Deprecated alias for positional <ticket_id>"},
							&cli.StringFlag{Name: "body", Usage: "Comment body (GFM Markdown)"},
							&cli.BoolFlag{Name: "interactive", Usage: "Open inline interactive comment form on stderr"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							tid, usedDeprecatedTicket, err := shared.ResolvePositionalOrDeprecatedTicketID(cmd)
							if err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							body := cmd.String("body")
							if cmd.Bool("interactive") {
								_, canonicalID, err := core.ParseTicketID(tid)
								if err != nil {
									return err
								}
								if err := ui.RunCommentAddForm(ctx, streams, cfg, canonicalID, &body); err != nil {
									return err
								}
							}
							res, err := svc.CommentAdd(ctx, sh, tid, body)
							if err != nil {
								return err
							}
							if usedDeprecatedTicket && streams.Stderr != nil {
								// Best-effort deprecation warning on stderr while keeping stdout clean (NP-NITPICKING-005).
								_, _ = fmt.Fprintln(streams.Stderr, "Warning: --ticket is deprecated on comment add; pass <ticket_id> as a positional argument instead.")
							}
							*outText = ui.RenderCommentAdd(res, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							m, err := svc.CommentShow(ctx, sh, cmd.Args().Get(0))
							if err != nil {
								return err
							}
							*outText = ui.RenderCommentShow(m, cfg, theme)
							return nil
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
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							q := cmd.Args().Get(0)
							matches, err := svc.CommentSearch(ctx, core.CommentSearchRequest{
								Shared:           sh,
								Query:            q,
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
							*outText = ui.RenderCommentSearch(matches, q, cfg, theme)
							return nil
						},
					},
				},
			},
			{
				Name:   "workspace",
				Usage:  "Initialize, inspect, diagnose, fix, upgrade, and reset workspaces",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:      "init",
						Usage:     "Initialize a new .np/ workspace with a permanent prefix",
						ArgsUsage: "[<prefix>]",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckMaxArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							posPrefix := cmd.Args().Get(0)
							if sh.WorkspaceSet && sh.ExplicitWorkspace == "" {
								return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid workspace path", "--workspace must not be empty")
							}
							prefix := posPrefix
							if prefix == "" {
								prefix = sh.ExplicitPrefix
							}
							if prefix == "" {
								return core.NewError(core.CategoryValidationError, "missing_prefix", "Missing prefix",
									"specify a permanent project prefix (1-10 uppercase ASCII letters)")
							}
							if err := crdt.ValidatePrefix(prefix); err != nil {
								return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid prefix", err.Error())
							}
							if err := confirmAction(ctx, rng, opener, ttyTheme, "workspace init "+prefix); err != nil {
								return err
							}
							info, err := svc.WorkspaceInit(ctx, sh, posPrefix)
							if err != nil {
								return err
							}
							*outText = ui.RenderWorkspaceInit(info, theme)
							return nil
						},
					},
					{
						Name:  "info",
						Usage: "Show resolved workspace path, prefix, and replica ID",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							info, err := svc.WorkspaceInfo(ctx, sh)
							if err != nil {
								return err
							}
							*outText = ui.RenderWorkspaceInfo(info, theme)
							return nil
						},
					},
					{
						Name:  "doctor",
						Usage: "Run read-only workspace health diagnostics",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							rep, err := svc.WorkspaceDoctor(ctx, sh)
							if err != nil {
								return err
							}
							*outText = ui.RenderWorkspaceDoctor(rep, cfg, theme)
							return nil
						},
					},
					{
						Name:      "fix",
						Usage:     "Preview or apply one named structural fix",
						ArgsUsage: "<check_id>",
						Flags: []cli.Flag{
							shared.BoolWithInverse("dry-run", "Preview planned repairs without modifying state", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							checkID := cmd.Args().Get(0)
							dryRun := cmd.Bool("dry-run")
							if checkID == "search_index" && !dryRun {
								if err := validateAuthorPresent(sh); err != nil {
									return err
								}
								if err := validateWorkspacePathAndPrefix(sh); err != nil {
									return err
								}
								if err := confirmAction(ctx, rng, opener, ttyTheme, "workspace fix search_index"); err != nil {
									return err
								}
							}
							if checkID == "local_claims" && !dryRun {
								// Show what the repair would remove before asking. A waiting prompt holds no lock,
								// so the repair decides again what to remove.
								preview, err := svc.WorkspaceFix(ctx, sh, checkID, true)
								if err != nil {
									return err
								}
								if !preview.ClaimDamage.IsPresent() {
									preview.DryRun = false
									*outText = ui.RenderWorkspaceFix(preview, cfg, theme)
									return nil
								}
								if err := confirmAction(ctx, rng, opener, ttyTheme, describeClaimRepair(preview.ClaimDamage)); err != nil {
									return err
								}
							}
							res, err := svc.WorkspaceFix(ctx, sh, checkID, dryRun)
							if err != nil {
								return err
							}
							*outText = ui.RenderWorkspaceFix(res, cfg, theme)
							return nil
						},
					},
					{
						Name:  "upgrade",
						Usage: "Upgrade an older workspace storage schema to the current version",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							plan, err := svc.PlanWorkspaceUpgrade(ctx, sh)
							if err != nil {
								return err
							}
							if plan.AlreadyCurrent {
								*outText = ui.RenderWorkspaceUpgradeAlreadyCurrent(plan.WorkspacePath, plan.ToVersion, theme)
								return nil
							}
							actionSummary := fmt.Sprintf("workspace upgrade (schema v%d → v%d)", plan.FromVersion, plan.ToVersion)
							if plan.ActiveClaims > 0 {
								actionSummary = fmt.Sprintf("workspace upgrade (schema v%d → v%d; breaks %d active claim(s))", plan.FromVersion, plan.ToVersion, plan.ActiveClaims)
							}
							if err := confirmAction(ctx, rng, opener, ttyTheme, actionSummary); err != nil {
								return err
							}
							res, err := svc.WorkspaceUpgrade(ctx, sh)
							if err != nil {
								return err
							}
							*outText = ui.RenderWorkspaceUpgrade(res, theme)
							return nil
						},
					},
					{
						Name:  "reset",
						Usage: "Clear all tickets, operations, tombstones, and claims while preserving prefix",
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							if err := validateWorkspacePathAndPrefix(sh); err != nil {
								return err
							}
							if err := confirmAction(ctx, rng, opener, ttyTheme, "workspace reset"); err != nil {
								return err
							}
							info, err := svc.WorkspaceReset(ctx, sh)
							if err != nil {
								return err
							}
							*outText = ui.RenderWorkspaceReset(info, theme)
							return nil
						},
					},
				},
			},
			{
				Name:   "bundle",
				Usage:  "Create, restore, merge, combine, and compare CRDT bundles",
				Action: shared.GroupHelpAction(nil),
				Commands: []*cli.Command{
					{
						Name:      "create",
						Usage:     "Serialize durable CRDT operations into a v1 bundle file",
						ArgsUsage: "[<output_path>]",
						Flags: []cli.Flag{
							shared.BoolWithInverse("overwrite", "Overwrite an existing output file", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckMaxArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.BundleCreate(ctx, sh, cmd.Args().Get(0), cmd.Args().Len() > 0, cmd.Bool("overwrite"))
							if err != nil {
								return err
							}
							*outText = ui.RenderBundleCreate(res, theme)
							return nil
						},
					},
					{
						Name:      "restore",
						Usage:     "Replace workspace durable state from a bundle file and clear local claims",
						ArgsUsage: "<input_path>",
						Flags: []cli.Flag{
							&cli.Int64Flag{Name: "tolerance-seconds", Value: 60, Usage: "Clock skew tolerance in seconds"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							inputPath := cmd.Args().Get(0)
							toleranceSeconds := cmd.Int64("tolerance-seconds")
							if inputPath == "" {
								return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid input path", "input path cannot be empty")
							}
							if toleranceSeconds < 0 {
								return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid --tolerance-seconds", "--tolerance-seconds must be non-negative")
							}
							if err := validateWorkspacePathAndPrefix(sh); err != nil {
								return err
							}
							if err := confirmAction(ctx, rng, opener, ttyTheme, "bundle restore "+strconv.Quote(inputPath)); err != nil {
								return err
							}
							res, err := svc.BundleRestore(ctx, sh, inputPath, toleranceSeconds)
							if err != nil {
								return err
							}
							*outText = ui.RenderBundleRestore(res, theme)
							return nil
						},
					},
					{
						Name:      "merge",
						Usage:     "Preview or merge a same-prefix bundle into the workspace",
						ArgsUsage: "<input_path>",
						Flags: []cli.Flag{
							shared.BoolWithInverse("dry-run", "Preview merge report without modifying workspace", false),
							&cli.Int64Flag{Name: "tolerance-seconds", Value: 60, Usage: "Clock skew tolerance in seconds"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							inputPath := cmd.Args().Get(0)
							dryRun := cmd.Bool("dry-run")
							toleranceSeconds := cmd.Int64("tolerance-seconds")
							if !dryRun {
								if inputPath == "" {
									return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid input path", "input path cannot be empty")
								}
								if toleranceSeconds < 0 {
									return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid --tolerance-seconds", "--tolerance-seconds must be non-negative")
								}
								if err := validateWorkspacePathAndPrefix(sh); err != nil {
									return err
								}
								if err := confirmAction(ctx, rng, opener, ttyTheme, "bundle merge "+strconv.Quote(inputPath)); err != nil {
									return err
								}
							}
							res, err := svc.BundleMerge(ctx, sh, inputPath, dryRun, toleranceSeconds)
							if err != nil {
								return err
							}
							*outText = ui.RenderBundleMerge(res, cfg, theme)
							return nil
						},
					},
					{
						Name:  "combine",
						Usage: "Combine one or more same-prefix bundles without opening a workspace",
						Flags: []cli.Flag{
							&cli.StringSliceFlag{Name: "input", Required: true, Usage: "Repeatable input bundle path"},
							&cli.StringFlag{Name: "output", Required: true, Usage: "Output bundle path"},
							shared.BoolWithInverse("overwrite", "Overwrite an existing output file", false),
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 0); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.BundleCombine(ctx, sh, cmd.StringSlice("input"), cmd.String("output"), cmd.Bool("overwrite"))
							if err != nil {
								return err
							}
							*outText = ui.RenderBundleCombine(res, cfg, theme)
							return nil
						},
					},
					{
						Name:      "compare",
						Usage:     "Compare operation sets between workspace and bundle, or between two bundles",
						ArgsUsage: "<input_path>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "to-bundle", Usage: "Second bundle path (workspace-free comparison)"},
						},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							if err := shared.CheckExactArgs(cmd, 1); err != nil {
								return err
							}
							sh, err := shared.ResolveSharedOptions(cmd, core.ModeNitpicking, env, cwd)
							if err != nil {
								return err
							}
							res, err := svc.BundleCompare(ctx, sh, cmd.Args().Get(0), cmd.String("to-bundle"), cmd.IsSet("to-bundle"))
							if err != nil {
								return err
							}
							*outText = ui.RenderBundleCompare(res, now, cfg, theme)
							return nil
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
					*outText = strings.TrimSpace(author) + "\n"
					return nil
				},
			},
			{
				Name:  "version",
				Usage: "Show CLI, spec, and bundle version metadata",
				Action: func(_ context.Context, cmd *cli.Command) error {
					if err := shared.CheckExactArgs(cmd, 0); err != nil {
						return err
					}
					*outText = ui.RenderVersion(core.GetVersionInfo(), theme)
					return nil
				},
			},
		},
	}
}
