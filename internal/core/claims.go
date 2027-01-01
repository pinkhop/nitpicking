package core

import (
	"crypto/sha3"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"fmt"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// HashClaimToken computes SHA3-256 over length-prefixed canonical ticketID and raw token bytes.
func HashClaimToken(ticketID, token string) [32]byte {
	h := sha3.New256()
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(ticketID))) // #nosec G115 -- ticketID length is bounded by prefix+7
	_, _ = h.Write(lenBuf[:])
	_, _ = h.Write([]byte(ticketID))
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(token))) // #nosec G115 -- bounded CLI arg
	_, _ = h.Write(lenBuf[:])
	_, _ = h.Write([]byte(token))
	var out [32]byte
	h.Sum(out[:0])
	return out
}

// AuthorizeClaim implements the four-case claim authorization table from docs/DESIGN.md.
// Never includes the plaintext claim_token in any error.
func AuthorizeClaim(ticketID string, claim *ClaimRecord, token OptionalToken) error {
	if claim == nil {
		if !token.Present {
			return nil
		}
		err := NewError(CategoryClaimConflict, "ticket_not_claimed", "Ticket is not claimed",
			fmt.Sprintf("ticket %s has no active claim, but --claim-token was supplied", ticketID))
		err.Context = &ErrorContext{TicketID: ticketID}
		return err
	}

	if !token.Present {
		err := NewError(CategoryClaimConflict, "claim_token_required", "Claim token required",
			fmt.Sprintf("ticket %s is claimed by %s; supply --claim-token to proceed", ticketID, claim.ClaimAuthor))
		err.Context = &ErrorContext{
			TicketID:    ticketID,
			ClaimAuthor: claim.ClaimAuthor,
			ClaimedAtMS: new(claim.ClaimedAtMS),
		}
		return err
	}

	presented := HashClaimToken(ticketID, token.Value)
	if subtle.ConstantTimeCompare(presented[:], claim.TokenDigest[:]) != 1 {
		err := NewError(CategoryClaimConflict, "claim_token_mismatch", "Invalid claim token",
			fmt.Sprintf("supplied --claim-token does not match active claim on %s", ticketID))
		err.Context = &ErrorContext{
			TicketID:    ticketID,
			ClaimAuthor: claim.ClaimAuthor,
			ClaimedAtMS: new(claim.ClaimedAtMS),
		}
		return err
	}
	return nil
}

// GenerateClaimToken generates an unpredictable printable ASCII claim token with >= 128 bits of entropy.
func GenerateClaimToken(rng ForGeneratingRandomness) (string, error) {
	var raw [24]byte
	if err := rng.Read(raw[:]); err != nil {
		return "", TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "failed to generate claim token", Cause: err})
	}
	return "npt_" + hex.EncodeToString(raw[:]), nil
}

// GenerateReplicaID generates an unpredictable printable ASCII replica ID with >= 128 bits of entropy.
func GenerateReplicaID(rng ForGeneratingRandomness) (string, error) {
	var raw [16]byte
	if err := rng.Read(raw[:]); err != nil {
		return "", TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "failed to generate replica ID", Cause: err})
	}
	return "rep-" + hex.EncodeToString(raw[:]), nil
}

// GenerateSalt generates 32 cryptographic random bytes for workspace MAC key derivation.
func GenerateSalt(rng ForGeneratingRandomness) ([]byte, error) {
	salt := make([]byte, 32)
	if err := rng.Read(salt); err != nil {
		return nil, TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "failed to generate workspace salt", Cause: err})
	}
	return salt, nil
}

// GenerateOpID generates a globally unique printable ASCII operation ID with >= 128 bits of entropy.
func GenerateOpID(rng ForGeneratingRandomness) (string, error) {
	var raw [16]byte
	if err := rng.Read(raw[:]); err != nil {
		return "", TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "failed to generate operation ID", Cause: err})
	}
	return "op-" + hex.EncodeToString(raw[:]), nil
}

// GenerateScopedTicketID generates a random canonical TicketID verified unused in
// both active tickets and historical operations via HasTicketIDInHistory (NP-RANDOMNESS-003).
func GenerateScopedTicketID(prefix string, r ReadSession, rng ForGeneratingRandomness) (string, error) {
	for range 64 {
		suffix, err := randomCrockford6(rng)
		if err != nil {
			return "", err
		}
		id := prefix + "-" + suffix
		used, err := r.HasTicketIDInHistory(id)
		if err != nil {
			return "", err
		}
		if !used {
			return id, nil
		}
	}
	return "", TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "exhausted retries generating unique ticket ID"})
}

// GenerateCommentID generates a random canonical CommentID not colliding with existingCommentIDs.
func GenerateCommentID(ticketID string, existingCommentIDs map[string]bool, rng ForGeneratingRandomness) (string, error) {
	for range 64 {
		suffix, err := randomCrockford6(rng)
		if err != nil {
			return "", err
		}
		id := ticketID + "-c" + suffix
		if !existingCommentIDs[id] {
			return id, nil
		}
	}
	return "", TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "exhausted retries generating unique comment ID"})
}

func randomCrockford6(rng ForGeneratingRandomness) (string, error) {
	var raw [6]byte
	if err := rng.Read(raw[:]); err != nil {
		return "", TranslateStorageError(&StorageError{Kind: StorageIOError, Message: "failed to read random bytes", Cause: err})
	}
	var out [6]byte
	for i := range 6 {
		out[i] = crdt.CrockfordAlphabet[raw[i]&0x1F]
	}
	return string(out[:]), nil
}
