//go:build blackbox

package blackbox_test

import (
	"encoding/json/v2"
	"regexp"
	"strings"
	"testing"
)

var generatedAuthorRegexp = regexp.MustCompile(`^[a-z]+-[a-z]+-[0-9a-hjkmnp-tv-z]{3}$`)

func TestBlackbox_Author_SeededAndUnseededFormatAcrossBothCLIs(t *testing.T) {
	t.Run("nit_seeded_deterministic_and_empty_seed", func(t *testing.T) {
		// Given
		nitBin := binPath(t, "nit")
		dir := t.TempDir()

		// When
		code1, out1, err1 := runCLI(t, nitBin, dir, "", "author", "--seed", "demo-seed")
		code2, out2, err2 := runCLI(t, nitBin, dir, "", "author", "--seed", "demo-seed")
		code3, out3, err3 := runCLI(t, nitBin, dir, "", "author", "--seed", "")
		code4, out4, err4 := runCLI(t, nitBin, dir, "", "author", "--seed", "")

		// Then
		if code1 != 0 || err1 != "" || code2 != 0 || err2 != "" || code3 != 0 || err3 != "" || code4 != 0 || err4 != "" {
			t.Fatalf("unexpected failures: (%d,%q) (%d,%q) (%d,%q) (%d,%q)", code1, err1, code2, err2, code3, err3, code4, err4)
		}
		var a1, a2, a3, a4 struct {
			Author string `json:"author"`
		}
		for i, pair := range []struct {
			raw string
			dst *struct {
				Author string `json:"author"`
			}
		}{
			{out1, &a1}, {out2, &a2}, {out3, &a3}, {out4, &a4},
		} {
			if err := json.Unmarshal([]byte(pair.raw), pair.dst); err != nil {
				t.Fatalf("unmarshal payload %d: %v (raw: %q)", i+1, err, pair.raw)
			}
			if !generatedAuthorRegexp.MatchString(pair.dst.Author) {
				t.Errorf("author %d = %q, want <adj>-<noun>-<xxx> with 3 Crockford Base32 chars", i+1, pair.dst.Author)
			}
		}
		if a1.Author != a2.Author {
			t.Errorf("seeded nit author not deterministic: %q != %q", a1.Author, a2.Author)
		}
		if a3.Author != a4.Author {
			t.Errorf("empty-seed nit author not deterministic: %q != %q", a3.Author, a4.Author)
		}
		if a1.Author == a3.Author {
			t.Errorf("distinct seeds produced identical author %q", a1.Author)
		}
	})

	t.Run("nitpicking_seeded_matches_nit_and_formats_crockford", func(t *testing.T) {
		// Given
		nitBin := binPath(t, "nit")
		nitpickingBin := binPath(t, "nitpicking")
		dir := t.TempDir()

		// When
		nitCode, nitOut, nitErr := runCLI(t, nitBin, dir, "", "author", "--seed", "shared-seed")
		npCode, npOut, npErr := runCLI(t, nitpickingBin, dir, "", "author", "--seed", "shared-seed")

		// Then
		if nitCode != 0 || nitErr != "" || npCode != 0 || npErr != "" {
			t.Fatalf("unexpected failure: nit=(%d,%q) nitpicking=(%d,%q)", nitCode, nitErr, npCode, npErr)
		}
		var payload struct {
			Author string `json:"author"`
		}
		if err := json.Unmarshal([]byte(nitOut), &payload); err != nil {
			t.Fatalf("unmarshal nit author: %v (raw: %q)", err, nitOut)
		}
		gotNP := strings.TrimSpace(npOut)
		if !generatedAuthorRegexp.MatchString(gotNP) {
			t.Errorf("nitpicking author = %q, want <adj>-<noun>-<xxx> with 3 Crockford Base32 chars", gotNP)
		}
		if gotNP != payload.Author {
			t.Errorf("nitpicking author %q != nit author %q for identical seed", gotNP, payload.Author)
		}
	})

	t.Run("unseeded_produces_valid_varied_names_on_both_clis", func(t *testing.T) {
		// Given
		nitBin := binPath(t, "nit")
		nitpickingBin := binPath(t, "nitpicking")
		dir := t.TempDir()

		// When
		seen := make(map[string]struct{}, 10)
		for range 5 {
			code, out, errOut := runCLI(t, nitBin, dir, "", "author")
			if code != 0 || errOut != "" {
				t.Fatalf("nit author failed: code=%d err=%q", code, errOut)
			}
			var payload struct {
				Author string `json:"author"`
			}
			if err := json.Unmarshal([]byte(out), &payload); err != nil {
				t.Fatalf("unmarshal nit author: %v (raw: %q)", err, out)
			}
			if !generatedAuthorRegexp.MatchString(payload.Author) {
				t.Errorf("unseeded nit author = %q, want <adj>-<noun>-<xxx>", payload.Author)
			}
			seen[payload.Author] = struct{}{}
		}
		for range 5 {
			code, out, errOut := runCLI(t, nitpickingBin, dir, "", "author")
			if code != 0 || errOut != "" {
				t.Fatalf("nitpicking author failed: code=%d err=%q", code, errOut)
			}
			got := strings.TrimSpace(out)
			if !generatedAuthorRegexp.MatchString(got) {
				t.Errorf("unseeded nitpicking author = %q, want <adj>-<noun>-<xxx>", got)
			}
			seen[got] = struct{}{}
		}

		// Then
		if len(seen) < 8 {
			t.Errorf("unique unseeded authors = %d out of 10, want at least 8", len(seen))
		}
	})

	t.Run("invalid_seed_rejected_with_validation_error", func(t *testing.T) {
		// Given
		nitBin := binPath(t, "nit")
		nitpickingBin := binPath(t, "nitpicking")
		dir := t.TempDir()

		// When
		nitCode, nitOut, nitErr := runCLI(t, nitBin, dir, "", "author", "--seed", "bad\x07seed")
		npCode, npOut, npErr := runCLI(t, nitpickingBin, dir, "", "author", "--seed", "bad\x07seed")

		// Then
		if nitCode != 2 || nitOut != "" {
			t.Errorf("nit invalid seed: code=%d out=%q err=%q, want code=2 empty stdout", nitCode, nitOut, nitErr)
		}
		var errPayload struct {
			Category string `json:"category"`
		}
		if err := json.Unmarshal([]byte(nitErr), &errPayload); err != nil {
			t.Fatalf("unmarshal nit error: %v (raw: %q)", err, nitErr)
		}
		if errPayload.Category != "validation_error" {
			t.Errorf("nit error category = %q, want validation_error", errPayload.Category)
		}
		if npCode != 2 || npOut != "" || strings.TrimSpace(npErr) == "" {
			t.Errorf("nitpicking invalid seed: code=%d out=%q err=%q, want code=2 empty stdout and stderr message", npCode, npOut, npErr)
		}
	})
}
