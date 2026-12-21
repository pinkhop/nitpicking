package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/pinkhop/nitpicking/internal/bundle"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

// BundleCreateResult holds the result of nitpicking bundle create.
type BundleCreateResult struct {
	OutputPath     string
	Prefix         string
	BundleVersion  int
	OperationCount int
}

// BundleRestoreResult holds the result of nitpicking bundle restore.
type BundleRestoreResult struct {
	WorkspacePath  string
	Prefix         string
	OperationCount int
}

// BundleMergeResult holds the result of nitpicking bundle merge.
type BundleMergeResult struct {
	InputPath     string
	WorkspacePath string
	DryRun        bool
	Report        MergeReport
}

// BundleCombineResult holds the result of nitpicking bundle combine.
type BundleCombineResult struct {
	OutputPath    string
	FirstInput    string
	Prefix        string
	BundleVersion int
	Report        MergeReport
}

// BundleCompareResult holds the result of nitpicking bundle compare.
type BundleCompareResult struct {
	FirstLabel  string
	FirstIsWS   bool
	SecondLabel string
	Result      CompareResult
}

// WorkspaceInit initializes a new .np/ workspace (NP-CMD-WORKSPACE-001).
func (s *Service) WorkspaceInit(ctx context.Context, shared SharedOptions, posPrefix string) (WorkspaceInfo, error) {
	if shared.Mode == ModeNit {
		return WorkspaceInfo{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"workspace init is not available in nit")
	}
	if shared.WorkspaceSet && shared.ExplicitWorkspace == "" {
		return WorkspaceInfo{}, NewError(CategoryValidationError, "invalid_value", "Invalid workspace path", "--workspace must not be empty")
	}
	prefix := posPrefix
	if prefix == "" {
		prefix = shared.ExplicitPrefix
	}
	if prefix == "" {
		return WorkspaceInfo{}, NewError(CategoryValidationError, "missing_prefix", "Missing prefix",
			"specify a permanent project prefix (1-10 uppercase ASCII letters)")
	}
	if err := crdt.ValidatePrefix(prefix); err != nil {
		return WorkspaceInfo{}, NewError(CategoryValidationError, "invalid_value", "Invalid prefix", err.Error())
	}

	rootDir := shared.CWD
	if shared.ExplicitWorkspace != "" {
		p := shared.ExplicitWorkspace
		if !filepath.IsAbs(p) {
			p = filepath.Join(shared.CWD, p)
		}
		p = filepath.Clean(p)
		if filepath.Base(p) == ".np" {
			p = filepath.Dir(p)
		}
		rootDir = p
	}

	replicaID, err := GenerateReplicaID(s.rng)
	if err != nil {
		return WorkspaceInfo{}, err
	}
	salt, err := GenerateSalt(s.rng)
	if err != nil {
		return WorkspaceInfo{}, err
	}

	info, err := s.workspaces.InitWorkspace(ctx, rootDir, prefix, replicaID, salt)
	if err != nil {
		return WorkspaceInfo{}, s.translateErr(shared.Mode, err)
	}
	return info, nil
}

// WorkspaceInfo returns resolved workspace path, prefix, and replica ID (NP-CMD-WORKSPACE-002).
func (s *Service) WorkspaceInfo(ctx context.Context, shared SharedOptions) (WorkspaceInfo, error) {
	var out WorkspaceInfo
	err := s.openRead(ctx, shared, nil, func(info WorkspaceInfo, _ ReadModel, _ WorkspaceReader) error {
		out = info
		return nil
	})
	return out, err
}

// WorkspaceDoctor runs read-only workspace health diagnostics (NP-CMD-WORKSPACE-003..004, NP-DIAGNOSTICS-001..002).
func (s *Service) WorkspaceDoctor(ctx context.Context, shared SharedOptions) (DoctorReport, error) {
	expPrefix, err := validateSharedPrefixAndWorkspace(shared)
	if err != nil {
		return DoctorReport{}, err
	}

	targetPath, unreadableErr, dErr := s.workspaces.DiscoverForDoctor(ctx, DiscoveryOptions{
		ExplicitWorkspace: shared.ExplicitWorkspace,
		ExplicitPrefix:    expPrefix,
		CWD:               shared.CWD,
	})
	if dErr != nil {
		return DoctorReport{}, s.translateErr(shared.Mode, dErr)
	}
	if unreadableErr != nil {
		if unreadableErr.Kind == StorageLockTimeout {
			return DoctorReport{}, TranslateStorageErrorForMode(unreadableErr, shared.Mode)
		}
		remediation := "Workspace storage cannot be opened or repaired via nit; ensure a valid .np/ workspace exists or escalate to a human operator."
		if shared.Mode == ModeNitpicking {
			remediation = "Ensure a valid .np/ workspace exists or restore from a known good bundle."
		}
		return DoctorReport{
			WorkspacePath: targetPath,
			Healthy:       false,
			Findings: []DoctorFinding{{
				CheckID:      "workspace_integrity",
				Category:     "integrity",
				Severity:     "error",
				TicketIDs:    []string{},
				Message:      unreadableErr.Error(),
				WhyItMatters: "Workspace storage cannot be opened or verified.",
				Remediation:  remediation,
				Fixable:      false,
			}},
		}, nil
	}

	integrity, iErr := s.workspaces.InspectIntegrity(ctx, targetPath)
	if iErr != nil {
		return DoctorReport{}, s.translateErr(shared.Mode, iErr)
	}
	if integrity.OpenError != nil {
		if integrity.OpenError.Kind == StorageLockTimeout {
			return DoctorReport{}, TranslateStorageErrorForMode(integrity.OpenError, shared.Mode)
		}
		remediation := "Workspace storage cannot be opened or repaired via nit; escalate to a human operator."
		if shared.Mode == ModeNitpicking {
			remediation = "Restore from a valid bundle or re-initialize the workspace."
		}
		return DoctorReport{
			WorkspacePath: targetPath,
			Healthy:       false,
			Findings: []DoctorFinding{{
				CheckID:      "workspace_integrity",
				Category:     "integrity",
				Severity:     "error",
				TicketIDs:    []string{},
				Message:      integrity.OpenError.Error(),
				WhyItMatters: "Workspace storage cannot be opened or verified.",
				Remediation:  remediation,
				Fixable:      false,
			}},
		}, nil
	}

	if integrity.MetadataFailed {
		remediation := "Workspace metadata cannot be repaired via nit; escalate to a human operator to restore the workspace."
		if shared.Mode == ModeNitpicking {
			remediation = "Restore from a known good bundle with nitpicking bundle restore."
		}
		return DoctorReport{
			WorkspacePath: targetPath,
			Healthy:       false,
			Findings: []DoctorFinding{{
				CheckID:      "workspace_integrity",
				Category:     "integrity",
				Severity:     "error",
				TicketIDs:    []string{},
				Message:      "workspace_meta table failed integrity verification",
				WhyItMatters: "Workspace metadata cannot be trusted, so ticket data cannot be verified.",
				Remediation:  remediation,
				Fixable:      false,
			}},
		}, nil
	}

	var findings []DoctorFinding
	for _, tf := range integrity.TableFailures {
		remediation := "Workspace storage integrity cannot be repaired via nit; escalate to a human operator."
		if shared.Mode == ModeNitpicking {
			remediation = "Restore from a known good bundle or inspect storage integrity."
		}
		findings = append(findings, DoctorFinding{
			CheckID:      "workspace_integrity",
			Category:     "integrity",
			Severity:     "error",
			TicketIDs:    []string{},
			Message:      fmt.Sprintf("table %s failed integrity verification (%d failing row(s), %d failing bucket(s))", tf.TableName, tf.FailingRows, tf.FailingBuckets),
			WhyItMatters: "Out-of-band modification or corruption was detected in workspace storage.",
			Remediation:  remediation,
			Fixable:      false,
		})
	}

	if len(integrity.TableFailures) == 0 {
		if integrity.FTSDrifted {
			remediation := "The search index cannot be rebuilt via nit; escalate to a human operator to rebuild it."
			if shared.Mode == ModeNitpicking {
				remediation = "Run nitpicking workspace fix search_index to rebuild the FTS5 search index."
			}
			findings = append(findings, DoctorFinding{
				CheckID:      "search_index",
				Category:     "integrity",
				Severity:     "error",
				TicketIDs:    []string{},
				Message:      "FTS5 search index has drifted from materialized ticket and comment records",
				WhyItMatters: "Search queries may miss matching tickets or comments until the index is rebuilt.",
				Remediation:  remediation,
				Fixable:      shared.Mode == ModeNitpicking,
			})
		}

		// Read verified operations and claims to run domain checks.
		rErr := s.workspaces.Read(ctx, targetPath, func(r WorkspaceReader) error {
			info := r.Metadata()
			if expPrefix != "" && info.Prefix != expPrefix {
				pErr := NewError(CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
					fmt.Sprintf("workspace prefix %q does not match expected prefix %q", info.Prefix, expPrefix))
				pErr.Context = &ErrorContext{ExpectedPrefix: expPrefix, ActualPrefix: info.Prefix}
				return pErr
			}
			ops, err := r.AllOperations()
			if err != nil {
				return err
			}
			claims, err := r.ListClaims()
			if err != nil {
				return err
			}
			claimMap := make(map[string]ClaimRecord, len(claims))
			for _, cl := range claims {
				claimMap[cl.TicketID] = cl
			}
			rm := BuildReadModel(crdt.Reduce(ops), claimMap)
			findings = append(findings, EvaluateDiagnostics(rm, shared.Mode)...)
			return nil
		})
		if rErr != nil {
			return DoctorReport{}, s.translateErr(shared.Mode, rErr)
		}
	}

	SortFindings(findings)
	if findings == nil {
		findings = []DoctorFinding{}
	}
	healthy := true
	for _, f := range findings {
		if f.Severity == "error" {
			healthy = false
			break
		}
	}
	return DoctorReport{
		WorkspacePath: targetPath,
		Healthy:       healthy,
		Findings:      findings,
	}, nil
}

// WorkspaceFix previews or applies one named structural fix (NP-CMD-WORKSPACE-005, NP-DIAGNOSTICS-003).
func (s *Service) WorkspaceFix(ctx context.Context, shared SharedOptions, checkID string, dryRun bool) (FixResult, error) {
	author, err := requireAuthor(shared)
	if err != nil {
		return FixResult{}, err
	}

	switch checkID {
	case "dangling_parent", "parent_cycle", "depth_exceeded":
	case "search_index":
		if shared.Mode == ModeNit {
			return FixResult{}, NewError(CategoryValidationError, "disallowed_fix_check", "Disallowed fix check",
				fmt.Sprintf("check %q is not in nit's allowlist", checkID))
		}
		loc, err := s.discoverWorkspace(ctx, shared)
		if err != nil {
			return FixResult{}, err
		}
		if !dryRun {
			if err := s.workspaces.RebuildSearchIndex(ctx, loc.Path); err != nil {
				return FixResult{}, s.translateErr(shared.Mode, err)
			}
		}
		return FixResult{
			CheckID:         checkID,
			DryRun:          dryRun,
			ModifiedTickets: []ModifiedTicket{},
			IndexRebuilt:    true,
		}, nil
	default:
		return FixResult{}, NewError(CategoryValidationError, "disallowed_fix_check", "Unknown or non-fixable check",
			fmt.Sprintf("check %q cannot be fixed automatically", checkID))
	}

	var res FixResult
	res.CheckID = checkID
	res.DryRun = dryRun

	err = s.openWrite(ctx, shared, nil, func(info WorkspaceInfo, rm ReadModel, _ map[string]ClaimRecord, w WorkspaceWriter) error {
		repairs := planParentFix(checkID, rm.Reduced.Tickets)
		if repairs == nil {
			repairs = []ModifiedTicket{}
		}
		res.ModifiedTickets = repairs
		if dryRun || len(repairs) == 0 {
			res.AppliedCount = 0
			return nil
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		emitter := newOpEmitter(info, author, nowMS, s.rng)

		for _, rep := range repairs {
			mt := rm.Reduced.Tickets[rep.TicketID]
			fieldOp, err := emitter.emitTicketOp(rep.TicketID, slotWinningParent(mt.FieldSlots[crdt.FieldParent], mt.CreateOpID), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: nil,
			})
			if err != nil {
				return err
			}

			existingCIDs := make(map[string]bool, len(mt.Comments))
			for _, c := range mt.Comments {
				existingCIDs[c.CommentID] = true
			}
			cid, err := GenerateCommentID(rep.TicketID, existingCIDs, s.rng)
			if err != nil {
				return err
			}
			priorParentOp := ""
			if slot := mt.FieldSlots[crdt.FieldParent]; slot.WinningEnd != nil {
				priorParentOp = slot.WinningEnd.OpID
			}
			obsSlotOps := observedSlotOpsWithOverride(rep.TicketID, mt, rm.Reduced, priorParentOp, fieldOp.OpID)

			body := fmt.Sprintf("Automated fix (%s): cleared parent %s.", checkID, rep.ClearedParentID)
			if _, err := emitter.emitTicketOp(rep.TicketID, &mt.CreateOpID, crdt.OpCommentAdd, crdt.Payload{
				CommentID:       cid,
				CommentBody:     body,
				ObservedSlotOps: obsSlotOps,
			}); err != nil {
				return err
			}
		}

		if err := w.AppendOperations(emitter.ops, emitter.hlc); err != nil {
			return err
		}
		res.AppliedCount = len(repairs)
		return nil
	})
	return res, err
}

func planParentFix(checkID string, origTickets map[string]*crdt.MaterializedTicket) []ModifiedTicket {
	// Work on shallow clones so we can compute multi-step depth_exceeded without mutating origTickets.
	tickets := make(map[string]*crdt.MaterializedTicket, len(origTickets))
	for k, v := range origTickets {
		cp := *v
		tickets[k] = &cp
	}

	var repairs []ModifiedTicket
	switch checkID {
	case "dangling_parent":
		_, dangling, _ := findParentAnomalies(tickets)
		for _, tid := range dangling {
			repairs = append(repairs, ModifiedTicket{
				TicketID:        tid,
				ClearedParentID: *tickets[tid].Parent,
			})
		}
	case "parent_cycle":
		cycles, _, _ := findParentAnomalies(tickets)
		for _, cyc := range cycles {
			// Clear parent on cycle member with greatest canonical ticket_id (NP-DIAGNOSTICS-003).
			target := cyc[len(cyc)-1]
			repairs = append(repairs, ModifiedTicket{
				TicketID:        target,
				ClearedParentID: *tickets[target].Parent,
			})
		}
	case "depth_exceeded":
		for {
			depths := ComputeDepths(tickets)
			var depth6 []string
			for tid, d := range depths {
				if d == MaxHierarchyDepth+1 {
					depth6 = append(depth6, tid)
				}
			}
			if len(depth6) == 0 {
				break
			}
			slices.Sort(depth6)
			for _, tid := range depth6 {
				repairs = append(repairs, ModifiedTicket{
					TicketID:        tid,
					ClearedParentID: *tickets[tid].Parent,
				})
				tickets[tid].Parent = nil
			}
		}
	}
	slices.SortFunc(repairs, func(a, b ModifiedTicket) int {
		if a.TicketID < b.TicketID {
			return -1
		}
		if a.TicketID > b.TicketID {
			return 1
		}
		return 0
	})
	return repairs
}

// WorkspaceReset clears all durable operations and local claims while preserving prefix (NP-CMD-WORKSPACE-006).
func (s *Service) WorkspaceReset(ctx context.Context, shared SharedOptions) (WorkspaceInfo, error) {
	if shared.Mode == ModeNit {
		return WorkspaceInfo{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"workspace reset is not available in nit")
	}
	loc, err := s.discoverWorkspace(ctx, shared)
	if err != nil {
		return WorkspaceInfo{}, err
	}
	if shared.ExplicitPrefix != "" && loc.Prefix != shared.ExplicitPrefix {
		pErr := NewError(CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
			fmt.Sprintf("workspace prefix %q does not match expected prefix %q", loc.Prefix, shared.ExplicitPrefix))
		pErr.Context = &ErrorContext{ExpectedPrefix: shared.ExplicitPrefix, ActualPrefix: loc.Prefix}
		return WorkspaceInfo{}, pErr
	}

	newReplicaID, err := GenerateReplicaID(s.rng)
	if err != nil {
		return WorkspaceInfo{}, err
	}
	newSalt, err := GenerateSalt(s.rng)
	if err != nil {
		return WorkspaceInfo{}, err
	}
	info, err := s.workspaces.ResetWorkspace(ctx, loc.Path, newReplicaID, newSalt)
	if err != nil {
		return WorkspaceInfo{}, s.translateErr(shared.Mode, err)
	}
	return info, nil
}

// BundleCreate writes the workspace's durable operations to a canonical v1 bundle file (NP-CMD-BUNDLE-002..003).
func (s *Service) BundleCreate(ctx context.Context, shared SharedOptions, outputPath string, outputSet, overwrite bool) (BundleCreateResult, error) {
	if shared.Mode == ModeNit {
		return BundleCreateResult{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"bundle create is not available in nit")
	}
	if outputSet && outputPath == "" {
		return BundleCreateResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid output path",
			"output path cannot be empty")
	}

	var res BundleCreateResult
	err := s.openRead(ctx, shared, nil, func(info WorkspaceInfo, _ ReadModel, r WorkspaceReader) error {
		dst := outputPath
		if !outputSet {
			dst = info.Prefix + ".npb"
		}
		if !filepath.IsAbs(dst) {
			dst = filepath.Join(shared.CWD, dst)
		}

		if err := checkOutputDestination(s.bundles, dst, overwrite); err != nil {
			return err
		}

		ops, err := r.AllOperations()
		if err != nil {
			return err
		}
		raw, err := bundle.Encode(crdt.Bundle{
			Version:    1,
			Prefix:     info.Prefix,
			Operations: ops,
		})
		if err != nil {
			return NewError(CategoryValidationError, "invalid_bundle", "Failed to encode bundle", err.Error())
		}
		if err := s.bundles.WriteFileAtomic(dst, raw); err != nil {
			return err
		}

		res = BundleCreateResult{
			OutputPath:     dst,
			Prefix:         info.Prefix,
			BundleVersion:  1,
			OperationCount: len(ops),
		}
		return nil
	})
	return res, err
}

// BundleRestore replaces workspace durable state from a bundle file and clears local claims (NP-CMD-BUNDLE-004).
func (s *Service) BundleRestore(ctx context.Context, shared SharedOptions, inputPath string, toleranceSeconds int64) (BundleRestoreResult, error) {
	if shared.Mode == ModeNit {
		return BundleRestoreResult{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"bundle restore is not available in nit")
	}
	if inputPath == "" {
		return BundleRestoreResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid input path", "input path cannot be empty")
	}
	if toleranceSeconds < 0 {
		return BundleRestoreResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --tolerance-seconds", "--tolerance-seconds must be non-negative")
	}

	loc, err := s.discoverWorkspace(ctx, shared)
	if err != nil {
		return BundleRestoreResult{}, err
	}

	absIn := resolvePath(shared.CWD, inputPath)
	b, validOps, err := s.readAndValidateBundle(shared.Mode, absIn)
	if err != nil {
		return BundleRestoreResult{}, err
	}
	if b.Prefix != loc.Prefix {
		pErr := NewError(CategoryPrefixMismatch, "bundle_prefix_mismatch", "Prefix mismatch",
			fmt.Sprintf("bundle prefix %q does not match workspace prefix %q", b.Prefix, loc.Prefix))
		pErr.Context = &ErrorContext{ExpectedPrefix: loc.Prefix, ActualPrefix: b.Prefix}
		return BundleRestoreResult{}, pErr
	}

	nowMS := s.clock.NowUTC().UTC().UnixMilli()
	newHLC, err := ValidateAndAdvanceRemote(crdt.HLC{}, nowMS, validOps, toleranceSeconds)
	if err != nil {
		return BundleRestoreResult{}, err
	}
	newReplicaID, err := GenerateReplicaID(s.rng)
	if err != nil {
		return BundleRestoreResult{}, err
	}

	var res BundleRestoreResult
	err = s.workspaces.Write(ctx, loc.Path, func(w WorkspaceWriter) error {
		info := w.Metadata()
		if err := w.ReplaceAllOperations(validOps, newReplicaID, newHLC); err != nil {
			return err
		}
		if err := w.ClearAllClaims(); err != nil {
			return err
		}
		res = BundleRestoreResult{
			WorkspacePath:  info.Path,
			Prefix:         info.Prefix,
			OperationCount: len(validOps),
		}
		return nil
	})
	return res, s.translateErr(shared.Mode, err)
}

// BundleMerge previews or merges a same-prefix bundle into the workspace (NP-CMD-BUNDLE-005).
func (s *Service) BundleMerge(ctx context.Context, shared SharedOptions, inputPath string, dryRun bool, toleranceSeconds int64) (BundleMergeResult, error) {
	if shared.Mode == ModeNit {
		return BundleMergeResult{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"bundle merge is not available in nit")
	}
	if inputPath == "" {
		return BundleMergeResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid input path", "input path cannot be empty")
	}
	if toleranceSeconds < 0 {
		return BundleMergeResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --tolerance-seconds", "--tolerance-seconds must be non-negative")
	}

	loc, err := s.discoverWorkspace(ctx, shared)
	if err != nil {
		return BundleMergeResult{}, err
	}

	absIn := resolvePath(shared.CWD, inputPath)
	b, validIncoming, err := s.readAndValidateBundle(shared.Mode, absIn)
	if err != nil {
		return BundleMergeResult{}, err
	}
	if b.Prefix != loc.Prefix {
		pErr := NewError(CategoryPrefixMismatch, "bundle_prefix_mismatch", "Prefix mismatch",
			fmt.Sprintf("bundle prefix %q does not match workspace prefix %q", b.Prefix, loc.Prefix))
		pErr.Context = &ErrorContext{ExpectedPrefix: loc.Prefix, ActualPrefix: b.Prefix}
		return BundleMergeResult{}, pErr
	}

	var res BundleMergeResult
	handle := func(info WorkspaceInfo, preOps []crdt.Operation, w WorkspaceWriter) error {
		wsBundle := crdt.Bundle{Version: 1, Prefix: info.Prefix, Operations: preOps}
		inBundle := crdt.Bundle{Version: 1, Prefix: b.Prefix, Operations: validIncoming}
		_, unionOps, uErr := crdt.ValidateMergeUnion(wsBundle, inBundle)
		if uErr != nil {
			return translateCRDTValidationErr(uErr)
		}

		preIDs := make(map[string]bool, len(preOps))
		for _, op := range preOps {
			preIDs[op.OpID] = true
		}
		var newlyAdded []crdt.Operation
		for _, op := range unionOps {
			if !preIDs[op.OpID] {
				newlyAdded = append(newlyAdded, op)
			}
		}

		nowMS := s.clock.NowUTC().UTC().UnixMilli()
		newHLC, err := ValidateAndAdvanceRemote(info.HLC, nowMS, newlyAdded, toleranceSeconds)
		if err != nil {
			return err
		}
		// The tolerance covers the whole bundle, including operations that are
		// already present (NP-CMD-BUNDLE-005). Only new operations advance the HLC.
		if err := validateRemoteTimestamps(nowMS, validIncoming, toleranceSeconds); err != nil {
			return err
		}

		report := BuildMergeReport(preOps, validIncoming)
		if !dryRun && len(newlyAdded) > 0 {
			if err := w.AppendOperations(newlyAdded, newHLC); err != nil {
				return err
			}
			// Remove local claims ONLY on tickets deleted by the merge (NP-MERGE-001).
			postReduced := crdt.Reduce(unionOps)
			claims, err := w.ListClaims()
			if err != nil {
				return err
			}
			for _, cl := range claims {
				if postReduced.DeletedTickets[cl.TicketID] {
					if err := w.DeleteClaim(cl.TicketID); err != nil {
						return err
					}
				}
			}
		}

		res = BundleMergeResult{
			InputPath:     absIn,
			WorkspacePath: info.Path,
			DryRun:        dryRun,
			Report:        report,
		}
		return nil
	}

	if dryRun {
		err = s.workspaces.Read(ctx, loc.Path, func(r WorkspaceReader) error {
			ops, err := r.AllOperations()
			if err != nil {
				return err
			}
			return handle(r.Metadata(), ops, nil)
		})
	} else {
		err = s.workspaces.Write(ctx, loc.Path, func(w WorkspaceWriter) error {
			ops, err := w.AllOperations()
			if err != nil {
				return err
			}
			return handle(w.Metadata(), ops, w)
		})
	}
	return res, s.translateErr(shared.Mode, err)
}

// BundleCombine combines one or more same-prefix bundles without opening a workspace (NP-CMD-BUNDLE-006).
func (s *Service) BundleCombine(ctx context.Context, shared SharedOptions, inputs []string, outputPath string, overwrite bool) (BundleCombineResult, error) {
	if shared.Mode == ModeNit {
		return BundleCombineResult{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"bundle combine is not available in nit")
	}
	if len(inputs) == 0 {
		return BundleCombineResult{}, NewError(CategoryValidationError, "invalid_value", "Missing --input", "at least one --input bundle is required")
	}
	if outputPath == "" {
		return BundleCombineResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --output", "--output path cannot be empty")
	}

	absOut := resolvePath(shared.CWD, outputPath)
	if err := checkOutputDestination(s.bundles, absOut, overwrite); err != nil {
		return BundleCombineResult{}, s.translateErr(shared.Mode, err)
	}

	bundles := make([]crdt.Bundle, 0, len(inputs))
	for _, in := range inputs {
		if in == "" {
			return BundleCombineResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --input", "--input path cannot be empty")
		}
		absIn := resolvePath(shared.CWD, in)
		b, validOps, err := s.readAndValidateBundle(shared.Mode, absIn)
		if err != nil {
			return BundleCombineResult{}, err
		}
		// Validate timestamp ceiling per NP-CMD-BUNDLE-001.
		for _, op := range validOps {
			if op.WallTimeMS > uint64(MaxSupportedTimestampMS) || op.HLC.PhysicalMS > uint64(MaxSupportedTimestampMS) {
				return BundleCombineResult{}, NewError(CategoryValidationError, "timestamp_out_of_range", "Timestamp exceeds supported ceiling",
					fmt.Sprintf("operation %s has timestamp exceeding 9999-12-31T23:59:59.999Z", op.OpID))
			}
		}
		b.Operations = validOps
		bundles = append(bundles, b)
	}

	prefix, combinedOps, err := crdt.ValidateMergeUnion(bundles...)
	if err != nil {
		return BundleCombineResult{}, translateCRDTValidationErr(err)
	}

	raw, err := bundle.Encode(crdt.Bundle{
		Version:    1,
		Prefix:     prefix,
		Operations: combinedOps,
	})
	if err != nil {
		return BundleCombineResult{}, NewError(CategoryValidationError, "invalid_bundle", "Failed to encode combined bundle", err.Error())
	}
	if err := s.bundles.WriteFileAtomic(absOut, raw); err != nil {
		return BundleCombineResult{}, s.translateErr(shared.Mode, err)
	}

	report := BuildCombineReport(bundles, combinedOps)
	return BundleCombineResult{
		OutputPath:    absOut,
		FirstInput:    resolvePath(shared.CWD, inputs[0]),
		Prefix:        prefix,
		BundleVersion: 1,
		Report:        report,
	}, nil
}

// BundleCompare compares operation sets between workspace and bundle or between two bundles (NP-CMD-BUNDLE-007).
func (s *Service) BundleCompare(ctx context.Context, shared SharedOptions, inputPath, toBundlePath string, toBundleSet bool) (BundleCompareResult, error) {
	if shared.Mode == ModeNit {
		return BundleCompareResult{}, NewError(CategoryValidationError, "unsupported_command", "Unsupported command",
			"bundle compare is not available in nit")
	}
	if inputPath == "" {
		return BundleCompareResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid input path", "input path cannot be empty")
	}
	if toBundleSet && toBundlePath == "" {
		return BundleCompareResult{}, NewError(CategoryValidationError, "invalid_value", "Invalid --to-bundle", "--to-bundle path cannot be empty")
	}

	absIn := resolvePath(shared.CWD, inputPath)

	// Bundle-vs-bundle mode (workspace-free).
	if toBundleSet {
		absOther := resolvePath(shared.CWD, toBundlePath)
		b1, ops1, err := s.readAndValidateBundle(shared.Mode, absIn)
		if err != nil {
			return BundleCompareResult{}, err
		}
		b2, ops2, err := s.readAndValidateBundle(shared.Mode, absOther)
		if err != nil {
			return BundleCompareResult{}, err
		}
		prefix, _, uErr := crdt.ValidateMergeUnion(
			crdt.Bundle{Version: 1, Prefix: b1.Prefix, Operations: ops1},
			crdt.Bundle{Version: 1, Prefix: b2.Prefix, Operations: ops2},
		)
		if uErr != nil {
			return BundleCompareResult{}, translateCRDTValidationErr(uErr)
		}
		return BundleCompareResult{
			FirstLabel:  absIn,
			FirstIsWS:   false,
			SecondLabel: absOther,
			Result:      CompareOperationSets(prefix, ops1, ops2),
		}, nil
	}

	// Workspace-vs-bundle mode.
	var res BundleCompareResult
	err := s.openRead(ctx, shared, nil, func(info WorkspaceInfo, _ ReadModel, r WorkspaceReader) error {
		b, inOps, err := s.readAndValidateBundle(shared.Mode, absIn)
		if err != nil {
			return err
		}
		wsOps, err := r.AllOperations()
		if err != nil {
			return err
		}
		prefix, _, uErr := crdt.ValidateMergeUnion(
			crdt.Bundle{Version: 1, Prefix: info.Prefix, Operations: wsOps},
			crdt.Bundle{Version: 1, Prefix: b.Prefix, Operations: inOps},
		)
		if uErr != nil {
			return translateCRDTValidationErr(uErr)
		}
		res = BundleCompareResult{
			FirstLabel:  info.Path,
			FirstIsWS:   true,
			SecondLabel: absIn,
			Result:      CompareOperationSets(prefix, wsOps, inOps),
		}
		return nil
	})
	return res, err
}

func resolvePath(cwd, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(cwd, p))
}

func checkOutputDestination(files ForAccessingBundleFiles, dst string, overwrite bool) error {
	st, err := files.Stat(dst)
	if err != nil {
		return err
	}
	if st.Exists {
		if st.IsDir {
			return TranslateStorageError(&StorageError{
				Kind:    StorageIOError,
				Message: fmt.Sprintf("destination %q is a directory", dst),
			})
		}
		if !overwrite {
			return NewError(CategoryValidationError, "output_exists", "Output file already exists",
				fmt.Sprintf("destination file %q already exists; pass --overwrite to replace it", dst))
		}
	}
	parent := filepath.Dir(dst)
	pst, err := files.Stat(parent)
	if err != nil {
		return err
	}
	if !pst.Exists || !pst.IsDir {
		return TranslateStorageError(&StorageError{
			Kind:    StorageIOError,
			Message: fmt.Sprintf("destination parent directory %q does not exist", parent),
		})
	}
	return nil
}

func (s *Service) readAndValidateBundle(mode ClientMode, path string) (crdt.Bundle, []crdt.Operation, error) {
	raw, err := s.bundles.ReadFile(path)
	if err != nil {
		return crdt.Bundle{}, nil, s.translateErr(mode, err)
	}
	b, err := bundle.Decode(raw)
	if err != nil {
		if errors.Is(err, bundle.ErrUnsupportedVersion) {
			return crdt.Bundle{}, nil, NewError(CategoryStorageError, "unsupported_version", "Unsupported bundle version", err.Error())
		}
		return crdt.Bundle{}, nil, NewError(CategoryValidationError, "invalid_bundle", "Invalid bundle file", err.Error())
	}
	validOps, err := crdt.ValidateBundle(b)
	if err != nil {
		return crdt.Bundle{}, nil, translateCRDTValidationErr(err)
	}
	for _, op := range validOps {
		if op.WallTimeMS > uint64(MaxSupportedTimestampMS) || op.HLC.PhysicalMS > uint64(MaxSupportedTimestampMS) {
			return crdt.Bundle{}, nil, NewError(CategoryValidationError, "timestamp_out_of_range", "Timestamp exceeds supported ceiling",
				fmt.Sprintf("operation %s has timestamp exceeding 9999-12-31T23:59:59.999Z", op.OpID))
		}
	}
	return b, validOps, nil
}

func translateCRDTValidationErr(err error) *Error {
	if ve, ok := errors.AsType[*crdt.ValidationError](err); ok {
		switch ve.Kind {
		case crdt.ErrPrefixMismatch:
			e := NewError(CategoryPrefixMismatch, "bundle_prefix_mismatch", "Prefix mismatch", ve.Message)
			e.Context = &ErrorContext{ExpectedPrefix: ve.ExpectedPrefix, ActualPrefix: ve.ActualPrefix}
			return e
		case crdt.ErrConflictingDuplicateOpID:
			e := NewError(CategoryValidationError, "conflicting_duplicate_op_id", "Conflicting duplicate operation ID", ve.Message)
			e.Context = &ErrorContext{OpID: ve.OpID}
			return e
		case crdt.ErrTicketIDCollision:
			e := NewError(CategoryValidationError, "ticket_id_collision", "Ticket ID collision", ve.Message)
			e.Context = &ErrorContext{TicketIDs: ve.TicketIDs}
			return e
		default:
			e := NewError(CategoryValidationError, "invalid_bundle", "Invalid bundle operation set", ve.Message)
			if ve.OpID != "" {
				e.Context = &ErrorContext{OpID: ve.OpID}
			}
			return e
		}
	}
	return NewError(CategoryValidationError, "invalid_bundle", "Invalid bundle", err.Error())
}
