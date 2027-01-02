package nitpicking

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/interrupt"
	"github.com/pinkhop/nitpicking/internal/driving/nitpicking/ui"
)

const (
	challengeLength        = 4
	maxChallengeInputBytes = 256
)

// TerminalOpener opens the process controlling terminal for interactive
// confirmation, returning a reader for input, a writer for output, and a
// cleanup function. It returns an error when no real terminal is attached.
type TerminalOpener func() (in io.Reader, out io.Writer, closeFn func() error, err error)

func noControllingTerminalError(detail string) *core.Error {
	ce := core.NewError(
		core.CategoryValidationError,
		"confirmation_requires_tty",
		"Controlling terminal required",
		fmt.Sprintf("this operation requires an attached controlling terminal for confirmation (%s); workspace was not modified", detail),
	)
	ce.Hint = "Run this command directly from an interactive terminal (redirected stdin and non-interactive shells are not accepted)."
	return ce
}

func generateChallengeCode(rng core.ForGeneratingRandomness) (display, canonical string, err error) {
	if rng == nil {
		return "", "", core.NewError(core.CategoryStorageError, "io_error", "Random generator unavailable",
			"cannot generate confirmation challenge without a randomness source")
	}
	var raw [challengeLength]byte
	if err := rng.Read(raw[:]); err != nil {
		return "", "", &core.Error{
			Category: core.CategoryStorageError,
			Reason:   "io_error",
			Title:    "Random generator failed",
			Detail:   fmt.Sprintf("failed to generate confirmation challenge: %v", err),
			Cause:    err,
		}
	}
	var buf [challengeLength]byte
	for i := range challengeLength {
		buf[i] = crdt.CrockfordAlphabet[raw[i]&0x1F]
	}
	canonical = string(buf[:])
	display = strings.ToUpper(canonical)
	return display, canonical, nil
}

func matchesChallengeCode(input, canonical string) bool {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || len(canonical) != challengeLength {
		return false
	}
	var norm [challengeLength]byte
	n := 0
	for i := range len(trimmed) {
		b := trimmed[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		switch b {
		case 'i', 'l':
			b = '1'
		case 'o':
			b = '0'
		case 'u':
			return false
		}
		if !crdt.IsCrockfordBase32Char(b) {
			return false
		}
		if n >= challengeLength {
			return false
		}
		norm[n] = b
		n++
	}
	return n == challengeLength && string(norm[:]) == canonical
}

func confirmAction(
	ctx context.Context,
	rng core.ForGeneratingRandomness,
	opener TerminalOpener,
	theme ui.Theme,
	actionSummary string,
) error {
	if err := ctx.Err(); err != nil {
		return core.NewError(core.CategoryValidationError, "confirmation_aborted", "Confirmation aborted",
			"confirmation aborted before prompting; workspace was not modified")
	}
	if opener == nil {
		return noControllingTerminalError("no terminal opener configured")
	}

	in, out, closeFn, err := opener()
	if err != nil {
		if ce, ok := errors.AsType[*core.Error](err); ok {
			return ce
		}
		return noControllingTerminalError(err.Error())
	}
	if closeFn != nil {
		defer func() {
			// Best-effort close of controlling terminal handles after confirmation completes.
			_ = closeFn()
		}()
	}

	display, canonical, err := generateChallengeCode(rng)
	if err != nil {
		return err
	}

	prompt := fmt.Sprintf(
		"%s\nConfirm %s\nType %s to confirm (or press Enter / Ctrl-C to abort): ",
		theme.S(theme.YellowBold, "Privileged operation — interactive confirmation required."),
		actionSummary,
		theme.S(theme.YellowBold, display),
	)
	if _, err := io.WriteString(out, prompt); err != nil {
		return core.NewError(core.CategoryValidationError, "confirmation_aborted", "Confirmation aborted",
			fmt.Sprintf("failed to write confirmation prompt to controlling terminal: %v; workspace was not modified", err))
	}

	reader := bufio.NewReader(io.LimitReader(interrupt.NewTerminalReader(ctx, in), maxChallengeInputBytes))
	line, readErr := reader.ReadString('\n')

	// Separate the prompt from subsequent stdout confirmation or stderr error output.
	if readErr == nil || strings.HasSuffix(line, "\n") {
		_, _ = io.WriteString(out, "\n")
	} else {
		_, _ = io.WriteString(out, "\n\n")
	}
	if readErr != nil {
		if errors.Is(readErr, io.EOF) {
			if len(line) >= maxChallengeInputBytes && !strings.HasSuffix(line, "\n") {
				return core.NewError(core.CategoryValidationError, "confirmation_mismatch", "Confirmation failed",
					"entered confirmation code was too long and did not match; workspace was not modified")
			}
			return core.NewError(core.CategoryValidationError, "confirmation_aborted", "Confirmation aborted",
				"confirmation aborted (EOF before Enter); workspace was not modified")
		}
		return core.NewError(core.CategoryValidationError, "confirmation_aborted", "Confirmation aborted",
			fmt.Sprintf("failed to read confirmation input: %v; workspace was not modified", readErr))
	}

	if strings.TrimSpace(line) == "" {
		return core.NewError(core.CategoryValidationError, "confirmation_aborted", "Confirmation aborted",
			"empty confirmation input; workspace was not modified")
	}
	if !matchesChallengeCode(line, canonical) {
		return core.NewError(core.CategoryValidationError, "confirmation_mismatch", "Confirmation failed",
			"entered confirmation code did not match; workspace was not modified")
	}
	return nil
}

// maxTicketsInClaimRepairPrompt keeps the prompt short. A dry run lists every ticket.
const maxTicketsInClaimRepairPrompt = 5

// describeClaimRepair summarizes for confirmAction what workspace fix local_claims is about to do.
func describeClaimRepair(damage core.ClaimDamage) string {
	untrusted := damage.UntrustedClaims()
	effect := fmt.Sprintf("removes %d claim(s)", untrusted)
	named := damage.TicketIDs[:min(len(damage.TicketIDs), maxTicketsInClaimRepairPrompt)]
	switch {
	case untrusted == 0:
		effect = "removes no claims; signs the stored claims again; a claim may be missing"
	case len(named) == 0:
		effect += " for no existing ticket"
	default:
		effect += ": " + strings.Join(named, ", ")
		if unnamed := untrusted - len(named); unnamed > 0 {
			effect += fmt.Sprintf(", and %d more", unnamed)
		}
	}
	if untrusted > 0 && damage.ClaimsMayBeMissing {
		effect += "; another claim may be missing"
	}
	return fmt.Sprintf("workspace fix local_claims (%s)", effect)
}

func validateWorkspacePathAndPrefix(sh core.SharedOptions) error {
	if sh.WorkspaceSet && sh.ExplicitWorkspace == "" {
		return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid workspace path", "--workspace must not be empty")
	}
	if sh.ExplicitPrefix != "" {
		if err := crdt.ValidatePrefix(sh.ExplicitPrefix); err != nil {
			return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid prefix",
				fmt.Sprintf("invalid --prefix %q: %v", sh.ExplicitPrefix, err))
		}
	}
	return nil
}

func validateAuthorPresent(sh core.SharedOptions) error {
	if sh.Author == "" {
		return core.NewError(core.CategoryValidationError, "missing_author", "Author is required",
			"specify an acting caller identity with --author or NP_AUTHOR")
	}
	if err := crdt.ValidateAuthor(sh.Author); err != nil {
		return core.NewError(core.CategoryValidationError, "invalid_value", "Invalid author",
			fmt.Sprintf("invalid author %q: %v", sh.Author, err))
	}
	return nil
}
