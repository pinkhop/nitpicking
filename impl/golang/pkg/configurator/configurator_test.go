package configurator_test

import (
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/pkg/configurator"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

var _ configurator.BundleSource = (*configurator.Workspace)(nil)

func TestNew_ValidatesSettingsAndAssemblesMemoryBackend(t *testing.T) {
	t.Parallel()

	t.Run("rejects invalid backend combinations", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name     string
			settings configurator.Settings
		}{
			{name: "unknown persistence backend", settings: configurator.Settings{Persistence: "unknown"}},
			{name: "memory persistence with bbolt search", settings: configurator.Settings{Persistence: configurator.BackendMemory, Search: configurator.SearchBBolt}},
			{name: "bbolt persistence with unknown search", settings: configurator.Settings{Persistence: configurator.BackendBBolt, Search: "unknown"}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				settings := tc.settings

				// When
				_, err := configurator.New(settings)

				// Then
				if !nitpicking.HasCategory(err, nitpicking.ErrCategoryValidation) {
					t.Fatalf("New(%+v) error = %v, want validation_error", settings, err)
				}
			})
		}
	})

	t.Run("assembles memory backend with custom clock and executes workflow", func(t *testing.T) {
		t.Parallel()

		// Given
		fixedNow := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		app, err := configurator.New(configurator.Settings{
			Persistence: configurator.BackendMemory,
			Search:      configurator.SearchMemory,
			Clock:       func() time.Time { return fixedNow },
		})
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init() failed: %v", err)
		}
		ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open() failed: %v", err)
		}
		defer func() {
			// Best-effort close in test cleanup.
			_ = ws.Close()
		}()

		// When
		created, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Configured ticket",
			Author: "alice",
		})
		// Then
		if err != nil {
			t.Fatalf("CreateTicket() failed: %v", err)
		}
		if !created.Ticket.CreatedAt.Equal(fixedNow) {
			t.Fatalf("CreatedAt = %v, want %v", created.Ticket.CreatedAt, fixedNow)
		}
	})

	t.Run("Reset through configurator wrapper clears tickets and rotates replica_id", func(t *testing.T) {
		t.Parallel()

		// Given
		app, err := configurator.New(configurator.Settings{
			Persistence: configurator.BackendMemory,
			Search:      configurator.SearchMemory,
		})
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		if err := app.Init(t.Context(), "/", "APP"); err != nil {
			t.Fatalf("Init() failed: %v", err)
		}
		ws, err := app.Open(t.Context(), "/", nitpicking.OpenOptions{})
		if err != nil {
			t.Fatalf("Open() failed: %v", err)
		}
		defer func() {
			_ = ws.Close()
		}()
		infoBefore, err := ws.WorkspaceInfo(t.Context())
		if err != nil {
			t.Fatalf("WorkspaceInfo() failed: %v", err)
		}
		if _, err := ws.CreateTicket(t.Context(), nitpicking.CreateTicketInput{
			Title:  "Before reset",
			Author: "alice",
		}); err != nil {
			t.Fatalf("CreateTicket() failed: %v", err)
		}

		// When
		errReset := ws.Reset(t.Context())
		infoAfter, errInfo := ws.WorkspaceInfo(t.Context())
		ticketsAfter, errList := ws.ListTickets(t.Context(), nitpicking.ListTicketsFilter{})

		// Then
		if errReset != nil {
			t.Fatalf("Reset() failed: %v", errReset)
		}
		if errInfo != nil || infoAfter.ReplicaID == infoBefore.ReplicaID || infoAfter.Prefix != "APP" {
			t.Fatalf("WorkspaceInfo after reset = (%+v, %v), before=%q", infoAfter, errInfo, infoBefore.ReplicaID)
		}
		if errList != nil || len(ticketsAfter) != 0 {
			t.Fatalf("ListTickets after reset = (%v, %v), want empty", ticketsAfter, errList)
		}
	})
}
