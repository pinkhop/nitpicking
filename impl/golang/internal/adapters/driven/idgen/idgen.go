// Package idgen provides the production cryptographic ID, secret token,
// Crockford Base32 TicketID and CommentID suffixes, and session author generator for core.ForGeneratingIDs.
package idgen

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"uuid"
)

const crockfordAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

var (
	adjectives = []string{
		"amber", "brisk", "calm", "cobalt", "crisp", "daring", "eager", "fair",
		"fleet", "frank", "gentle", "glad", "golden", "grand", "green", "hale",
		"hardy", "keen", "kind", "lively", "lucid", "merry", "mild", "neat",
		"noble", "plain", "plucky", "prime", "proud", "quick", "quiet", "rapid",
		"ready", "robust", "sage", "sharp", "sleek", "smart", "solid", "sound",
		"spry", "steady", "stout", "sunny", "sure", "swift", "tidy", "true",
		"vivid", "warm", "wise", "witty", "bold", "bright", "clear", "cool",
		"deep", "fine", "firm", "fresh", "good", "high", "pure", "rich",
	}
	nouns = []string{
		"acorn", "badger", "beacon", "birch", "brook", "cedar", "cliff", "cloud",
		"comet", "coral", "crane", "creek", "crest", "crow", "dawn", "deer",
		"delta", "dove", "dune", "eagle", "ember", "falcon", "fern", "finch",
		"fjord", "flint", "flora", "frost", "gale", "glade", "grove", "gull",
		"harbor", "hawk", "hazel", "heath", "heron", "hill", "hollow", "horizon",
		"island", "jay", "larch", "lark", "leaf", "lichen", "linden", "lynx",
		"maple", "marsh", "meadow", "mesa", "mist", "moss", "oak", "otter",
		"owl", "peak", "pebble", "pine", "plover", "pond", "quail", "ridge",
	}
)

// Generator implements core.ForGeneratingIDs using crypto/rand and stdlib uuid.
type Generator struct{}

// NewReplicaID returns an unpredictable ASCII replica identifier with >= 128 bits of entropy (CORE-DET-003).
func (Generator) NewReplicaID() (string, error) {
	return rand.Text(), nil
}

// NewClaimToken returns an unpredictable secret claim token with >= 128 bits of entropy (CORE-DET-003).
func (Generator) NewClaimToken() (string, error) {
	return rand.Text(), nil
}

// NewTicketSuffix returns a 5-character Crockford Base32 suffix drawn uniformly from 32^5 values (CORE-DET-004).
func (Generator) NewTicketSuffix() (string, error) {
	var raw [5]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	var out [5]byte
	for i := range 5 {
		out[i] = crockfordAlphabet[raw[i]&31]
	}
	return string(out[:]), nil
}

// NewOpID returns a globally unique printable ASCII operation ID.
func (Generator) NewOpID() (string, error) {
	return uuid.NewV7().String(), nil
}

// NewCommentSuffix returns a 6-character Crockford Base32 suffix drawn uniformly from 32^6 values (CORE-DET-005).
func (Generator) NewCommentSuffix() (string, error) {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	var out [6]byte
	for i := range 6 {
		out[i] = crockfordAlphabet[raw[i]&31]
	}
	return string(out[:]), nil
}

// NewSessionAuthor generates a valid Author string: deterministic when seed != nil,
// unpredictable otherwise (CORE-DET-002).
func (Generator) NewSessionAuthor(seed *string) (string, error) {
	var sum [32]byte
	if seed != nil {
		sum = sha256.Sum256([]byte(*seed))
	} else {
		var entropy [32]byte
		if _, err := rand.Read(entropy[:]); err != nil {
			return "", err
		}
		sum = sha256.Sum256(entropy[:])
	}
	adj := adjectives[int(binary.BigEndian.Uint16(sum[0:2]))%len(adjectives)]
	noun := nouns[int(binary.BigEndian.Uint16(sum[2:4]))%len(nouns)]
	tag := binary.BigEndian.Uint32(sum[4:8]) & 0xFFFFF
	return fmt.Sprintf("%s-%s-%05x", adj, noun, tag), nil
}
