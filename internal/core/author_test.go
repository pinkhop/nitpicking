package core

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

type stubRandomness struct {
	readFn func([]byte) error
}

func (s stubRandomness) Read(p []byte) error {
	return s.readFn(p)
}

func isLowercaseASCIIWord(word string) bool {
	if word == "" {
		return false
	}
	for i := range len(word) {
		b := word[i]
		if b < 'a' || b > 'z' {
			return false
		}
	}
	return true
}

func assertValidGeneratedAuthorFormat(t *testing.T, got string, adjSet, nounSet map[string]struct{}) {
	t.Helper()

	if err := crdt.ValidateAuthor(got); err != nil {
		t.Fatalf("generated author %q failed ValidateAuthor: %v", got, err)
	}

	parts := strings.Split(got, "-")
	if len(parts) != 3 {
		t.Fatalf("generated author %q has %d hyphen-separated parts, want 3 (<adj>-<noun>-<xxx>)", got, len(parts))
	}

	adj, noun, suffix := parts[0], parts[1], parts[2]
	if _, ok := adjSet[adj]; !ok {
		t.Errorf("adjective %q in %q is not in authorAdjectives", adj, got)
	}
	if _, ok := nounSet[noun]; !ok {
		t.Errorf("noun %q in %q is not in authorNouns", noun, got)
	}
	if len(suffix) != 3 {
		t.Fatalf("suffix %q in %q has length %d, want 3", suffix, got, len(suffix))
	}
	for i := range len(suffix) {
		if !crdt.IsCrockfordBase32Char(suffix[i]) {
			t.Errorf("suffix[%d] = %q in %q is not a lowercase Crockford Base32 character", i, suffix[i], got)
		}
	}
}

func wordSet(words []string) map[string]struct{} {
	set := make(map[string]struct{}, len(words))
	for _, w := range words {
		set[w] = struct{}{}
	}
	return set
}

func TestAuthorDictionaries_Entries_Exactly256UniqueValidASCIIWords(t *testing.T) {
	t.Parallel()

	// Given the package adjective and noun dictionaries.
	cases := []struct {
		name  string
		words []string
	}{
		{name: "adjectives", words: authorAdjectives[:]},
		{name: "nouns", words: authorNouns[:]},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// When inspecting dictionary cardinality and entries.
			seen := make(map[string]struct{}, len(tc.words))
			var invalid []string
			var duplicates []string
			maxLen := 0
			for _, w := range tc.words {
				if !isLowercaseASCIIWord(w) {
					invalid = append(invalid, w)
				}
				if _, exists := seen[w]; exists {
					duplicates = append(duplicates, w)
				}
				seen[w] = struct{}{}
				maxLen = max(maxLen, len(w))
			}

			// Then there are exactly 256 unique lowercase ASCII words.
			if len(tc.words) != 256 {
				t.Errorf("%s length = %d, want 256", tc.name, len(tc.words))
			}
			if len(invalid) > 0 {
				t.Errorf("%s contains non-lowercase-ASCII entries: %v", tc.name, invalid)
			}
			if len(duplicates) > 0 {
				t.Errorf("%s contains duplicate entries: %v", tc.name, duplicates)
			}
			if maxLen > 24 {
				t.Errorf("%s max word length = %d, want <= 24 to stay comfortably under 64-char Author ceiling", tc.name, maxLen)
			}
		})
	}

	t.Run("disjoint_lists", func(t *testing.T) {
		t.Parallel()

		// Given both dictionaries.
		adjSet := wordSet(authorAdjectives[:])

		// When checking for overlapping words.
		var overlap []string
		for _, noun := range authorNouns {
			if _, exists := adjSet[noun]; exists {
				overlap = append(overlap, noun)
			}
		}

		// Then no word appears in both lists.
		if len(overlap) > 0 {
			t.Errorf("adjectives and nouns overlap on: %v", overlap)
		}
	})
}

func TestGenerateAuthor_Seeded_DeterministicFormatAndValidAuthor(t *testing.T) {
	t.Parallel()

	adjSet := wordSet(authorAdjectives[:])
	nounSet := wordSet(authorNouns[:])

	cases := []struct {
		name string
		seed string
	}{
		{name: "ordinary_seed", seed: "my-agent"},
		{name: "empty_string_seed", seed: ""},
		{name: "unicode_seed", seed: "session-café-42"},
		{name: "whitespace_seed", seed: "   "},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given a valid seed string.
			seed := tc.seed

			// When GenerateAuthor is called twice with the same seed.
			first, err1 := GenerateAuthor(new(seed), nil)
			second, err2 := GenerateAuthor(new(seed), nil)

			// Then both calls succeed, match identically, and conform to <adj>-<noun>-<xxx>.
			if err1 != nil {
				t.Fatalf("first GenerateAuthor(%q) error: %v", seed, err1)
			}
			if err2 != nil {
				t.Fatalf("second GenerateAuthor(%q) error: %v", seed, err2)
			}
			if first != second {
				t.Errorf("GenerateAuthor(%q) not deterministic: %q != %q", seed, first, second)
			}
			assertValidGeneratedAuthorFormat(t, first, adjSet, nounSet)
		})
	}
}

func TestGenerateAuthor_DistinctSeeds_ProduceVariedNames(t *testing.T) {
	t.Parallel()

	// Given 64 distinct valid seeds including the empty string.
	adjSet := wordSet(authorAdjectives[:])
	nounSet := wordSet(authorNouns[:])
	seeds := make([]string, 0, 64)
	seeds = append(seeds, "")
	for i := range 63 {
		seeds = append(seeds, fmt.Sprintf("agent-seed-%02d", i))
	}

	// When GenerateAuthor is invoked for each seed.
	generated := make([]string, 0, len(seeds))
	for _, s := range seeds {
		got, err := GenerateAuthor(new(s), nil)
		if err != nil {
			t.Fatalf("GenerateAuthor(%q) error: %v", s, err)
		}
		generated = append(generated, got)
	}

	// Then every output is well-formed and distinct seeds yield varied values.
	unique := make(map[string]struct{}, len(generated))
	for _, got := range generated {
		assertValidGeneratedAuthorFormat(t, got, adjSet, nounSet)
		unique[got] = struct{}{}
	}
	if len(unique) < 60 {
		t.Errorf("unique generated names = %d out of %d distinct seeds, want at least 60", len(unique), len(seeds))
	}
}

func TestGenerateAuthor_InvalidSeed_ReturnsValidationError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		seed string
	}{
		{name: "nul_byte", seed: "bad\x00seed"},
		{name: "bell_control", seed: "bad\x07seed"},
		{name: "del_control", seed: "bad\x7fseed"},
		{name: "noncharacter_fffe", seed: "bad\uFFFEseed"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given an invalid RFC 9839 seed string.
			seed := tc.seed

			// When GenerateAuthor is called.
			got, err := GenerateAuthor(new(seed), nil)

			// Then it fails with CategoryValidationError.
			if err == nil {
				t.Fatalf("GenerateAuthor(%q) = %q, want validation error", seed, got)
			}
			appErr, ok := errors.AsType[*Error](err)
			if !ok {
				t.Fatalf("error type = %T, want *Error", err)
			}
			if appErr.Category != CategoryValidationError {
				t.Errorf("error category = %q, want %q", appErr.Category, CategoryValidationError)
			}
		})
	}
}

func TestGenerateAuthor_Unseeded_UsesDirectByteIndexingAndCrockfordSuffix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		raw      [4]byte
		wantAdj  int
		wantNoun int
		wantTag  string
	}{
		{
			name:     "all_zero_bytes",
			raw:      [4]byte{0, 0, 0x00, 0x00},
			wantAdj:  0,
			wantNoun: 0,
			wantTag:  "000",
		},
		{
			name:     "max_indices_and_max_15bit_suffix",
			raw:      [4]byte{255, 255, 0x7F, 0xFF},
			wantAdj:  255,
			wantNoun: 255,
			wantTag:  "zzz",
		},
		{
			name:     "high_bit_of_third_byte_masked_cleanly",
			raw:      [4]byte{10, 20, 0x80, 0x00},
			wantAdj:  10,
			wantNoun: 20,
			wantTag:  "000",
		},
		{
			name:     "distinct_crockford_symbols",
			raw:      [4]byte{42, 199, (1 << 2) | (2 >> 3), ((2 & 0x07) << 5) | 3},
			wantAdj:  42,
			wantNoun: 199,
			wantTag:  "123",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given a stub randomness source returning tc.raw.
			rng := stubRandomness{
				readFn: func(p []byte) error {
					copy(p, tc.raw[:])
					return nil
				},
			}

			// When GenerateAuthor is called in unseeded mode.
			got, err := GenerateAuthor(nil, rng)
			// Then it maps bytes directly with zero modulo bias.
			if err != nil {
				t.Fatalf("GenerateAuthor(nil) error: %v", err)
			}
			want := fmt.Sprintf("%s-%s-%s", authorAdjectives[tc.wantAdj], authorNouns[tc.wantNoun], tc.wantTag)
			if got != want {
				t.Errorf("GenerateAuthor(nil) = %q, want %q", got, want)
			}
		})
	}
}

func TestGenerateAuthor_Unseeded_CryptoRandomProducesVariedValidNames(t *testing.T) {
	t.Parallel()

	// Given a cryptographic randomness source.
	adjSet := wordSet(authorAdjectives[:])
	nounSet := wordSet(authorNouns[:])
	rng := stubRandomness{
		readFn: func(p []byte) error {
			_, err := rand.Read(p)
			return err
		},
	}

	// When GenerateAuthor is invoked 32 times unseeded.
	generated := make([]string, 0, 32)
	for range 32 {
		got, err := GenerateAuthor(nil, rng)
		if err != nil {
			t.Fatalf("GenerateAuthor(nil) error: %v", err)
		}
		generated = append(generated, got)
	}

	// Then every value is valid and unseeded calls produce varied names.
	unique := make(map[string]struct{}, len(generated))
	for _, got := range generated {
		assertValidGeneratedAuthorFormat(t, got, adjSet, nounSet)
		unique[got] = struct{}{}
	}
	if len(unique) < 28 {
		t.Errorf("unique unseeded names = %d out of 32, want at least 28", len(unique))
	}
}

func TestGenerateAuthor_Unseeded_RNGFailureReturnsStorageError(t *testing.T) {
	t.Parallel()

	// Given a randomness source that fails on Read.
	rng := stubRandomness{
		readFn: func([]byte) error {
			return errors.New("entropy source unavailable")
		},
	}

	// When GenerateAuthor is called in unseeded mode.
	got, err := GenerateAuthor(nil, rng)

	// Then it returns CategoryStorageError.
	if err == nil {
		t.Fatalf("GenerateAuthor(nil) = %q, want storage error", got)
	}
	appErr, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("error type = %T, want *Error", err)
	}
	if appErr.Category != CategoryStorageError {
		t.Errorf("error category = %q, want %q", appErr.Category, CategoryStorageError)
	}
}
