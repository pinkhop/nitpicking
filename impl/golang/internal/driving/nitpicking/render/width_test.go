package render

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestTruncate_FitsAndAppendsEllipsis(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		input     string
		maxCells  int
		want      string
		wantTrunc bool
	}{
		{
			name:      "fits exactly without truncation",
			input:     "NITPICKING-7k2m9",
			maxCells:  16,
			want:      "NITPICKING-7k2m9",
			wantTrunc: false,
		},
		{
			name:      "truncates long title cleanly with single ellipsis",
			input:     "Rotate signing keys without dropping sessions",
			maxCells:  20,
			want:      "Rotate signing keys…",
			wantTrunc: true,
		},
		{
			name:      "handles wide emoji runes",
			input:     "Fix 🚀 rocket launch",
			maxCells:  8,
			want:      "Fix 🚀 …",
			wantTrunc: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given: tc.input, tc.maxCells
			// When:
			got, trunc := Truncate(tc.input, tc.maxCells)

			// Then:
			if trunc != tc.wantTrunc {
				t.Fatalf("trunc=%v; want %v (got=%q)", trunc, tc.wantTrunc, got)
			}
			if got != tc.want {
				t.Errorf("got=%q; want %q", got, tc.want)
			}
			if DisplayWidth(got) > tc.maxCells {
				t.Errorf("DisplayWidth(%q)=%d > maxCells=%d", got, DisplayWidth(got), tc.maxCells)
			}
		})
	}
}

func TestWriteTSVRow_ReplacesEmbeddedTabsAndNewlines(t *testing.T) {
	t.Parallel()

	// Given:
	var buf bytes.Buffer

	// When:
	err := WriteTSVRow(&buf, "APP-a1b2c", "P1", "Title with\ttab\nand newline")
	// Then:
	if err != nil {
		t.Fatalf("WriteTSVRow: %v", err)
	}
	want := "APP-a1b2c\tP1\tTitle with tab and newline\n"
	if diff := cmp.Diff(want, buf.String()); diff != "" {
		t.Errorf("TSV mismatch (-want +got):\n%s", diff)
	}
}

func TestRenderOrientation_Fits80ColsAndListsAll12Commands(t *testing.T) {
	t.Parallel()

	// Given:
	var buf bytes.Buffer

	// When:
	err := RenderOrientation(&buf)
	// Then:
	if err != nil {
		t.Fatalf("RenderOrientation: %v", err)
	}
	out := buf.String()
	for _, cmd := range []string{
		"ready", "ticket", "state", "claim", "query", "rel",
		"label", "comment", "workspace", "bundle", "author", "version",
	} {
		if !strings.Contains(out, cmd) {
			t.Errorf("orientation missing command %q", cmd)
		}
	}
	for _, flag := range []string{
		"--workspace", "NP_WORKSPACE", "--prefix", "NP_PREFIX", "--author", "NP_AUTHOR", "--help",
	} {
		if !strings.Contains(out, flag) {
			t.Errorf("orientation missing %q", flag)
		}
	}
	for line := range strings.Lines(out) {
		trimmed := strings.TrimRight(line, "\n")
		if DisplayWidth(trimmed) > 80 {
			t.Errorf("line exceeds 80 columns (%d): %q", DisplayWidth(trimmed), trimmed)
		}
	}
}

func TestRenderVersion_AlignsLabelsWithAndWithoutANSI(t *testing.T) {
	t.Parallel()

	// Given:
	var plain, colored bytes.Buffer
	info := VersionInfo{
		Version:             "0.8.0",
		CoreContractVersion: "0.8.0",
		BundleVersion:       1,
		OS:                  "linux",
		Arch:                "arm64",
		GoVersion:           "go1.27.4",
		VCSRevision:         "abcdef1234567890",
		VCSTime:             "2026-12-07T00:00:00Z",
		VCSModified:         new(false),
	}

	// When:
	errPlain := RenderVersion(&plain, Config{StdoutIsTTY: true, NoColor: "1"}, info)
	errColored := RenderVersion(&colored, Config{StdoutIsTTY: true}, info)

	// Then:
	if errPlain != nil || errColored != nil {
		t.Fatalf("RenderVersion errors: plain=%v colored=%v", errPlain, errColored)
	}
	if strings.Contains(plain.String(), "\x1b[") {
		t.Errorf("plain output contained ANSI escape: %q", plain.String())
	}
	if !strings.Contains(plain.String(), "core:        0.8.0") {
		t.Errorf("expected 13-char aligned core label in:\n%s", plain.String())
	}
	if !strings.Contains(colored.String(), "\x1b[") {
		t.Errorf("expected ANSI escapes in colored output")
	}
	if !strings.Contains(colored.String(), "\x1b[0m        0.8.0") {
		t.Errorf("expected 13-char padding outside ANSI dim sequence in:\n%q", colored.String())
	}
	_ = time.UTC
}

func TestVisibleDisplayWidth_IgnoresANSIEscapes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		input string
		want  int
	}{
		{
			name:  "plain ASCII and wide runes match DisplayWidth",
			input: "  │ 🚀 hello",
			want:  12,
		},
		{
			name:  "16-color SGR dim rail prefix",
			input: "\x1b[2m│\x1b[0m  ",
			want:  3,
		},
		{
			name:  "256-color SGR rail prefix",
			input: "\x1b[38;5;244m│\x1b[0m   ",
			want:  4,
		},
		{
			name:  "bare reset sequence",
			input: "\x1b[m",
			want:  0,
		},
		{
			name:  "unterminated escape sequence does not hang or panic",
			input: "ab\x1b[12",
			want:  2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Given: tc.input

			// When:
			got := VisibleDisplayWidth(tc.input)

			// Then:
			if got != tc.want {
				t.Errorf("VisibleDisplayWidth(%q) = %d; want %d", tc.input, got, tc.want)
			}
		})
	}
}
