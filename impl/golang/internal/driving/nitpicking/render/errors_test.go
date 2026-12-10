package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestRenderError_AllExitCodesAndContextFields(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		detail ErrorDetail
		want   string
	}{
		{
			name: "exit 1 storage_error",
			detail: ErrorDetail{
				Category: "storage_error",
				Detail:   "database is locked",
				ExitCode: 1,
			},
			want: "error[storage_error]: database is locked\n  Exit code: 1\n",
		},
		{
			name: "exit 2 validation_error with hint",
			detail: ErrorDetail{
				Category: "validation_error",
				Detail:   "cannot delete parent ticket AUTH-4c5d6 without --children",
				ExitCode: 2,
				Hint:     "Specify --children delete, --children detach, or --children dangling.",
			},
			want: "error[validation_error]: cannot delete parent ticket AUTH-4c5d6 without --children\n" +
				"  Exit code: 2\n" +
				"  Hint: Specify --children delete, --children detach, or --children dangling.\n",
		},
		{
			name: "exit 3 not_found",
			detail: ErrorDetail{
				Category: "not_found",
				Detail:   "ticket AUTH-00000 does not exist or has been deleted",
				ExitCode: 3,
			},
			want: "error[not_found]: ticket AUTH-00000 does not exist or has been deleted\n  Exit code: 3\n",
		},
		{
			name: "exit 4 claim_conflict with unsorted ticket IDs gets sorted",
			detail: ErrorDetail{
				Category:  "claim_conflict",
				Detail:    "cannot close-completed while matched tickets are claimed",
				ExitCode:  4,
				TicketIDs: []string{"AUTH-9p1q2", "AUTH-4c5d6"},
				Hint:      "Pass --on-claimed skip or break claims with nitpicking claim break.",
			},
			want: "error[claim_conflict]: cannot close-completed while matched tickets are claimed\n" +
				"  Conflicting tickets: AUTH-4c5d6, AUTH-9p1q2\n" +
				"  Exit code: 4\n" +
				"  Hint: Pass --on-claimed skip or break claims with nitpicking claim break.\n",
		},
		{
			name: "exit 5 prefix_mismatch with expected and actual",
			detail: ErrorDetail{
				Category:       "prefix_mismatch",
				Detail:         "bundle prefix does not match workspace prefix",
				ExitCode:       5,
				ExpectedPrefix: "AUTH",
				ActualPrefix:   "BILL",
			},
			want: "error[prefix_mismatch]: bundle prefix does not match workspace prefix\n" +
				"  Expected prefix: AUTH\n" +
				"  Actual prefix:   BILL\n" +
				"  Exit code: 5\n",
		},
		{
			name: "exit 6 no_ready_ticket",
			detail: ErrorDetail{
				Category: "no_ready_ticket",
				Detail:   "no ready leaf ticket matched the supplied filters",
				ExitCode: 6,
				Hint:     "Run nitpicking query blocked to inspect blocked open tickets.",
			},
			want: "error[no_ready_ticket]: no ready leaf ticket matched the supplied filters\n" +
				"  Exit code: 6\n" +
				"  Hint: Run nitpicking query blocked to inspect blocked open tickets.\n",
		},
		{
			name: "exit 7 already_exists",
			detail: ErrorDetail{
				Category: "already_exists",
				Detail:   "output file backup.npb already exists",
				ExitCode: 7,
				Hint:     "Pass --overwrite to replace the existing file atomically.",
			},
			want: "error[already_exists]: output file backup.npb already exists\n" +
				"  Exit code: 7\n" +
				"  Hint: Pass --overwrite to replace the existing file atomically.\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given:
			var buf bytes.Buffer
			cfg := Config{StderrIsTTY: true, NoColor: "1"}

			// When:
			err := RenderError(&buf, cfg, tc.detail)
			// Then:
			if err != nil {
				t.Fatalf("RenderError: %v", err)
			}
			if strings.Contains(buf.String(), "\x1b[") {
				t.Errorf("unexpected ANSI escape with NO_COLOR: %q", buf.String())
			}
			if diff := cmp.Diff(tc.want, buf.String()); diff != "" {
				t.Errorf("rendered error mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
