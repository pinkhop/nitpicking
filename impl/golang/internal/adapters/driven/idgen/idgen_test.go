package idgen

import (
	"testing"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
)

func TestGenerator_SessionAuthor_SeededAndUnseeded(t *testing.T) {
	t.Parallel()

	gen := Generator{}

	t.Run("seeded repeatability and diversity", func(t *testing.T) {
		t.Parallel()

		// Given
		empty := ""
		a1, err1 := gen.NewSessionAuthor(&empty)
		a2, err2 := gen.NewSessionAuthor(&empty)
		if err1 != nil || err2 != nil {
			t.Fatalf("NewSessionAuthor(empty) failed: %v %v", err1, err2)
		}
		if a1 != a2 {
			t.Fatalf("repeated empty seed differed: %q != %q", a1, a2)
		}
		if err := validation.ValidateAuthor(a1); err != nil {
			t.Fatalf("generated author invalid: %v", err)
		}

		// When
		seen := make(map[string]struct{}, 100)
		for i := range 100 {
			s := string(rune('a'+i/26)) + string(rune('a'+i%26))
			got, err := gen.NewSessionAuthor(&s)
			if err != nil {
				t.Fatalf("NewSessionAuthor(%q) failed: %v", s, err)
			}
			if err := validation.ValidateAuthor(got); err != nil {
				t.Fatalf("author %q invalid: %v", got, err)
			}
			seen[got] = struct{}{}
		}

		// Then
		if len(seen) < 50 {
			t.Fatalf("expected >= 50 distinct seeded authors, got %d", len(seen))
		}
	})

	t.Run("unseeded diversity", func(t *testing.T) {
		t.Parallel()

		// When
		seen := make(map[string]struct{}, 100)
		for range 100 {
			got, err := gen.NewSessionAuthor(nil)
			if err != nil {
				t.Fatalf("NewSessionAuthor(nil) failed: %v", err)
			}
			if err := validation.ValidateAuthor(got); err != nil {
				t.Fatalf("author %q invalid: %v", got, err)
			}
			seen[got] = struct{}{}
		}

		// Then
		if len(seen) < 50 {
			t.Fatalf("expected >= 50 distinct unseeded authors, got %d", len(seen))
		}
	})
}

func TestGenerator_TokensAndTicketSuffixUniformity(t *testing.T) {
	t.Parallel()

	gen := Generator{}

	t.Run("tokens are unique printable ASCII >= 26 chars", func(t *testing.T) {
		t.Parallel()

		// When
		seen := make(map[string]struct{}, 1000)
		for range 1000 {
			tok, err := gen.NewClaimToken()
			if err != nil {
				t.Fatalf("NewClaimToken() failed: %v", err)
			}
			if len(tok) < 26 {
				t.Fatalf("token length %d < 26", len(tok))
			}
			if err := validation.ValidateASCIIPrintableID(tok, "token"); err != nil {
				t.Fatalf("token invalid ASCII: %v", err)
			}
			if _, dup := seen[tok]; dup {
				t.Fatalf("duplicate token %q", tok)
			}
			seen[tok] = struct{}{}
		}
	})

	t.Run("ticket suffixes pass chi-square uniformity at alpha=0.001", func(t *testing.T) {
		t.Parallel()

		// When
		var counts [32]int
		seen := make(map[string]struct{}, 1000)
		for range 1000 {
			sfx, err := gen.NewTicketSuffix()
			if err != nil {
				t.Fatalf("NewTicketSuffix() failed: %v", err)
			}
			if !validation.IsCanonicalTicketID("PRJ-"+sfx, "PRJ") {
				t.Fatalf("invalid suffix %q", sfx)
			}
			if _, dup := seen[sfx]; dup {
				t.Fatalf("duplicate suffix %q", sfx)
			}
			seen[sfx] = struct{}{}
			for i := range 5 {
				for j := range 32 {
					if crockfordAlphabet[j] == sfx[i] {
						counts[j]++
						break
					}
				}
			}
		}

		// Then: 5000 chars / 32 buckets = 156.25 expected; df=31, chi2 critical at alpha=0.001 is 61.098.
		const expected = 5000.0 / 32.0
		var chi2 float64
		for _, c := range counts {
			diff := float64(c) - expected
			chi2 += (diff * diff) / expected
		}
		if chi2 > 61.098 {
			t.Fatalf("chi-square = %.3f > 61.098 (non-uniform suffix distribution)", chi2)
		}
	})

	t.Run("comment suffixes pass chi-square uniformity at alpha=0.001", func(t *testing.T) {
		t.Parallel()

		// When
		var counts [32]int
		seen := make(map[string]struct{}, 1000)
		for range 1000 {
			sfx, err := gen.NewCommentSuffix()
			if err != nil {
				t.Fatalf("NewCommentSuffix() failed: %v", err)
			}
			if !validation.IsCanonicalCommentID("PRJ-a1b2c-c"+sfx, "PRJ-a1b2c") {
				t.Fatalf("invalid comment suffix %q", sfx)
			}
			if _, dup := seen[sfx]; dup {
				t.Fatalf("duplicate comment suffix %q", sfx)
			}
			seen[sfx] = struct{}{}
			for i := range 6 {
				for j := range 32 {
					if crockfordAlphabet[j] == sfx[i] {
						counts[j]++
						break
					}
				}
			}
		}

		// Then: 6000 chars / 32 buckets = 187.5 expected; df=31, chi2 critical at alpha=0.001 is 61.098.
		const expected = 6000.0 / 32.0
		var chi2 float64
		for _, c := range counts {
			diff := float64(c) - expected
			chi2 += (diff * diff) / expected
		}
		if chi2 > 61.098 {
			t.Fatalf("chi-square = %.3f > 61.098 (non-uniform comment suffix distribution)", chi2)
		}
	})
}
