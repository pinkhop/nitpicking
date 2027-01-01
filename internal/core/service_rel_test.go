package core_test

import (
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func byAlicePair(endpoints [2]string, parentOpID *string, opType crdt.OpType, payload crdt.Payload) crdt.Operation {
	return crdt.Operation{
		CausalParent: parentOpID,
		ReplicaID:    "replica-before",
		WallTimeMS:   nowMS,
		Author:       "alice",
		Endpoints:    endpoints,
		OpType:       opType,
		Payload:      payload,
	}
}

func TestService_RelAdd_AllTypesAndRefusals(t *testing.T) {
	t.Parallel()

	t.Run("success for blocked_by, blocks, related_to on claimed tickets without token", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name     string
			src, tgt string
			relType  core.RelType
			wantOp   crdt.OpType
			wantPay  crdt.Payload
		}{
			{
				name: "blocked_by normalizes endpoints",
				src:  "APP-zzzzzz", tgt: "APP-aaaaaa", relType: core.RelBlockedBy,
				wantOp:  crdt.OpBlockingSet,
				wantPay: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
			},
			{
				name: "blocks swaps endpoints",
				src:  "APP-zzzzzz", tgt: "APP-aaaaaa", relType: core.RelBlocks,
				wantOp:  crdt.OpBlockingSet,
				wantPay: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			{
				name: "related_to normalizes endpoints",
				src:  "APP-zzzzzz", tgt: "APP-aaaaaa", relType: core.RelRelatedTo,
				wantOp:  crdt.OpRelatedSet,
				wantPay: crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"},
					seedTicket{ID: "APP-zzzzzz", ClaimToken: "tok-z"},
				)
				before := takeSnapshot(t, store)

				// When
				res, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: tc.src, Type: tc.relType, Target: tc.tgt,
				})
				// Then
				if err != nil {
					t.Fatalf("RelAdd: %v", err)
				}
				requireSame(t, "result", core.RelMutateResult{
					SourceID: tc.src, Type: tc.relType, TargetID: tc.tgt, NoOp: false,
				}, res)
				requireEmitted(t, []crdt.Operation{
					byAlicePair([2]string{"APP-aaaaaa", "APP-zzzzzz"}, nil, tc.wantOp, tc.wantPay),
				}, before, takeSnapshot(t, store))
			})
		}
	})

	t.Run("related_to between ancestor and descendant succeeds", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"})
		before := takeSnapshot(t, store)

		// When
		res, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
			Shared: human(), Source: "APP-aaaaaa", Type: core.RelRelatedTo, Target: "APP-bbbbbb",
		})
		// Then
		if err != nil {
			t.Fatalf("RelAdd: %v", err)
		}
		if res.NoOp {
			t.Fatal("expected NoOp=false")
		}
		requireEmitted(t, []crdt.Operation{
			byAlicePair([2]string{"APP-aaaaaa", "APP-bbbbbb"}, nil, crdt.OpRelatedSet, crdt.Payload{RelatedState: crdt.RelatedPresent}),
		}, before, takeSnapshot(t, store))
	})

	t.Run("opposite-direction blocking refused including with closed ticket", func(t *testing.T) {
		t.Parallel()

		for _, state := range []crdt.State{crdt.StateOpen, crdt.StateClosed} {
			for _, secondType := range []core.RelType{core.RelBlockedBy, core.RelBlocks} {
				name := string(state) + "/" + string(secondType)
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					// Given: A blocked_by B already active.
					svc, store := newSeededWorkspace(
						t,
						seedTicket{ID: "APP-aaaaaa", State: state},
						seedTicket{ID: "APP-bbbbbb"},
					)
					if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
						Shared: human(), Source: "APP-aaaaaa", Type: core.RelBlockedBy, Target: "APP-bbbbbb",
					}); err != nil {
						t.Fatalf("precondition failed: RelAdd: %v", err)
					}
					before := takeSnapshot(t, store)

					// When: attempt B blocked_by A (either via B blocked_by A or A blocks B)
					src, tgt := "APP-bbbbbb", "APP-aaaaaa"
					if secondType == core.RelBlocks {
						src, tgt = "APP-aaaaaa", "APP-bbbbbb"
					}
					_, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
						Shared: human(), Source: src, Type: secondType, Target: tgt,
					})

					// Then
					requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
				})
			}
		}
	})

	t.Run("transitive 3-node blocking cycle refused when non-closed, allowed when intermediate is closed", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name     string
			midState crdt.State
			relType  core.RelType
			wantErr  bool
		}{
			{"open_mid/blocked_by_refused", crdt.StateOpen, core.RelBlockedBy, true},
			{"deferred_mid/blocks_refused", crdt.StateDeferred, core.RelBlocks, true},
			{"closed_mid/blocked_by_allowed", crdt.StateClosed, core.RelBlockedBy, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given: A blocked_by B, B blocked_by C.
				const a, b, c = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc"
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: a},
					seedTicket{ID: b, State: tc.midState},
					seedTicket{ID: c},
				)
				if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: a, Type: core.RelBlockedBy, Target: b,
				}); err != nil {
					t.Fatalf("precondition failed: %v", err)
				}
				if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: b, Type: core.RelBlockedBy, Target: c,
				}); err != nil {
					t.Fatalf("precondition failed: %v", err)
				}
				before := takeSnapshot(t, store)

				// When: close the cycle C blocked_by A (or A blocks C)
				src, tgt := c, a
				if tc.relType == core.RelBlocks {
					src, tgt = a, c
				}
				_, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: src, Type: tc.relType, Target: tgt,
				})

				// Then
				if tc.wantErr {
					requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
					return
				}
				if err != nil {
					t.Fatalf("expected success through closed intermediate, got %v", err)
				}
			})
		}
	})

	t.Run("ancestor-descendant blocking refused; deleted intermediate allowed", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name    string
			src     string
			relType core.RelType
			tgt     string
		}{
			{"child blocked_by parent", "APP-bbbbbb", core.RelBlockedBy, "APP-aaaaaa"},
			{"parent blocks child", "APP-aaaaaa", core.RelBlocks, "APP-bbbbbb"},
			{"grandchild blocked_by grandparent", "APP-cccccc", core.RelBlockedBy, "APP-aaaaaa"},
			{"grandparent blocked_by grandchild", "APP-aaaaaa", core.RelBlockedBy, "APP-cccccc"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa"},
					seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"},
					seedTicket{ID: "APP-cccccc", Parent: "APP-bbbbbb"},
				)
				before := takeSnapshot(t, store)

				// When
				_, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: tc.src, Type: tc.relType, Target: tc.tgt,
				})

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}

		t.Run("merged parent cycle pair refused", func(t *testing.T) {
			t.Parallel()

			// Given: A <-> B cycle via merge
			base := []seedTicket{{ID: "APP-aaaaaa"}, {ID: "APP-bbbbbb", Parent: "APP-aaaaaa"}}
			svc, store := newSeededWorkspace(t, base...)
			bundleOps := append(seedOperations(base...), remoteOperation("APP-aaaaaa", "cyc-ab", 20, crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-bbbbbb"),
			}))
			path := writeBundle(t, store, bundleOps...)
			if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
				t.Fatalf("precondition failed: merge cycle: %v", err)
			}
			before := takeSnapshot(t, store)

			// When
			_, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: "APP-aaaaaa", Type: core.RelBlockedBy, Target: "APP-bbbbbb",
			})

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})

		t.Run("former ancestor-descendant separated by deleted parent allowed", func(t *testing.T) {
			t.Parallel()

			// Given: A -> deleted B -> C
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa"},
				seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", Deleted: true},
				seedTicket{ID: "APP-cccccc", Parent: "APP-bbbbbb"},
			)

			// When
			res, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: "APP-cccccc", Type: core.RelBlockedBy, Target: "APP-aaaaaa",
			})
			// Then
			if err != nil {
				t.Fatalf("RelAdd: %v", err)
			}
			if res.NoOp {
				t.Fatal("expected NoOp=false")
			}
			_ = store
		})
	})

	t.Run("self-relationship, invalid type, missing author, not found, prefix mismatch", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name    string
			author  string
			src     string
			relType core.RelType
			tgt     string
			wantCat core.Category
		}{
			{"self blocked_by", "alice", "APP-aaaaaa", core.RelBlockedBy, "app-aaaaaa", core.CategoryValidationError},
			{"self blocks", "alice", "APP-aaaaaa", core.RelBlocks, "APP-aaaaaa", core.CategoryValidationError},
			{"self related_to", "alice", "APP-aaaaaa", core.RelRelatedTo, "APP-aaaaaa", core.CategoryValidationError},
			{"invalid type", "alice", "APP-aaaaaa", "depends_on", "APP-bbbbbb", core.CategoryValidationError},
			{"missing author", "", "APP-aaaaaa", core.RelBlockedBy, "APP-bbbbbb", core.CategoryValidationError},
			{"missing source", "alice", "APP-zzzzzz", core.RelBlockedBy, "APP-bbbbbb", core.CategoryNotFound},
			{"deleted target", "alice", "APP-aaaaaa", core.RelBlockedBy, "APP-dddddd", core.CategoryNotFound},
			{"prefix mismatch", "alice", "APP-aaaaaa", core.RelBlockedBy, "OTH-bbbbbb", core.CategoryPrefixMismatch},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa"},
					seedTicket{ID: "APP-bbbbbb"},
					seedTicket{ID: "APP-dddddd", Deleted: true},
				)
				before := takeSnapshot(t, store)
				sh := human()
				sh.Author = tc.author

				// When
				_, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: sh, Source: tc.src, Type: tc.relType, Target: tc.tgt,
				})

				// Then
				requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
			})
		}
	})

	t.Run("idempotent no-op repeats emit zero ops", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name       string
			firstType  core.RelType
			repeatSrc  string
			repeatType core.RelType
			repeatTgt  string
		}{
			{"repeat blocked_by", core.RelBlockedBy, "APP-aaaaaa", core.RelBlockedBy, "APP-bbbbbb"},
			{"repeat blocked_by as blocks", core.RelBlockedBy, "APP-bbbbbb", core.RelBlocks, "APP-aaaaaa"},
			{"repeat blocks", core.RelBlocks, "APP-aaaaaa", core.RelBlocks, "APP-bbbbbb"},
			{"repeat related_to same order", core.RelRelatedTo, "APP-aaaaaa", core.RelRelatedTo, "APP-bbbbbb"},
			{"repeat related_to reversed order", core.RelRelatedTo, "APP-bbbbbb", core.RelRelatedTo, "APP-aaaaaa"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb"})
				if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: "APP-aaaaaa", Type: tc.firstType, Target: "APP-bbbbbb",
				}); err != nil {
					t.Fatalf("precondition failed: RelAdd: %v", err)
				}
				before := takeSnapshot(t, store)

				// When
				res, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: tc.repeatSrc, Type: tc.repeatType, Target: tc.repeatTgt,
				})
				// Then
				if err != nil {
					t.Fatalf("RelAdd repeat: %v", err)
				}
				if !res.NoOp {
					t.Fatal("expected NoOp=true")
				}
				requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
			})
		}
	})
}

func TestService_RelRemove_AndReAdd(t *testing.T) {
	t.Parallel()

	t.Run("remove succeeds for each type and chains causal_parent", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name    string
			addType core.RelType
			remSrc  string
			remType core.RelType
			remTgt  string
			wantOp  crdt.OpType
			wantPay crdt.Payload
		}{
			{
				name: "blocked_by", addType: core.RelBlockedBy,
				remSrc: "APP-aaaaaa", remType: core.RelBlockedBy, remTgt: "APP-bbbbbb",
				wantOp: crdt.OpBlockingSet, wantPay: crdt.Payload{BlockingDirection: crdt.BlockingNone},
			},
			{
				name: "blocks", addType: core.RelBlocks,
				remSrc: "APP-aaaaaa", remType: core.RelBlocks, remTgt: "APP-bbbbbb",
				wantOp: crdt.OpBlockingSet, wantPay: crdt.Payload{BlockingDirection: crdt.BlockingNone},
			},
			{
				name: "related_to reversed", addType: core.RelRelatedTo,
				remSrc: "APP-bbbbbb", remType: core.RelRelatedTo, remTgt: "APP-aaaaaa",
				wantOp: crdt.OpRelatedSet, wantPay: crdt.Payload{RelatedState: crdt.RelatedAbsent},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa", ClaimToken: "tok-a"},
					seedTicket{ID: "APP-bbbbbb"},
				)
				if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: "APP-aaaaaa", Type: tc.addType, Target: "APP-bbbbbb",
				}); err != nil {
					t.Fatalf("precondition failed: RelAdd: %v", err)
				}
				before := takeSnapshot(t, store)
				addOpID := before.Operations[len(before.Operations)-1].OpID

				// When
				res, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: tc.remSrc, Type: tc.remType, Target: tc.remTgt,
				})
				// Then
				if err != nil {
					t.Fatalf("RelRemove: %v", err)
				}
				if res.NoOp {
					t.Fatal("expected NoOp=false")
				}
				requireEmitted(t, []crdt.Operation{
					byAlicePair([2]string{"APP-aaaaaa", "APP-bbbbbb"}, &addOpID, tc.wantOp, tc.wantPay),
				}, before, takeSnapshot(t, store))
			})
		}
	})

	t.Run("no-ops: absent edge, already removed, opposite direction", func(t *testing.T) {
		t.Parallel()

		for _, relType := range []core.RelType{core.RelBlockedBy, core.RelBlocks, core.RelRelatedTo} {
			t.Run("never added/"+string(relType), func(t *testing.T) {
				t.Parallel()
				svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb"})
				before := takeSnapshot(t, store)

				res, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: "APP-aaaaaa", Type: relType, Target: "APP-bbbbbb",
				})
				if err != nil {
					t.Fatalf("RelRemove: %v", err)
				}
				if !res.NoOp {
					t.Fatal("expected NoOp=true")
				}
				requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
			})
		}

		t.Run("already removed is no-op", func(t *testing.T) {
			t.Parallel()

			// Given: A blocked_by B added and removed.
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb"})
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: "APP-aaaaaa", Type: core.RelBlockedBy, Target: "APP-bbbbbb",
			}); err != nil {
				t.Fatalf("precondition failed: RelAdd: %v", err)
			}
			if _, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: "APP-aaaaaa", Type: core.RelBlockedBy, Target: "APP-bbbbbb",
			}); err != nil {
				t.Fatalf("precondition failed: RelRemove: %v", err)
			}
			before := takeSnapshot(t, store)

			// When
			res, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: "APP-aaaaaa", Type: core.RelBlockedBy, Target: "APP-bbbbbb",
			})
			// Then
			if err != nil {
				t.Fatalf("RelRemove repeat: %v", err)
			}
			if !res.NoOp {
				t.Fatal("expected NoOp=true")
			}
			requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
		})

		t.Run("opposite blocking direction is no-op and preserves active edge", func(t *testing.T) {
			t.Parallel()

			// Given: A blocked_by B
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb"})
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: "APP-aaaaaa", Type: core.RelBlockedBy, Target: "APP-bbbbbb",
			}); err != nil {
				t.Fatalf("precondition failed: RelAdd: %v", err)
			}
			before := takeSnapshot(t, store)

			// When: remove B blocked_by A (opposite direction)
			res, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: "APP-bbbbbb", Type: core.RelBlockedBy, Target: "APP-aaaaaa",
			})
			// Then
			if err != nil {
				t.Fatalf("RelRemove: %v", err)
			}
			if !res.NoOp {
				t.Fatal("expected NoOp=true")
			}
			requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
		})
	})

	t.Run("refusals: self, invalid type, missing author, missing or deleted ticket", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name    string
			author  string
			src     string
			relType core.RelType
			tgt     string
			wantCat core.Category
		}{
			{"self", "alice", "APP-aaaaaa", core.RelBlockedBy, "APP-aaaaaa", core.CategoryValidationError},
			{"invalid type", "alice", "APP-aaaaaa", "bad", "APP-bbbbbb", core.CategoryValidationError},
			{"missing author", "", "APP-aaaaaa", core.RelBlockedBy, "APP-bbbbbb", core.CategoryValidationError},
			{"missing target", "alice", "APP-aaaaaa", core.RelRelatedTo, "APP-zzzzzz", core.CategoryNotFound},
			{"deleted target", "alice", "APP-aaaaaa", core.RelBlockedBy, "APP-dddddd", core.CategoryNotFound},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa"},
					seedTicket{ID: "APP-bbbbbb"},
					seedTicket{ID: "APP-dddddd", Deleted: true},
				)
				before := takeSnapshot(t, store)
				sh := human()
				sh.Author = tc.author

				_, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
					Shared: sh, Source: tc.src, Type: tc.relType, Target: tc.tgt,
				})
				requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
			})
		}
	})

	t.Run("remove followed by re-add works for all types and opposite direction", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name      string
			firstType core.RelType
			reAddSrc  string
			reAddType core.RelType
			reAddTgt  string
			wantOp    crdt.OpType
			wantPay   crdt.Payload
		}{
			{
				name: "blocked_by re-add", firstType: core.RelBlockedBy,
				reAddSrc: "APP-aaaaaa", reAddType: core.RelBlockedBy, reAddTgt: "APP-bbbbbb",
				wantOp: crdt.OpBlockingSet, wantPay: crdt.Payload{BlockingDirection: crdt.BlockingABlockedByB},
			},
			{
				name: "blocks re-add", firstType: core.RelBlocks,
				reAddSrc: "APP-aaaaaa", reAddType: core.RelBlocks, reAddTgt: "APP-bbbbbb",
				wantOp: crdt.OpBlockingSet, wantPay: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
			},
			{
				name: "related_to re-add", firstType: core.RelRelatedTo,
				reAddSrc: "APP-aaaaaa", reAddType: core.RelRelatedTo, reAddTgt: "APP-bbbbbb",
				wantOp: crdt.OpRelatedSet, wantPay: crdt.Payload{RelatedState: crdt.RelatedPresent},
			},
			{
				name: "blocked_by removed then opposite direction added", firstType: core.RelBlockedBy,
				reAddSrc: "APP-bbbbbb", reAddType: core.RelBlockedBy, reAddTgt: "APP-aaaaaa",
				wantOp: crdt.OpBlockingSet, wantPay: crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given: added then removed.
				svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb"})
				if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: "APP-aaaaaa", Type: tc.firstType, Target: "APP-bbbbbb",
				}); err != nil {
					t.Fatalf("precondition failed: RelAdd: %v", err)
				}
				if _, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: "APP-aaaaaa", Type: tc.firstType, Target: "APP-bbbbbb",
				}); err != nil {
					t.Fatalf("precondition failed: RelRemove: %v", err)
				}
				before := takeSnapshot(t, store)
				remOpID := before.Operations[len(before.Operations)-1].OpID

				// When
				res, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: tc.reAddSrc, Type: tc.reAddType, Target: tc.reAddTgt,
				})
				// Then
				if err != nil {
					t.Fatalf("RelAdd re-add: %v", err)
				}
				if res.NoOp {
					t.Fatal("expected NoOp=false")
				}
				requireEmitted(t, []crdt.Operation{
					byAlicePair([2]string{"APP-aaaaaa", "APP-bbbbbb"}, &remOpID, tc.wantOp, tc.wantPay),
				}, before, takeSnapshot(t, store))
			})
		}
	})
}

func TestService_RelSummary_And_RelGraph(t *testing.T) {
	t.Parallel()

	// setupComplexWorkspace seeds hierarchies (including closed parent, genuinely dangling parent,
	// and a merged parent cycle), blocking chains (including closed-cycle and merged open-cycle),
	// related clusters, and a standalone ticket.
	setupComplexWorkspace := func(t *testing.T) *core.Service {
		t.Helper()
		cycBase := []seedTicket{
			{ID: "APP-cyc001"},
			{ID: "APP-cyc002", Parent: "APP-cyc001"},
			{ID: "APP-bcyc01"},
			{ID: "APP-bcyc02"},
			{ID: "APP-bcyc03"},
		}
		svc, store := newSeededWorkspace(
			t,
			cycBase[0],
			cycBase[1],
			cycBase[2],
			cycBase[3],
			cycBase[4],
			seedTicket{ID: "APP-cyc003", Parent: "APP-cyc001"}, // hanging off parent cycle
			seedTicket{ID: "APP-c0s000", State: crdt.StateClosed},
			seedTicket{ID: "APP-chd000", Parent: "APP-c0s000"}, // parent is closed (excluded when includeClosed=false)
			seedTicket{ID: "APP-dead00", Deleted: true},
			seedTicket{ID: "APP-dng000", Parent: "APP-dead00"}, // genuinely dangling parent
			seedTicket{ID: "APP-par000"},
			seedTicket{ID: "APP-kyd000", Parent: "APP-par000"},
			seedTicket{ID: "APP-cbk001"},
			seedTicket{ID: "APP-cbk002", State: crdt.StateClosed},
			seedTicket{ID: "APP-cbk003"},
			seedTicket{ID: "APP-re1001"},
			seedTicket{ID: "APP-re1002", State: crdt.StateClosed},
			seedTicket{ID: "APP-re1003"},
			seedTicket{ID: "APP-s00000"},
		)

		// Blocking cycle through closed ticket: cbk001 -> cbk002 (closed) -> cbk003 -> cbk001
		for _, e := range [][2]string{{"APP-cbk001", "APP-cbk002"}, {"APP-cbk002", "APP-cbk003"}, {"APP-cbk003", "APP-cbk001"}} {
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: e[0], Type: core.RelBlockedBy, Target: e[1],
			}); err != nil {
				t.Fatalf("precondition failed: RelAdd %v: %v", e, err)
			}
		}
		// Related cluster with closed bridge: re1001 - re1002 (closed) - re1003, plus open re1001 - re1003
		for _, e := range [][2]string{{"APP-re1001", "APP-re1002"}, {"APP-re1002", "APP-re1003"}, {"APP-re1001", "APP-re1003"}} {
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: e[0], Type: core.RelRelatedTo, Target: e[1],
			}); err != nil {
				t.Fatalf("precondition failed: RelAdd related %v: %v", e, err)
			}
		}
		// Local side of open blocking cycle: bcyc01 -> bcyc02 -> bcyc03
		if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
			Shared: human(), Source: "APP-bcyc01", Type: core.RelBlockedBy, Target: "APP-bcyc02",
		}); err != nil {
			t.Fatalf("precondition failed: bcyc01->02: %v", err)
		}
		if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
			Shared: human(), Source: "APP-bcyc02", Type: core.RelBlockedBy, Target: "APP-bcyc03",
		}); err != nil {
			t.Fatalf("precondition failed: bcyc02->03: %v", err)
		}

		// Merge incoming bundle introducing parent cycle (cyc001 -> cyc002) and closing blocking cycle (bcyc03 -> bcyc01)
		bcycPair := crdt.Operation{
			OpID:       "merge-bcyc31",
			ReplicaID:  "remote-replica",
			HLC:        crdt.HLC{PhysicalMS: seedStartMS + 200},
			WallTimeMS: seedStartMS + 200,
			Author:     "bob",
			Endpoints:  [2]string{"APP-bcyc01", "APP-bcyc03"},
			OpType:     crdt.OpBlockingSet,
			Payload:    crdt.Payload{BlockingDirection: crdt.BlockingBBlockedByA},
		}
		bundleOps := append(seedOperations(cycBase...),
			remoteOperation("APP-cyc001", "merge-cyc12", 199, crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-cyc002"),
			}),
			bcycPair,
		)
		path := writeBundle(t, store, bundleOps...)
		if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
			t.Fatalf("precondition failed: BundleMerge: %v", err)
		}
		return svc
	}

	t.Run("RelSummary excludes closed by default", func(t *testing.T) {
		t.Parallel()
		svc := setupComplexWorkspace(t)

		res, err := svc.RelSummary(t.Context(), human(), false)
		if err != nil {
			t.Fatalf("RelSummary: %v", err)
		}
		want := core.RelSummaryResult{
			IncludeClosed: false,
			Hierarchies: []core.HierarchyComponent{
				{
					RootIDs:           nil,
					MemberIDs:         []string{"APP-cyc001", "APP-cyc002", "APP-cyc003"},
					Edges:             []core.HierarchyEdge{{ChildID: "APP-cyc001", ParentID: "APP-cyc002"}, {ChildID: "APP-cyc002", ParentID: "APP-cyc001"}, {ChildID: "APP-cyc003", ParentID: "APP-cyc001"}},
					HasCycle:          true,
					HasDanglingParent: false,
				},
				{
					RootIDs:           []string{"APP-dng000"},
					MemberIDs:         []string{"APP-dng000"},
					Edges:             []core.HierarchyEdge{{ChildID: "APP-dng000", ParentID: "APP-dead00", Dangling: true}},
					HasCycle:          false,
					HasDanglingParent: true,
				},
				{
					RootIDs:           []string{"APP-par000"},
					MemberIDs:         []string{"APP-kyd000", "APP-par000"},
					Edges:             []core.HierarchyEdge{{ChildID: "APP-kyd000", ParentID: "APP-par000"}},
					HasCycle:          false,
					HasDanglingParent: false,
				},
			},
			BlockingChains: []core.BlockingChainComponent{
				{
					MemberIDs:    []string{"APP-bcyc01", "APP-bcyc02", "APP-bcyc03"},
					Edges:        []core.BlockingEdge{{BlockedID: "APP-bcyc01", BlockerID: "APP-bcyc02"}, {BlockedID: "APP-bcyc02", BlockerID: "APP-bcyc03"}, {BlockedID: "APP-bcyc03", BlockerID: "APP-bcyc01"}},
					BlockerCycle: true,
				},
				{
					MemberIDs:    []string{"APP-cbk001", "APP-cbk003"},
					Edges:        []core.BlockingEdge{{BlockedID: "APP-cbk003", BlockerID: "APP-cbk001"}},
					BlockerCycle: false,
				},
			},
			RelatedClusters: []core.RelatedCluster{
				{MemberIDs: []string{"APP-re1001", "APP-re1003"}},
			},
		}
		requireSame(t, "RelSummary(includeClosed=false)", want, res)
	})

	t.Run("RelSummary includes closed when requested", func(t *testing.T) {
		t.Parallel()
		svc := setupComplexWorkspace(t)

		res, err := svc.RelSummary(t.Context(), human(), true)
		if err != nil {
			t.Fatalf("RelSummary: %v", err)
		}
		// Closed parent APP-c0s000 -> APP-chd000 appears; cbk001-cbk002-cbk003 becomes BlockerCycle: true.
		wantHierarchies := []core.HierarchyComponent{
			{
				RootIDs:   []string{"APP-c0s000"},
				MemberIDs: []string{"APP-c0s000", "APP-chd000"},
				Edges:     []core.HierarchyEdge{{ChildID: "APP-chd000", ParentID: "APP-c0s000"}},
			},
			{
				RootIDs:   nil,
				MemberIDs: []string{"APP-cyc001", "APP-cyc002", "APP-cyc003"},
				Edges:     []core.HierarchyEdge{{ChildID: "APP-cyc001", ParentID: "APP-cyc002"}, {ChildID: "APP-cyc002", ParentID: "APP-cyc001"}, {ChildID: "APP-cyc003", ParentID: "APP-cyc001"}},
				HasCycle:  true,
			},
			{
				RootIDs:           []string{"APP-dng000"},
				MemberIDs:         []string{"APP-dng000"},
				Edges:             []core.HierarchyEdge{{ChildID: "APP-dng000", ParentID: "APP-dead00", Dangling: true}},
				HasDanglingParent: true,
			},
			{
				RootIDs:   []string{"APP-par000"},
				MemberIDs: []string{"APP-kyd000", "APP-par000"},
				Edges:     []core.HierarchyEdge{{ChildID: "APP-kyd000", ParentID: "APP-par000"}},
			},
		}
		requireSame(t, "hierarchies", wantHierarchies, res.Hierarchies)
		requireSame(t, "blocking chains", []core.BlockingChainComponent{
			{
				MemberIDs:    []string{"APP-bcyc01", "APP-bcyc02", "APP-bcyc03"},
				Edges:        []core.BlockingEdge{{BlockedID: "APP-bcyc01", BlockerID: "APP-bcyc02"}, {BlockedID: "APP-bcyc02", BlockerID: "APP-bcyc03"}, {BlockedID: "APP-bcyc03", BlockerID: "APP-bcyc01"}},
				BlockerCycle: true,
			},
			{
				MemberIDs:    []string{"APP-cbk001", "APP-cbk002", "APP-cbk003"},
				Edges:        []core.BlockingEdge{{BlockedID: "APP-cbk001", BlockerID: "APP-cbk002"}, {BlockedID: "APP-cbk002", BlockerID: "APP-cbk003"}, {BlockedID: "APP-cbk003", BlockerID: "APP-cbk001"}},
				BlockerCycle: true,
			},
		}, res.BlockingChains)
		requireSame(t, "related clusters", []core.RelatedCluster{
			{MemberIDs: []string{"APP-re1001", "APP-re1002", "APP-re1003"}},
		}, res.RelatedClusters)
	})

	t.Run("RelGraph excludes closed and dangling targets by default", func(t *testing.T) {
		t.Parallel()
		svc := setupComplexWorkspace(t)

		resOpen, err := svc.RelGraph(t.Context(), human(), false)
		if err != nil {
			t.Fatalf("RelGraph(false): %v", err)
		}
		var openNodeIDs []string
		for _, n := range resOpen.Nodes {
			openNodeIDs = append(openNodeIDs, n.TicketID)
		}
		wantOpenNodes := []string{
			"APP-bcyc01", "APP-bcyc02", "APP-bcyc03",
			"APP-cbk001", "APP-cbk003",
			"APP-chd000",
			"APP-cyc001", "APP-cyc002", "APP-cyc003",
			"APP-dng000", "APP-kyd000", "APP-par000",
			"APP-re1001", "APP-re1003", "APP-s00000",
		}
		requireSame(t, "open nodes", wantOpenNodes, openNodeIDs)
		nodesByID := make(map[string]*core.TicketView, len(resOpen.Nodes))
		for _, n := range resOpen.Nodes {
			nodesByID[n.TicketID] = n
		}
		// APP-chd000's parent APP-c0s000 is closed (excluded from includeClosed=false),
		// yet APP-chd000 must still evaluate Ready=false (ancestor_closed).
		if nodesByID["APP-chd000"].Ready {
			t.Fatalf("expected APP-chd000 under closed parent to report Ready=false, got Ready=true")
		}
		if !nodesByID["APP-s00000"].Ready {
			t.Fatalf("expected standalone open leaf APP-s00000 to report Ready=true")
		}
		wantOpenEdges := []core.GraphEdge{
			{EdgeType: "blocked_by", SourceID: "APP-bcyc01", TargetID: "APP-bcyc02"},
			{EdgeType: "blocked_by", SourceID: "APP-bcyc02", TargetID: "APP-bcyc03"},
			{EdgeType: "blocked_by", SourceID: "APP-bcyc03", TargetID: "APP-bcyc01"},
			{EdgeType: "blocked_by", SourceID: "APP-cbk003", TargetID: "APP-cbk001"},
			{EdgeType: "parent", SourceID: "APP-cyc001", TargetID: "APP-cyc002"},
			{EdgeType: "parent", SourceID: "APP-cyc002", TargetID: "APP-cyc001"},
			{EdgeType: "parent", SourceID: "APP-cyc003", TargetID: "APP-cyc001"},
			{EdgeType: "parent", SourceID: "APP-dng000", TargetID: "APP-dead00", Dangling: true},
			{EdgeType: "parent", SourceID: "APP-kyd000", TargetID: "APP-par000"},
			{EdgeType: "related_to", SourceID: "APP-re1001", TargetID: "APP-re1003"},
		}
		requireSame(t, "open edges", wantOpenEdges, resOpen.Edges)
	})

	t.Run("RelGraph includes closed when requested", func(t *testing.T) {
		t.Parallel()
		svc := setupComplexWorkspace(t)

		resAll, err := svc.RelGraph(t.Context(), human(), true)
		if err != nil {
			t.Fatalf("RelGraph(true): %v", err)
		}
		if len(resAll.Nodes) != 18 {
			t.Fatalf("expected 18 nodes when includeClosed=true, got %d", len(resAll.Nodes))
		}
		wantAllEdges := []core.GraphEdge{
			{EdgeType: "blocked_by", SourceID: "APP-bcyc01", TargetID: "APP-bcyc02"},
			{EdgeType: "blocked_by", SourceID: "APP-bcyc02", TargetID: "APP-bcyc03"},
			{EdgeType: "blocked_by", SourceID: "APP-bcyc03", TargetID: "APP-bcyc01"},
			{EdgeType: "blocked_by", SourceID: "APP-cbk001", TargetID: "APP-cbk002"},
			{EdgeType: "blocked_by", SourceID: "APP-cbk002", TargetID: "APP-cbk003"},
			{EdgeType: "blocked_by", SourceID: "APP-cbk003", TargetID: "APP-cbk001"},
			{EdgeType: "parent", SourceID: "APP-chd000", TargetID: "APP-c0s000"},
			{EdgeType: "parent", SourceID: "APP-cyc001", TargetID: "APP-cyc002"},
			{EdgeType: "parent", SourceID: "APP-cyc002", TargetID: "APP-cyc001"},
			{EdgeType: "parent", SourceID: "APP-cyc003", TargetID: "APP-cyc001"},
			{EdgeType: "parent", SourceID: "APP-dng000", TargetID: "APP-dead00", Dangling: true},
			{EdgeType: "parent", SourceID: "APP-kyd000", TargetID: "APP-par000"},
			{EdgeType: "related_to", SourceID: "APP-re1001", TargetID: "APP-re1002"},
			{EdgeType: "related_to", SourceID: "APP-re1001", TargetID: "APP-re1003"},
			{EdgeType: "related_to", SourceID: "APP-re1002", TargetID: "APP-re1003"},
		}
		requireSame(t, "all edges", wantAllEdges, resAll.Edges)
	})
}

func TestService_RelTree_ExpandModesOrderingDanglingAndCycles(t *testing.T) {
	t.Parallel()

	// Tree:
	//   R (APP-aaaaaa)
	//     ├── ParentSib (APP-bbbbbb, P1) -> ParentSibKid (APP-cccccc)
	//     └── P (APP-dddddd, P2)
	//           ├── Sib1 (APP-eeeeee, P3) -> Sib1Kid (APP-ffffff)
	//           ├── Sib2 (APP-gggggg, P0) (higher priority sorts before Sib1)
	//           └── Target (APP-hhhhhh, P2, claimed) -> TargetKid (APP-jjjjjj)
	setupTree := func(t *testing.T) *core.Service {
		t.Helper()
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa"},
			seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", Priority: crdt.PriorityP1},
			seedTicket{ID: "APP-cccccc", Parent: "APP-bbbbbb"},
			seedTicket{ID: "APP-dddddd", Parent: "APP-aaaaaa", Priority: crdt.PriorityP2},
			seedTicket{ID: "APP-eeeeee", Parent: "APP-dddddd", Priority: crdt.PriorityP3},
			seedTicket{ID: "APP-ffffff", Parent: "APP-eeeeee"},
			seedTicket{ID: "APP-gggggg", Parent: "APP-dddddd", Priority: crdt.PriorityP0},
			seedTicket{ID: "APP-hhhhhh", Parent: "APP-dddddd", Priority: crdt.PriorityP2, ClaimToken: "tok-h"},
			seedTicket{ID: "APP-jjjjjj", Parent: "APP-hhhhhh"},
		)
		return svc
	}

	t.Run("expand target (default) keeps siblings compact and sorts children by priority then ID", func(t *testing.T) {
		t.Parallel()
		svc := setupTree(t)

		res, err := svc.RelTree(t.Context(), human(), "APP-hhhhhh", "")
		if err != nil {
			t.Fatalf("RelTree: %v", err)
		}
		if res.Expand != core.ExpandTarget || res.FocusedID != "APP-hhhhhh" || res.DanglingParentID != nil || res.CycleDetected {
			t.Fatalf("unexpected metadata: %+v", res)
		}
		if res.Root.TicketID != "APP-aaaaaa" || !res.Root.Expanded || len(res.Root.Children) != 2 {
			t.Fatalf("unexpected root: %+v", res.Root)
		}
		// ParentSib (P1) before P (P2)
		parentSib := res.Root.Children[0]
		if parentSib.TicketID != "APP-bbbbbb" || parentSib.Expanded || parentSib.ChildCount != 1 || len(parentSib.Children) != 0 {
			t.Fatalf("expected compact ParentSib with ChildCount=1, got %+v", parentSib)
		}
		p := res.Root.Children[1]
		if p.TicketID != "APP-dddddd" || !p.Expanded || len(p.Children) != 3 {
			t.Fatalf("unexpected P: %+v", p)
		}
		// P's children ordered: Sib2 (P0), Target (P2), Sib1 (P3)
		if p.Children[0].TicketID != "APP-gggggg" || p.Children[0].Expanded {
			t.Fatalf("expected compact Sib2 first, got %+v", p.Children[0])
		}
		target := p.Children[1]
		if target.TicketID != "APP-hhhhhh" || !target.Focused || !target.Expanded || !target.Claimed || target.Ready || len(target.Children) != 1 || target.Children[0].TicketID != "APP-jjjjjj" {
			t.Fatalf("unexpected target node: %+v", target)
		}
		sib1 := p.Children[2]
		if sib1.TicketID != "APP-eeeeee" || sib1.Expanded || sib1.ChildCount != 1 || len(sib1.Children) != 0 {
			t.Fatalf("expected compact Sib1, got %+v", sib1)
		}
	})

	t.Run("expand siblings expands direct siblings only, not ancestor siblings", func(t *testing.T) {
		t.Parallel()
		svc := setupTree(t)

		res, err := svc.RelTree(t.Context(), human(), "APP-hhhhhh", core.ExpandSiblings)
		if err != nil {
			t.Fatalf("RelTree: %v", err)
		}
		parentSib := res.Root.Children[0]
		if parentSib.Expanded || len(parentSib.Children) != 0 {
			t.Fatalf("expected ancestor sibling compact, got %+v", parentSib)
		}
		sib1 := res.Root.Children[1].Children[2]
		if !sib1.Expanded || len(sib1.Children) != 1 || sib1.Children[0].TicketID != "APP-ffffff" {
			t.Fatalf("expected direct sibling expanded, got %+v", sib1)
		}
	})

	t.Run("expand all expands ancestor siblings too", func(t *testing.T) {
		t.Parallel()
		svc := setupTree(t)

		res, err := svc.RelTree(t.Context(), human(), "APP-hhhhhh", core.ExpandAll)
		if err != nil {
			t.Fatalf("RelTree: %v", err)
		}
		parentSib := res.Root.Children[0]
		if !parentSib.Expanded || len(parentSib.Children) != 1 || parentSib.Children[0].TicketID != "APP-cccccc" {
			t.Fatalf("expected ancestor sibling expanded under --expand all, got %+v", parentSib)
		}
	})

	t.Run("dangling parent sets dangling_parent_id and excludes unrelated siblings", func(t *testing.T) {
		t.Parallel()

		// Given: both P and Other point to deleted X; Target is child of P.
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-xxxxxx", Deleted: true},
			seedTicket{ID: "APP-pppppp", Parent: "APP-xxxxxx"},
			seedTicket{ID: "APP-tttttt", Parent: "APP-pppppp"},
			seedTicket{ID: "APP-qqqqqq", Parent: "APP-xxxxxx"},
		)

		// When
		res, err := svc.RelTree(t.Context(), human(), "APP-tttttt", core.ExpandAll)
		// Then
		if err != nil {
			t.Fatalf("RelTree: %v", err)
		}
		if res.Root.TicketID != "APP-pppppp" || res.DanglingParentID == nil || *res.DanglingParentID != "APP-xxxxxx" || res.CycleDetected {
			t.Fatalf("unexpected dangling result: %+v", res)
		}
		if len(res.Root.Children) != 1 || res.Root.Children[0].TicketID != "APP-tttttt" {
			t.Fatalf("unexpected root children: %+v", res.Root.Children)
		}
	})

	setupCycle := func(t *testing.T) *core.Service {
		t.Helper()
		// Given: A -> B -> C -> A, plus hanging H -> A.
		base := []seedTicket{
			{ID: "APP-aaaaaa"},
			{ID: "APP-cccccc", Parent: "APP-aaaaaa"},
			{ID: "APP-bbbbbb", Parent: "APP-cccccc"},
			{ID: "APP-hhhhhh", Parent: "APP-aaaaaa"},
		}
		svc, store := newSeededWorkspace(t, base...)
		bundleOps := append(seedOperations(base[:3]...), remoteOperation("APP-aaaaaa", "cyc-ab", 20, crdt.OpFieldUpdate, crdt.Payload{
			Field: crdt.FieldParent, FieldValue: new("APP-bbbbbb"),
		}))
		path := writeBundle(t, store, bundleOps...)
		if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
			t.Fatalf("precondition failed: merge cycle: %v", err)
		}
		return svc
	}

	t.Run("cyclic parent focused on cycle member terminates cleanly", func(t *testing.T) {
		t.Parallel()
		svc := setupCycle(t)

		// When
		resCycle, err := svc.RelTree(t.Context(), human(), "APP-aaaaaa", core.ExpandTarget)
		// Then
		if err != nil {
			t.Fatalf("RelTree(cycle member): %v", err)
		}
		if !resCycle.CycleDetected || resCycle.DanglingParentID != nil || resCycle.Root.TicketID != "APP-cccccc" || resCycle.CycleParentID != "APP-aaaaaa" {
			t.Fatalf("unexpected cycle metadata: %+v", resCycle)
		}
		// Path: C -> B -> A; A's cyclic child C is omitted so A has ChildCount=2 (C and H), Children=[H].
		aNode := resCycle.Root.Children[0].Children[0]
		if aNode.TicketID != "APP-aaaaaa" || !aNode.Focused || !aNode.Expanded || aNode.ChildCount != 2 || len(aNode.Children) != 1 || aNode.Children[0].TicketID != "APP-hhhhhh" {
			t.Fatalf("unexpected A node in cycle: %+v", aNode)
		}
	})

	t.Run("cyclic parent focused on hanging descendant terminates cleanly", func(t *testing.T) {
		t.Parallel()
		svc := setupCycle(t)

		// When
		resHang, err := svc.RelTree(t.Context(), human(), "APP-hhhhhh", core.ExpandTarget)
		// Then
		if err != nil {
			t.Fatalf("RelTree(hanging): %v", err)
		}
		if !resHang.CycleDetected || resHang.Root.TicketID != "APP-cccccc" || resHang.CycleParentID != "APP-aaaaaa" {
			t.Fatalf("unexpected hanging metadata: %+v", resHang)
		}
	})

	t.Run("unexpanded non-open sibling parent nodes report exact ChildCount", func(t *testing.T) {
		t.Parallel()

		// Given: root with a deferred sibling parent (2 kids), a closed sibling parent (1 kid), and open focused leaf.
		svc, _ := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-aaaaaa"},
			seedTicket{ID: "APP-def000", Parent: "APP-aaaaaa", State: crdt.StateDeferred, Priority: crdt.PriorityP1},
			seedTicket{ID: "APP-def001", Parent: "APP-def000", State: crdt.StateDeferred},
			seedTicket{ID: "APP-def002", Parent: "APP-def000", State: crdt.StateClosed},
			seedTicket{ID: "APP-c0s000", Parent: "APP-aaaaaa", State: crdt.StateClosed, Priority: crdt.PriorityP2},
			seedTicket{ID: "APP-c0s001", Parent: "APP-c0s000", State: crdt.StateClosed},
			seedTicket{ID: "APP-tgt000", Parent: "APP-aaaaaa", Priority: crdt.PriorityP3},
		)

		// When: RelTree focuses APP-tgt000 with ExpandTarget (leaving non-open siblings compact).
		res, err := svc.RelTree(t.Context(), human(), "APP-tgt000", core.ExpandTarget)
		// Then: deferred sibling reports ChildCount=2 and closed sibling reports ChildCount=1.
		if err != nil {
			t.Fatalf("RelTree: %v", err)
		}
		if len(res.Root.Children) != 3 {
			t.Fatalf("expected 3 children under root, got %d", len(res.Root.Children))
		}
		defSib := res.Root.Children[0]
		clsSib := res.Root.Children[1]
		if defSib.TicketID != "APP-def000" || defSib.Expanded || defSib.ChildCount != 2 || len(defSib.Children) != 0 {
			t.Fatalf("expected compact deferred sibling with ChildCount=2, got %+v", defSib)
		}
		if clsSib.TicketID != "APP-c0s000" || clsSib.Expanded || clsSib.ChildCount != 1 || len(clsSib.Children) != 0 {
			t.Fatalf("expected compact closed sibling with ChildCount=1, got %+v", clsSib)
		}
	})

	t.Run("refusals: invalid expand, missing or deleted ticket, invalid ID", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name    string
			id      string
			expand  core.ExpandMode
			wantCat core.Category
		}{
			{"invalid expand", "APP-aaaaaa", "none", core.CategoryValidationError},
			{"missing ticket", "APP-zzzzzz", core.ExpandTarget, core.CategoryNotFound},
			{"deleted ticket", "APP-dddddd", core.ExpandTarget, core.CategoryNotFound},
			{"invalid ticket id", "bad", core.ExpandTarget, core.CategoryValidationError},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-dddddd", Deleted: true})
				_, err := svc.RelTree(t.Context(), human(), tc.id, tc.expand)
				if ref := asRefusal(t, err); ref.Category != tc.wantCat {
					t.Fatalf("expected %s, got %v", tc.wantCat, ref)
				}
			})
		}
	})
}
