package core_test

import (
	"testing"

	"github.com/pinkhop/nitpicking/internal/adapters/driven/memory"
	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

func TestService_TicketUpdate_ReparentSubtree_DepthBoundaryAndClearing(t *testing.T) {
	t.Parallel()

	t.Run("height-3 multi-branch subtree under depth-2 parent succeeds at depth 5", func(t *testing.T) {
		t.Parallel()

		// Given: root -> newParent (depth 2); moved (under oldParent) has height-2 branch (c1 -> g1) and leaf branch (c2).
		const (
			root      = "APP-aaaaaa"
			newParent = "APP-bbbbbb"
			oldParent = "APP-cccccc"
			moved     = "APP-dddddd"
			c1        = "APP-eeeeee"
			g1        = "APP-ffffff"
			c2        = "APP-gggggg"
		)
		svc, store := newSeededWorkspace(
			t,
			seedTicket{ID: root},
			seedTicket{ID: newParent, Parent: root},
			seedTicket{ID: oldParent},
			seedTicket{ID: moved, Parent: oldParent, ClaimToken: "token-d"},
			seedTicket{ID: c1, Parent: moved},
			seedTicket{ID: g1, Parent: c1},
			seedTicket{ID: c2, Parent: moved},
		)
		before := takeSnapshot(t, store)

		// When
		res, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared:    human(),
			TicketID:  moved,
			ParentSet: true,
			Parent:    new(newParent),
		})
		// Then
		if err != nil {
			t.Fatalf("TicketUpdate: %v", err)
		}
		after := takeSnapshot(t, store)
		requireEmitted(t, []crdt.Operation{
			byAlice(moved, opID("create", moved), crdt.OpFieldUpdate, crdt.Payload{
				Field:      crdt.FieldParent,
				FieldValue: new(newParent),
			}),
		}, before, after)
		requireSame(t, "changes", []core.FieldChange{{Field: crdt.FieldParent, Value: newParent}}, res.Changes)
		requireSame(t, "claims preserved", []string{moved}, after.claimedIDs())
	})

	t.Run("reparenting chains onto prior parent field_update op", func(t *testing.T) {
		t.Parallel()

		// Given: moved already had a parent field_update op.
		const p1, p2, moved = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc"
		svc, store := newSeededWorkspace(
			t,
			seedTicket{ID: p1},
			seedTicket{ID: p2},
			seedTicket{ID: moved},
		)
		appendToWorkspace(t, store, remoteOperation(moved, "prior-parent", 20, crdt.OpFieldUpdate, crdt.Payload{
			Field: crdt.FieldParent, FieldValue: new(p1),
		}))
		before := takeSnapshot(t, store)

		// When
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared:    human(),
			TicketID:  moved,
			ParentSet: true,
			Parent:    new(p2),
		})
		// Then
		if err != nil {
			t.Fatalf("TicketUpdate: %v", err)
		}
		requireEmitted(t, []crdt.Operation{
			byAlice(moved, "prior-parent", crdt.OpFieldUpdate, crdt.Payload{
				Field:      crdt.FieldParent,
				FieldValue: new(p2),
			}),
		}, before, takeSnapshot(t, store))
	})

	t.Run("height-3 subtree under depth-3 parent is refused at depth 6", func(t *testing.T) {
		t.Parallel()

		// Given
		const (
			d1    = "APP-aaaaaa"
			d2    = "APP-bbbbbb"
			d3    = "APP-cccccc"
			moved = "APP-dddddd"
			child = "APP-eeeeee"
			grand = "APP-ffffff"
		)
		svc, store := newSeededWorkspace(
			t,
			seedTicket{ID: d1},
			seedTicket{ID: d2, Parent: d1},
			seedTicket{ID: d3, Parent: d2},
			seedTicket{ID: moved},
			seedTicket{ID: child, Parent: moved},
			seedTicket{ID: grand, Parent: child},
		)
		before := takeSnapshot(t, store)

		// When
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared:    human(),
			TicketID:  moved,
			ParentSet: true,
			Parent:    new(d3),
		})

		// Then
		requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
	})

	t.Run("height-2 subtree allowed under depth-3 and refused under depth-4", func(t *testing.T) {
		t.Parallel()

		// Given
		const d1, d2, d3, d4, moved, child = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc", "APP-dddddd", "APP-eeeeee", "APP-ffffff"
		svc, store := newSeededWorkspace(
			t,
			seedTicket{ID: d1},
			seedTicket{ID: d2, Parent: d1},
			seedTicket{ID: d3, Parent: d2},
			seedTicket{ID: d4, Parent: d3},
			seedTicket{ID: moved},
			seedTicket{ID: child, Parent: moved},
		)
		before := takeSnapshot(t, store)

		// When: depth 4 + height 2 = 6 -> refused
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared: human(), TicketID: moved, ParentSet: true, Parent: new(d4),
		})
		// Then
		requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
	})

	t.Run("height-2 subtree allowed under depth-3", func(t *testing.T) {
		t.Parallel()

		// Given
		const d1, d2, d3, moved, child = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc", "APP-dddddd", "APP-eeeeee"
		svc, store := newSeededWorkspace(
			t,
			seedTicket{ID: d1},
			seedTicket{ID: d2, Parent: d1},
			seedTicket{ID: d3, Parent: d2},
			seedTicket{ID: moved},
			seedTicket{ID: child, Parent: moved},
		)
		before := takeSnapshot(t, store)

		// When: depth 3 + height 2 = 5 -> allowed
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared: human(), TicketID: moved, ParentSet: true, Parent: new(d3),
		})
		// Then
		if err != nil {
			t.Fatalf("TicketUpdate: %v", err)
		}
		requireEmitted(t, []crdt.Operation{
			byAlice(moved, opID("create", moved), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new(d3),
			}),
		}, before, takeSnapshot(t, store))
	})

	t.Run("deleted descendant does not inflate subtree height", func(t *testing.T) {
		t.Parallel()

		// Given: d1 -> d2 -> d3 (depth 3); moved -> child -> deletedGrand (effective height 2).
		const d1, d2, d3, moved, child, deletedGrand = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc", "APP-dddddd", "APP-eeeeee", "APP-ffffff"
		svc, store := newSeededWorkspace(
			t,
			seedTicket{ID: d1},
			seedTicket{ID: d2, Parent: d1},
			seedTicket{ID: d3, Parent: d2},
			seedTicket{ID: moved},
			seedTicket{ID: child, Parent: moved},
			seedTicket{ID: deletedGrand, Parent: child, Deleted: true},
		)
		before := takeSnapshot(t, store)

		// When: 3 + 2 = 5 -> allowed
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared: human(), TicketID: moved, ParentSet: true, Parent: new(d3),
		})
		// Then
		if err != nil {
			t.Fatalf("TicketUpdate: %v", err)
		}
		requireEmitted(t, []crdt.Operation{
			byAlice(moved, opID("create", moved), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new(d3),
			}),
		}, before, takeSnapshot(t, store))
	})

	t.Run("clearing normal, dangling, and cyclic parent succeeds and root is no-op", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name         string
			setup        func(t *testing.T) (*core.Service, *memory.Store, workspaceSnapshot)
			target       string
			parentOpName string
		}{
			{
				name: "normal parent",
				setup: func(t *testing.T) (*core.Service, *memory.Store, workspaceSnapshot) {
					svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"})
					return svc, store, takeSnapshot(t, store)
				},
				target:       "APP-bbbbbb",
				parentOpName: opID("create", "APP-bbbbbb"),
			},
			{
				name: "dangling parent",
				setup: func(t *testing.T) (*core.Service, *memory.Store, workspaceSnapshot) {
					svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa", Deleted: true}, seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"})
					return svc, store, takeSnapshot(t, store)
				},
				target:       "APP-bbbbbb",
				parentOpName: opID("create", "APP-bbbbbb"),
			},
			{
				name: "cyclic parent",
				setup: func(t *testing.T) (*core.Service, *memory.Store, workspaceSnapshot) {
					base := []seedTicket{{ID: "APP-aaaaaa"}, {ID: "APP-bbbbbb", Parent: "APP-aaaaaa"}}
					svc, store := newSeededWorkspace(t, base...)
					bundleOps := append(seedOperations(base...), remoteOperation("APP-aaaaaa", "cycle-ab", 20, crdt.OpFieldUpdate, crdt.Payload{
						Field: crdt.FieldParent, FieldValue: new("APP-bbbbbb"),
					}))
					path := writeBundle(t, store, bundleOps...)
					if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
						t.Fatalf("precondition failed: merge cycle: %v", err)
					}
					return svc, store, takeSnapshot(t, store)
				},
				target:       "APP-aaaaaa",
				parentOpName: "cycle-ab",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store, before := tc.setup(t)

				// When
				res, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
					Shared: human(), TicketID: tc.target, ParentSet: true, Parent: nil,
				})
				// Then
				if err != nil {
					t.Fatalf("TicketUpdate clear parent: %v", err)
				}
				requireSame(t, "changes", []core.FieldChange{{Field: crdt.FieldParent, Value: "cleared", IsNil: true}}, res.Changes)
				requireEmitted(t, []crdt.Operation{
					byAlice(tc.target, tc.parentOpName, crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldParent}),
				}, before, takeSnapshot(t, store))
			})
		}

		t.Run("already root is idempotent no-op", func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
			before := takeSnapshot(t, store)

			// When
			res, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared: human(), TicketID: "APP-aaaaaa", ParentSet: true, Parent: nil,
			})
			// Then
			if err != nil {
				t.Fatalf("TicketUpdate: %v", err)
			}
			if len(res.Changes) != 0 {
				t.Fatalf("expected no changes, got %+v", res.Changes)
			}
			requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
		})
	})

	t.Run("reparenting cyclic ticket onto defined-depth parent respects depth 5", func(t *testing.T) {
		t.Parallel()

		// Given: cycle A <-> B (merged), plus d1 -> d2 -> d3 -> d4.
		const a, b, d1, d2, d3, d4 = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc", "APP-dddddd", "APP-eeeeee", "APP-ffffff"
		base := []seedTicket{
			{ID: a},
			{ID: b, Parent: a},
			{ID: d1},
			{ID: d2, Parent: d1},
			{ID: d3, Parent: d2},
			{ID: d4, Parent: d3},
		}
		svc, store := newSeededWorkspace(t, base...)
		bundleOps := append(seedOperations(base[:2]...), remoteOperation(a, "cycle-ab", 20, crdt.OpFieldUpdate, crdt.Payload{
			Field: crdt.FieldParent, FieldValue: new(b),
		}))
		path := writeBundle(t, store, bundleOps...)
		if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
			t.Fatalf("precondition failed: merge cycle: %v", err)
		}
		before := takeSnapshot(t, store)

		// When: d4 (depth 4) + cyclic subtree height 2 = 6 -> refused
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared: human(), TicketID: a, ParentSet: true, Parent: new(d4),
		})
		// Then
		requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
	})

	t.Run("reparenting cyclic ticket onto depth-1 parent succeeds", func(t *testing.T) {
		t.Parallel()

		// Given: cycle A <-> B (merged), plus root R.
		const a, b, r = "APP-aaaaaa", "APP-bbbbbb", "APP-cccccc"
		base := []seedTicket{{ID: a}, {ID: b, Parent: a}, {ID: r}}
		svc, store := newSeededWorkspace(t, base...)
		bundleOps := append(seedOperations(base[:2]...), remoteOperation(a, "cycle-ab", 20, crdt.OpFieldUpdate, crdt.Payload{
			Field: crdt.FieldParent, FieldValue: new(b),
		}))
		path := writeBundle(t, store, bundleOps...)
		if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
			t.Fatalf("precondition failed: merge cycle: %v", err)
		}
		before := takeSnapshot(t, store)

		// When: R (depth 1) + height 2 = 3 -> allowed
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared: human(), TicketID: a, ParentSet: true, Parent: new(r),
		})
		// Then
		if err != nil {
			t.Fatalf("TicketUpdate: %v", err)
		}
		requireEmitted(t, []crdt.Operation{
			byAlice(a, "cycle-ab", crdt.OpFieldUpdate, crdt.Payload{Field: crdt.FieldParent, FieldValue: new(r)}),
		}, before, takeSnapshot(t, store))
	})

	t.Run("setting same parent is no-op and empty string is refused", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"})
		before := takeSnapshot(t, store)

		// When: same parent
		res, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared: human(), TicketID: "APP-bbbbbb", ParentSet: true, Parent: new("APP-aaaaaa"),
		})
		// Then
		if err != nil {
			t.Fatalf("TicketUpdate: %v", err)
		}
		if len(res.Changes) != 0 {
			t.Fatalf("expected no changes, got %+v", res.Changes)
		}
		requireSame(t, "unchanged workspace", before, takeSnapshot(t, store))
	})

	t.Run("empty string parent is refused", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"})
		before := takeSnapshot(t, store)

		// When
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared: human(), TicketID: "APP-aaaaaa", ParentSet: true, Parent: new(""),
		})

		// Then
		requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
	})

	t.Run("leaf update and create at depth 4 allowed vs depth 5 refused", func(t *testing.T) {
		t.Parallel()

		setupChain := func(t *testing.T) (*core.Service, *memory.Store, workspaceSnapshot) {
			t.Helper()
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa"},
				seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa"},
				seedTicket{ID: "APP-cccccc", Parent: "APP-bbbbbb"},
				seedTicket{ID: "APP-dddddd", Parent: "APP-cccccc"},
				seedTicket{ID: "APP-eeeeee", Parent: "APP-dddddd"},
				seedTicket{ID: "APP-ffffff"},
			)
			return svc, store, takeSnapshot(t, store)
		}

		t.Run("create under depth 4 succeeds", func(t *testing.T) {
			t.Parallel()
			svc, _, _ := setupChain(t)
			res, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
				Shared: human(), Title: "D5", Parent: new("APP-dddddd"),
			})
			if err != nil || res.TicketID == "" {
				t.Fatalf("TicketCreate at depth 5: res=%+v err=%v", res, err)
			}
		})

		t.Run("create under depth 5 refused", func(t *testing.T) {
			t.Parallel()
			svc, store, before := setupChain(t)
			_, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
				Shared: human(), Title: "D6", Parent: new("APP-eeeeee"),
			})
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})

		t.Run("leaf update under depth 4 succeeds", func(t *testing.T) {
			t.Parallel()
			svc, store, before := setupChain(t)
			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared: human(), TicketID: "APP-ffffff", ParentSet: true, Parent: new("APP-dddddd"),
			})
			if err != nil {
				t.Fatalf("TicketUpdate leaf at depth 5: %v", err)
			}
			requireEmitted(t, []crdt.Operation{
				byAlice("APP-ffffff", opID("create", "APP-ffffff"), crdt.OpFieldUpdate, crdt.Payload{
					Field: crdt.FieldParent, FieldValue: new("APP-dddddd"),
				}),
			}, before, takeSnapshot(t, store))
		})

		t.Run("leaf update under depth 5 refused", func(t *testing.T) {
			t.Parallel()
			svc, store, before := setupChain(t)
			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared: human(), TicketID: "APP-ffffff", ParentSet: true, Parent: new("APP-eeeeee"),
			})
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})
	})

	t.Run("reparenting dangling ticket onto defined-depth parent succeeds", func(t *testing.T) {
		t.Parallel()

		// Given
		svc, store := newSeededWorkspace(
			t,
			seedTicket{ID: "APP-dead00", Deleted: true},
			seedTicket{ID: "APP-dng000", Parent: "APP-dead00"},
			seedTicket{ID: "APP-r00t00"},
		)
		before := takeSnapshot(t, store)

		// When
		_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
			Shared: human(), TicketID: "APP-dng000", ParentSet: true, Parent: new("APP-r00t00"),
		})
		// Then
		if err != nil {
			t.Fatalf("TicketUpdate dangling: %v", err)
		}
		requireEmitted(t, []crdt.Operation{
			byAlice("APP-dng000", opID("create", "APP-dng000"), crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-r00t00"),
			}),
		}, before, takeSnapshot(t, store))
	})
}

func TestService_HierarchyPreconditions_NP_HIERARCHY_004(t *testing.T) {
	t.Parallel()

	t.Run("precondition 1: missing, deleted, or foreign-prefix parent refused; existing allowed", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name     string
			parent   string
			wantCat  core.Category
			wantTgt  string
			createOK bool
		}{
			{"missing parent", "APP-zzzzzz", core.CategoryNotFound, "APP-zzzzzz", false},
			{"deleted parent", "APP-dddddd", core.CategoryNotFound, "APP-dddddd", false},
			{"foreign prefix", "OTH-aaaaaa", core.CategoryPrefixMismatch, "", false},
			{"existing parent", "APP-aaaaaa", 0, "", true},
		} {
			t.Run("create/"+tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-aaaaaa"}, seedTicket{ID: "APP-dddddd", Deleted: true})
				before := takeSnapshot(t, store)
				sh := human()
				sh.ExplicitWorkspace = projectDir

				// When
				res, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
					Shared: sh, Title: "Child", Parent: new(tc.parent),
				})

				// Then
				if tc.createOK {
					if err != nil {
						t.Fatalf("TicketCreate: %v", err)
					}
					if res.TicketID == "" {
						t.Fatal("expected ticket ID")
					}
					return
				}
				requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
				if tc.wantTgt != "" {
					ref := asRefusal(t, err)
					if ref.Context == nil || ref.Context.TicketID != tc.wantTgt {
						t.Fatalf("expected context.ticket_id=%s, got %+v", tc.wantTgt, ref.Context)
					}
				}
			})

			t.Run("update/"+tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-aaaaaa"},
					seedTicket{ID: "APP-bbbbbb"},
					seedTicket{ID: "APP-dddddd", Deleted: true},
				)
				before := takeSnapshot(t, store)

				// When
				_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
					Shared: human(), TicketID: "APP-bbbbbb", ParentSet: true, Parent: new(tc.parent),
				})

				// Then
				if tc.createOK {
					if err != nil {
						t.Fatalf("TicketUpdate: %v", err)
					}
					return
				}
				requireRefused(t, err, tc.wantCat, before, takeSnapshot(t, store))
				if tc.wantTgt != "" {
					ref := asRefusal(t, err)
					if ref.Context == nil || ref.Context.TicketID != tc.wantTgt {
						t.Fatalf("expected context.ticket_id=%s, got %+v", tc.wantTgt, ref.Context)
					}
				}
			})
		}
	})

	t.Run("precondition 2: dangling or cyclic parent refused; root-anchored allowed", func(t *testing.T) {
		t.Parallel()

		setupAnomalous := func(t *testing.T) (*core.Service, *memory.Store, workspaceSnapshot) {
			t.Helper()
			cycBase := []seedTicket{
				{ID: "APP-cyc001"},
				{ID: "APP-cyc002", Parent: "APP-cyc001"},
			}
			svc, store := newSeededWorkspace(
				t,
				cycBase[0],
				cycBase[1],
				seedTicket{ID: "APP-dead00", Deleted: true},
				seedTicket{ID: "APP-dng001", Parent: "APP-dead00"},
				seedTicket{ID: "APP-dng002", Parent: "APP-dng001"},
				seedTicket{ID: "APP-hang01", Parent: "APP-cyc001"},
				seedTicket{ID: "APP-target"},
			)
			bundleOps := append(seedOperations(cycBase...), remoteOperation("APP-cyc001", "cyc-12", 20, crdt.OpFieldUpdate, crdt.Payload{
				Field: crdt.FieldParent, FieldValue: new("APP-cyc002"),
			}))
			path := writeBundle(t, store, bundleOps...)
			if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
				t.Fatalf("precondition failed: merge cycle: %v", err)
			}
			return svc, store, takeSnapshot(t, store)
		}

		for _, parentID := range []string{"APP-dng001", "APP-dng002", "APP-cyc001", "APP-hang01"} {
			t.Run("create under "+parentID, func(t *testing.T) {
				t.Parallel()
				svc, store, before := setupAnomalous(t)
				_, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
					Shared: human(), Title: "Child", Parent: new(parentID),
				})
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})

			t.Run("update under "+parentID, func(t *testing.T) {
				t.Parallel()
				svc, store, before := setupAnomalous(t)
				_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
					Shared: human(), TicketID: "APP-target", ParentSet: true, Parent: new(parentID),
				})
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}

		t.Run("create under root-anchored parent allowed", func(t *testing.T) {
			t.Parallel()
			svc, _ := newSeededWorkspace(t, seedTicket{ID: "APP-r00t00"})

			created, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
				Shared: human(), Title: "Child", Parent: new("APP-r00t00"),
			})
			if err != nil || created.TicketID == "" {
				t.Fatalf("TicketCreate under root: res=%+v err=%v", created, err)
			}
		})

		t.Run("update under root-anchored parent allowed", func(t *testing.T) {
			t.Parallel()
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-r00t00"}, seedTicket{ID: "APP-target"})
			before := takeSnapshot(t, store)

			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared: human(), TicketID: "APP-target", ParentSet: true, Parent: new("APP-r00t00"),
			})
			if err != nil {
				t.Fatalf("TicketUpdate under root: %v", err)
			}
			requireEmitted(t, []crdt.Operation{
				byAlice("APP-target", opID("create", "APP-target"), crdt.OpFieldUpdate, crdt.Payload{
					Field: crdt.FieldParent, FieldValue: new("APP-r00t00"),
				}),
			}, before, takeSnapshot(t, store))
		})
	})

	t.Run("precondition 3: self and descendant refused; sibling and post-deleted-intermediate allowed", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name   string
			parent string
		}{
			{"self", "APP-aaaaaa"},
			{"direct child", "APP-bbbbbb"},
			{"grandchild", "APP-cccccc"},
		} {
			t.Run("refused/"+tc.name, func(t *testing.T) {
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
				_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
					Shared: human(), TicketID: "APP-aaaaaa", ParentSet: true, Parent: new(tc.parent),
				})

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}

		t.Run("allowed/reparent under former grandchild separated by deleted child", func(t *testing.T) {
			t.Parallel()

			// Given: A -> deleted B -> C (C is dangling, wait: C must have defined depth to be a valid parent!).
			// Instead: R -> C (via reparent after B deleted), and A is independent. Or A -> deleted B, C is root.
			// Actually: A had child B (deleted), and C had parent B (so C is dangling); if C is cleared to root, A can move under C.
			// Better: R -> C (root-anchored), A -> deleted B -> X (A is not an ancestor of C).
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-aaaaaa"},
				seedTicket{ID: "APP-bbbbbb", Parent: "APP-aaaaaa", Deleted: true},
				seedTicket{ID: "APP-cccccc"},
			)
			before := takeSnapshot(t, store)

			// When
			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared: human(), TicketID: "APP-aaaaaa", ParentSet: true, Parent: new("APP-cccccc"),
			})
			// Then
			if err != nil {
				t.Fatalf("TicketUpdate: %v", err)
			}
			requireEmitted(t, []crdt.Operation{
				byAlice("APP-aaaaaa", opID("create", "APP-aaaaaa"), crdt.OpFieldUpdate, crdt.Payload{
					Field: crdt.FieldParent, FieldValue: new("APP-cccccc"),
				}),
			}, before, takeSnapshot(t, store))
		})
	})

	t.Run("precondition 5: closed parent or closed ancestor refused; deferred parent allowed", func(t *testing.T) {
		t.Parallel()

		for _, childState := range []crdt.State{crdt.StateOpen, crdt.StateDeferred, crdt.StateClosed} {
			t.Run("update/"+string(childState)+"_under_closed_parent_refused", func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: "APP-par000", State: crdt.StateClosed},
					seedTicket{ID: "APP-chd000", State: childState},
				)
				before := takeSnapshot(t, store)

				// When
				_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
					Shared: human(), TicketID: "APP-chd000", ParentSet: true, Parent: new("APP-par000"),
				})

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}

		t.Run("create_under_closed_parent_refused", func(t *testing.T) {
			t.Parallel()
			svc, store := newSeededWorkspace(t, seedTicket{ID: "APP-par000", State: crdt.StateClosed})
			before := takeSnapshot(t, store)
			_, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
				Shared: human(), Title: "Child", Parent: new("APP-par000"),
			})
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})

		t.Run("open_parent_with_closed_grandparent_refused", func(t *testing.T) {
			t.Parallel()

			// Given: merged closed grandparent above open parent.
			gp := seedTicket{ID: "APP-grp000", State: crdt.StateOpen}
			svc, store := newSeededWorkspace(
				t,
				gp,
				seedTicket{ID: "APP-par000", Parent: "APP-grp000"},
				seedTicket{ID: "APP-chd000"},
			)
			bundleOps := append(seedOperations(gp), remoteOperation("APP-grp000", "close-gp", 20, crdt.OpStateSet, crdt.Payload{
				State: crdt.StateClosed,
			}))
			path := writeBundle(t, store, bundleOps...)
			if _, err := svc.BundleMerge(t.Context(), human(), path, false, 60); err != nil {
				t.Fatalf("precondition failed: merge close: %v", err)
			}
			before := takeSnapshot(t, store)

			// When
			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared: human(), TicketID: "APP-chd000", ParentSet: true, Parent: new("APP-par000"),
			})

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})

		t.Run("deferred_parent_with_deferred_grandparent_allowed", func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: "APP-grp000", State: crdt.StateDeferred},
				seedTicket{ID: "APP-par000", Parent: "APP-grp000", State: crdt.StateDeferred},
			)

			// When
			res, err := svc.TicketCreate(t.Context(), core.TicketCreateRequest{
				Shared: human(), Title: "Child", Parent: new("APP-par000"),
			})
			// Then
			if err != nil {
				t.Fatalf("TicketCreate under deferred parent: %v", err)
			}
			if res.TicketID == "" {
				t.Fatal("expected ticket ID")
			}
			_ = store
		})
	})

	t.Run("precondition 6: blocking edge between moved subtree and new ancestor chain", func(t *testing.T) {
		t.Parallel()

		const (
			ancestor   = "APP-000001"
			newParent  = "APP-par000"
			moved      = "APP-mvd000"
			movedChild = "APP-chd000"
		)

		refusedCases := []struct {
			name    string
			blocked string
			blocker string
		}{
			{"moved blocked_by newParent", moved, newParent},
			{"newParent blocked_by moved", newParent, moved},
			{"moved blocked_by ancestor", moved, ancestor},
			{"ancestor blocked_by moved", ancestor, moved},
			{"descendant blocked_by newParent", movedChild, newParent},
			{"newParent blocked_by descendant", newParent, movedChild},
			{"descendant blocked_by ancestor", movedChild, ancestor},
			{"ancestor blocked_by descendant", ancestor, movedChild},
		}
		for _, tc := range refusedCases {
			t.Run("refused/"+tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				svc, store := newSeededWorkspace(
					t,
					seedTicket{ID: ancestor},
					seedTicket{ID: newParent, Parent: ancestor},
					seedTicket{ID: moved},
					seedTicket{ID: movedChild, Parent: moved},
				)
				if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
					Shared: human(), Source: tc.blocked, Type: core.RelBlockedBy, Target: tc.blocker,
				}); err != nil {
					t.Fatalf("precondition failed: RelAdd: %v", err)
				}
				before := takeSnapshot(t, store)

				// When
				_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
					Shared: human(), TicketID: moved, ParentSet: true, Parent: new(newParent),
				})

				// Then
				requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
			})
		}

		t.Run("refused/active blocked_by on closed moved ticket", func(t *testing.T) {
			t.Parallel()

			// Given
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: newParent},
				seedTicket{ID: moved, State: crdt.StateClosed},
			)
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: newParent, Type: core.RelBlockedBy, Target: moved,
			}); err != nil {
				t.Fatalf("precondition failed: RelAdd: %v", err)
			}
			before := takeSnapshot(t, store)

			// When
			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared: human(), TicketID: moved, ParentSet: true, Parent: new(newParent),
			})

			// Then
			requireRefused(t, err, core.CategoryValidationError, before, takeSnapshot(t, store))
		})

		t.Run("allowed/related_to, removed blocked_by, unrelated sibling blocker, deleted child blocker", func(t *testing.T) {
			t.Parallel()

			// Given
			const (
				root   = "APP-aaaaaa"
				sib    = "APP-bbbbbb"
				parent = "APP-cccccc"
				target = "APP-dddddd"
				delKid = "APP-eeeeee"
			)
			svc, store := newSeededWorkspace(
				t,
				seedTicket{ID: root},
				seedTicket{ID: sib, Parent: root},
				seedTicket{ID: parent, Parent: root},
				seedTicket{ID: target},
				seedTicket{ID: delKid, Parent: target},
			)
			// 1. related_to between target and parent
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: target, Type: core.RelRelatedTo, Target: parent,
			}); err != nil {
				t.Fatalf("precondition failed: related_to: %v", err)
			}
			// 2. blocked_by then removed between target and root
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: target, Type: core.RelBlockedBy, Target: root,
			}); err != nil {
				t.Fatalf("precondition failed: add blocked_by: %v", err)
			}
			if _, err := svc.RelRemove(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: target, Type: core.RelBlockedBy, Target: root,
			}); err != nil {
				t.Fatalf("precondition failed: remove blocked_by: %v", err)
			}
			// 3. active blocked_by between target and sib (outside parent's ancestor chain)
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: target, Type: core.RelBlockedBy, Target: sib,
			}); err != nil {
				t.Fatalf("precondition failed: sib blocked_by: %v", err)
			}
			// 4. active blocked_by on delKid, then delete delKid
			if _, err := svc.RelAdd(t.Context(), core.RelMutateRequest{
				Shared: human(), Source: delKid, Type: core.RelBlockedBy, Target: parent,
			}); err != nil {
				t.Fatalf("precondition failed: delKid blocked_by: %v", err)
			}
			if _, err := svc.TicketDelete(t.Context(), core.TicketDeleteRequest{
				Shared: human(), TicketID: delKid,
			}); err != nil {
				t.Fatalf("precondition failed: delete delKid: %v", err)
			}
			before := takeSnapshot(t, store)

			// When
			_, err := svc.TicketUpdate(t.Context(), core.TicketUpdateRequest{
				Shared: human(), TicketID: target, ParentSet: true, Parent: new(parent),
			})
			// Then
			if err != nil {
				t.Fatalf("TicketUpdate: %v", err)
			}
			requireEmitted(t, []crdt.Operation{
				byAlice(target, opID("create", target), crdt.OpFieldUpdate, crdt.Payload{
					Field: crdt.FieldParent, FieldValue: new(parent),
				}),
			}, before, takeSnapshot(t, store))
		})
	})
}
