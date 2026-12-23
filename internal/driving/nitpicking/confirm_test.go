package nitpicking

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

type fixedRNG struct {
	data []byte
	err  error
}

func (f fixedRNG) Read(p []byte) error {
	if f.err != nil {
		return f.err
	}
	for i := range p {
		p[i] = f.data[i%len(f.data)]
	}
	return nil
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

type failingTTYWriter struct{ err error }

func (f failingTTYWriter) Write([]byte) (int, error) { return 0, f.err }

func TestGenerateChallengeCode_ProducesCrockfordBase32(t *testing.T) {
	t.Parallel()

	// Given: raw bytes mapping to 1, 17 ('h'), 18 ('j'), 21 ('n')
	// Alphabet: "0123456789abcdefghjkmnpqrstvwxyz"
	rng := fixedRNG{data: []byte{1, 17, 18, 21 + 32}}

	// When
	display, canonical, err := generateChallengeCode(rng)
	// Then
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if display != "1HJN" {
		t.Fatalf("display = %q, want %q", display, "1HJN")
	}
	if canonical != "1hjn" {
		t.Fatalf("canonical = %q, want %q", canonical, "1hjn")
	}
	for i := range len(canonical) {
		if !crdt.IsCrockfordBase32Char(canonical[i]) {
			t.Fatalf("canonical[%d] = %q is not a Crockford Base32 character", i, canonical[i])
		}
	}
}

func TestGenerateChallengeCode_PropagatesRNGError(t *testing.T) {
	t.Parallel()

	// Given
	sentinel := errors.New("entropy unavailable")
	rng := fixedRNG{err: sentinel}

	// When
	_, _, err := generateChallengeCode(rng)

	// Then
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	ce, ok := errors.AsType[*core.Error](err)
	if !ok || ce.Category != core.CategoryStorageError {
		t.Fatalf("expected storage_error, got %T (%v)", err, err)
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected wrapped sentinel error, got %v", err)
	}
}

func TestMatchesChallengeCode_PermissiveNormalizationAndRejection(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		canonical string
		input     string
		want      bool
	}{
		{name: "exact lowercase", canonical: "10ab", input: "10ab", want: true},
		{name: "uppercase", canonical: "10ab", input: "10AB", want: true},
		{name: "mixed case", canonical: "10ab", input: "10aB", want: true},
		{name: "uppercase I and O substitutions", canonical: "10ab", input: "IOAB", want: true},
		{name: "lowercase i l o substitutions", canonical: "110a", input: "iloa", want: true},
		{name: "uppercase L substitution", canonical: "10ab", input: "LOAB", want: true},
		{name: "surrounding whitespace and CRLF", canonical: "10ab", input: "  \t10AB\t \r\n", want: true},
		{name: "wrong character", canonical: "10ab", input: "10ac", want: false},
		{name: "rejects hyphen", canonical: "10ab", input: "10-ab", want: false},
		{name: "rejects U", canonical: "10ab", input: "10au", want: false},
		{name: "rejects uppercase U", canonical: "10ab", input: "10AU", want: false},
		{name: "rejects internal space", canonical: "10ab", input: "10 ab", want: false},
		{name: "rejects too short", canonical: "10ab", input: "10a", want: false},
		{name: "rejects too long", canonical: "10ab", input: "10ab0", want: false},
		{name: "rejects empty", canonical: "10ab", input: "", want: false},
		{name: "rejects punctuation", canonical: "10ab", input: "10_b", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When
			got := matchesChallengeCode(tc.input, tc.canonical)

			// Then
			if got != tc.want {
				t.Fatalf("matchesChallengeCode(%q, %q) = %v, want %v", tc.input, tc.canonical, got, tc.want)
			}
		})
	}
}

func TestConfirmAction_TerminalHandling(t *testing.T) {
	t.Parallel()

	// fixedRNG{1, 17, 18, 21} -> display "1HJN", canonical "1hjn"
	rng := fixedRNG{data: []byte{1, 17, 18, 21}}
	plainTheme := ui.NewTheme(false)

	t.Run("accepts permissively matched code and displays plain prompt with trailing blank line", func(t *testing.T) {
		t.Parallel()

		// Given
		var out bytes.Buffer
		closed := false
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return strings.NewReader("lhjn\r\n"), &out, func() error {
				closed = true
				return nil
			}, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "workspace reset")
		// Then
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
		if !closed {
			t.Fatal("expected controlling terminal close function to be called")
		}
		wantPrompt := "Privileged operation — interactive confirmation required.\n" +
			"Confirm workspace reset\n" +
			"Type 1HJN to confirm (or press Enter / Ctrl-C to abort): \n"
		if out.String() != wantPrompt {
			t.Fatalf("prompt = %q, want %q", out.String(), wantPrompt)
		}
	})

	t.Run("styles lead line and code with YellowBold when color is enabled", func(t *testing.T) {
		t.Parallel()

		// Given
		var out bytes.Buffer
		colorTheme := ui.NewTheme(true)
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return strings.NewReader("1HJN\n"), &out, func() error { return nil }, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, colorTheme, "claim break AUTH-4c5d6e")
		// Then
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
		got := out.String()
		wantHeader := colorTheme.S(colorTheme.YellowBold, "Privileged operation — interactive confirmation required.")
		wantCode := colorTheme.S(colorTheme.YellowBold, "1HJN")
		if !strings.Contains(got, wantHeader) {
			t.Fatalf("expected yellow-bold header %q in %q", wantHeader, got)
		}
		if !strings.Contains(got, "Type "+wantCode+" to confirm") {
			t.Fatalf("expected yellow-bold code %q in %q", wantCode, got)
		}
		if !strings.HasSuffix(got, ": \n") {
			t.Fatalf("expected trailing blank-line newline after prompt, got %q", got)
		}
	})

	t.Run("rejects when no controlling terminal is attached", func(t *testing.T) {
		t.Parallel()

		// Given
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return nil, nil, nil, noControllingTerminalError("no tty")
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "workspace init APP")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_requires_tty" {
			t.Fatalf("expected validation_error confirmation_requires_tty, got %v", err)
		}
	})

	t.Run("rejects non-matching code", func(t *testing.T) {
		t.Parallel()

		// Given
		var out bytes.Buffer
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return strings.NewReader("ZZZZ\n"), &out, func() error { return nil }, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "claim break APP-aaaaaa")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_mismatch" {
			t.Fatalf("expected validation_error confirmation_mismatch, got %v", err)
		}
		if !strings.HasSuffix(out.String(), ": \n") {
			t.Fatalf("expected trailing blank-line newline after mismatch, got %q", out.String())
		}
	})

	t.Run("aborts on empty input", func(t *testing.T) {
		t.Parallel()

		// Given
		var out bytes.Buffer
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return strings.NewReader("   \n"), &out, func() error { return nil }, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "workspace reset")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_aborted" {
			t.Fatalf("expected validation_error confirmation_aborted, got %v", err)
		}
	})

	t.Run("aborts on immediate EOF and emits double newline for blank-line separation", func(t *testing.T) {
		t.Parallel()

		// Given
		var out bytes.Buffer
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return strings.NewReader(""), &out, func() error { return nil }, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "workspace reset")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_aborted" {
			t.Fatalf("expected validation_error confirmation_aborted, got %v", err)
		}
		if !strings.HasSuffix(out.String(), ": \n\n") {
			t.Fatalf("expected double newline on EOF without Enter, got %q", out.String())
		}
	})

	t.Run("aborts on EOF without newline even when text matches", func(t *testing.T) {
		t.Parallel()

		// Given
		var out bytes.Buffer
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return strings.NewReader("1HJN"), &out, func() error { return nil }, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "workspace reset")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_aborted" {
			t.Fatalf("expected validation_error confirmation_aborted, got %v", err)
		}
	})

	t.Run("reports mismatch instead of EOF when input exceeds max length without newline", func(t *testing.T) {
		t.Parallel()

		// Given
		var out bytes.Buffer
		longInput := strings.Repeat("A", maxChallengeInputBytes+10) + "\n"
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return strings.NewReader(longInput), &out, func() error { return nil }, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "workspace reset")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_mismatch" {
			t.Fatalf("expected validation_error confirmation_mismatch, got %v", err)
		}
	})

	t.Run("aborts on terminal read error", func(t *testing.T) {
		t.Parallel()

		// Given
		var out bytes.Buffer
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return failingReader{err: errors.New("interrupted")}, &out, func() error { return nil }, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "workspace reset")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_aborted" {
			t.Fatalf("expected validation_error confirmation_aborted, got %v", err)
		}
	})

	t.Run("aborts on terminal write error", func(t *testing.T) {
		t.Parallel()

		// Given
		opener := func() (io.Reader, io.Writer, func() error, error) {
			return strings.NewReader("1HJN\n"), failingTTYWriter{err: errors.New("broken tty")}, func() error { return nil }, nil
		}

		// When
		err := confirmAction(t.Context(), rng, opener, plainTheme, "workspace reset")

		// Then
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_aborted" {
			t.Fatalf("expected validation_error confirmation_aborted, got %v", err)
		}
	})

	t.Run("aborts without opening terminal when context is already canceled", func(t *testing.T) {
		t.Parallel()

		// Given
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		opened := false
		opener := func() (io.Reader, io.Writer, func() error, error) {
			opened = true
			return strings.NewReader("1HJN\n"), io.Discard, func() error { return nil }, nil
		}

		// When
		err := confirmAction(ctx, rng, opener, plainTheme, "workspace reset")

		// Then
		if opened {
			t.Fatal("expected terminal opener not to be called when context is canceled")
		}
		ce, ok := errors.AsType[*core.Error](err)
		if !ok || ce.Category != core.CategoryValidationError || ce.Reason != "confirmation_aborted" {
			t.Fatalf("expected validation_error confirmation_aborted, got %v", err)
		}
	})
}
