package core

import (
	"crypto/sha3"
	"encoding/binary"
	"encoding/hex"
	"fmt"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

var authorAdjectives = []string{
	"amber", "brisk", "calm", "clear", "crisp", "eager", "fleet", "keen",
	"lucid", "noble", "quick", "quiet", "sharp", "solid", "steady", "swift",
}

var authorNouns = []string{
	"badger", "cedar", "comet", "falcon", "ferret", "finch", "harbor", "heron",
	"jasper", "larch", "otter", "plover", "quartz", "river", "spruce", "wren",
}

// GenerateAuthor generates a valid Author string (NP-CMD-AUTHOR-001).
// When seed != nil, output is deterministic for the given seed.
func GenerateAuthor(seed *string, rng ForGeneratingRandomness) (string, error) {
	if seed != nil {
		if err := crdt.ValidateAssignables(*seed); err != nil {
			return "", NewError(CategoryValidationError, "invalid_value", "Invalid seed",
				fmt.Sprintf("seed contains disallowed characters: %v", err))
		}
		sum := sha3.Sum256([]byte("np-author-v1:" + *seed))
		adj := authorAdjectives[int(sum[0])%len(authorAdjectives)]
		noun := authorNouns[int(sum[1])%len(authorNouns)]
		tag := hex.EncodeToString(sum[2:5])
		return fmt.Sprintf("%s-%s-%s", adj, noun, tag), nil
	}

	var buf [8]byte
	if err := rng.Read(buf[:]); err != nil {
		return "", TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "failed to generate random author", Cause: err})
	}
	adj := authorAdjectives[int(binary.BigEndian.Uint16(buf[0:2]))%len(authorAdjectives)]
	noun := authorNouns[int(binary.BigEndian.Uint16(buf[2:4]))%len(authorNouns)]
	tag := hex.EncodeToString(buf[4:8])
	return fmt.Sprintf("%s-%s-%s", adj, noun, tag), nil
}
