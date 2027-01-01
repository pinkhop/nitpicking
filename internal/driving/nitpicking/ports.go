package nitpicking

import (
	"context"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// Service is the narrow driving-port interface for all 45 nitpicking commands.
type Service interface {
	Ready(ctx context.Context, req core.ReadyRequest) ([]*core.TicketView, error)

	TicketCreate(ctx context.Context, req core.TicketCreateRequest) (core.TicketCreateResult, error)
	TicketShow(ctx context.Context, shared core.SharedOptions, rawTicketID string) (*core.TicketView, error)
	TicketUpdate(ctx context.Context, req core.TicketUpdateRequest) (core.TicketUpdateResult, error)
	TicketDelete(ctx context.Context, req core.TicketDeleteRequest) (core.TicketDeleteResult, error)
	TicketHistory(ctx context.Context, shared core.SharedOptions, rawTicketID string) ([]crdt.HistoryEntry, error)
	TicketProgress(ctx context.Context, shared core.SharedOptions, rawTicketID string) (core.TicketProgressResult, error)

	StateClose(ctx context.Context, req core.StateCloseRequest) (core.StateTransitionResult, error)
	StateCloseCompleted(ctx context.Context, req core.StateCloseCompletedRequest) (core.StateCloseCompletedResult, error)
	StateDefer(ctx context.Context, req core.StateDeferRequest) (core.StateTransitionResult, error)
	StateUndefer(ctx context.Context, req core.StateUndeferRequest) (core.StateTransitionResult, error)

	ClaimList(ctx context.Context, req core.ClaimListRequest) ([]*core.TicketView, error)
	ClaimAcquire(ctx context.Context, req core.ClaimAcquireRequest) (core.ClaimReceipt, error)
	ClaimNext(ctx context.Context, req core.ClaimNextRequest) (core.ClaimReceipt, error)
	ClaimRelease(ctx context.Context, shared core.SharedOptions, rawTicketID string, token core.OptionalToken) (string, error)
	ClaimBreak(ctx context.Context, shared core.SharedOptions, rawTicketID string) (core.ClaimBreakResult, error)

	QueryList(ctx context.Context, req core.QueryListRequest) ([]*core.TicketView, error)
	QueryBlocked(ctx context.Context, req core.QueryBlockedRequest) ([]*core.TicketView, error)
	QueryClosable(ctx context.Context, req core.QueryClosableRequest) ([]*core.TicketView, error)
	QuerySearch(ctx context.Context, req core.QuerySearchRequest) ([]core.QuerySearchHit, error)
	QueryTally(ctx context.Context, shared core.SharedOptions) (core.TallyResult, error)

	RelAdd(ctx context.Context, req core.RelMutateRequest) (core.RelMutateResult, error)
	RelRemove(ctx context.Context, req core.RelMutateRequest) (core.RelMutateResult, error)
	RelSummary(ctx context.Context, shared core.SharedOptions, includeClosed bool) (core.RelSummaryResult, error)
	RelGraph(ctx context.Context, shared core.SharedOptions, includeClosed bool) (core.RelGraphResult, error)
	RelTree(ctx context.Context, shared core.SharedOptions, rawTicketID string, expand core.ExpandMode) (core.RelTreeResult, error)

	LabelSet(ctx context.Context, shared core.SharedOptions, rawLabel, rawTicketID string) (string, string, string, error)
	LabelRemove(ctx context.Context, shared core.SharedOptions, rawKey, rawTicketID string) (string, string, error)
	LabelPropagate(ctx context.Context, shared core.SharedOptions, rawKey, rawTicketID string) (core.LabelPropagateResult, error)
	LabelList(ctx context.Context, req core.LabelListRequest) ([]core.LabelListGroup, error)

	CommentAdd(ctx context.Context, shared core.SharedOptions, rawTicketID, body string) (core.CommentAddResult, error)
	CommentShow(ctx context.Context, shared core.SharedOptions, rawCommentID string) (core.CommentMatch, error)
	CommentSearch(ctx context.Context, req core.CommentSearchRequest) ([]core.CommentMatch, error)

	WorkspaceInit(ctx context.Context, shared core.SharedOptions, posPrefix string) (core.WorkspaceInfo, error)
	WorkspaceInfo(ctx context.Context, shared core.SharedOptions) (core.WorkspaceInfo, error)
	WorkspaceDoctor(ctx context.Context, shared core.SharedOptions) (core.DoctorReport, error)
	WorkspaceFix(ctx context.Context, shared core.SharedOptions, checkID string, dryRun bool) (core.FixResult, error)
	WorkspaceReset(ctx context.Context, shared core.SharedOptions) (core.WorkspaceInfo, error)
	PlanWorkspaceUpgrade(ctx context.Context, shared core.SharedOptions) (core.WorkspaceUpgradePlan, error)
	WorkspaceUpgrade(ctx context.Context, shared core.SharedOptions) (core.WorkspaceUpgradeResult, error)

	BundleCreate(ctx context.Context, shared core.SharedOptions, outputPath string, outputSet, overwrite bool) (core.BundleCreateResult, error)
	BundleRestore(ctx context.Context, shared core.SharedOptions, inputPath string, toleranceSeconds int64) (core.BundleRestoreResult, error)
	BundleMerge(ctx context.Context, shared core.SharedOptions, inputPath string, dryRun bool, toleranceSeconds int64) (core.BundleMergeResult, error)
	BundleCombine(ctx context.Context, shared core.SharedOptions, inputs []string, outputPath string, overwrite bool) (core.BundleCombineResult, error)
	BundleCompare(ctx context.Context, shared core.SharedOptions, inputPath, toBundlePath string, toBundleSet bool) (core.BundleCompareResult, error)
}
