package bundle

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

var (
	// ErrUnsupportedVersion indicates a bundle header with a valid format magic
	// and deterministic version uint other than 1 (NPB1-HDR-002).
	ErrUnsupportedVersion = errors.New("unsupported bundle version")

	// ErrInvalidBundle indicates a wire-format or Core Deterministic CBOR defect.
	ErrInvalidBundle = errors.New("invalid bundle")
)

const (
	majorUint   byte = 0
	majorBstr   byte = 2
	majorTstr   byte = 3
	majorArray  byte = 4
	majorMap    byte = 5
	majorTag    byte = 6
	majorSimple byte = 7

	cborNull byte = 0xF6
)

var magicHeader = [4]byte{'N', 'P', 'B', 0x00}

func appendTypeAndUint(dst []byte, major byte, v uint64) []byte {
	prefix := major << 5
	switch {
	case v <= 23:
		return append(dst, prefix|byte(v))
	case v <= 0xFF:
		return append(dst, prefix|24, byte(v))
	case v <= 0xFFFF:
		return binary.BigEndian.AppendUint16(append(dst, prefix|25), uint16(v))
	case v <= 0xFFFFFFFF:
		return binary.BigEndian.AppendUint32(append(dst, prefix|26), uint32(v))
	default:
		return binary.BigEndian.AppendUint64(append(dst, prefix|27), v)
	}
}

func appendTstr(dst []byte, s string) []byte {
	dst = appendTypeAndUint(dst, majorTstr, uint64(len(s)))
	return append(dst, s...)
}

func appendBstr(dst []byte, b []byte) []byte {
	dst = appendTypeAndUint(dst, majorBstr, uint64(len(b)))
	return append(dst, b...)
}

type reader struct {
	data []byte
	pos  int
}

func (r *reader) remaining() int {
	return len(r.data) - r.pos
}

func (r *reader) readByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("%w: unexpected EOF", ErrInvalidBundle)
	}
	b := r.data[r.pos]
	r.pos++
	return b, nil
}

func (r *reader) peekByte() (byte, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("%w: unexpected EOF", ErrInvalidBundle)
	}
	return r.data[r.pos], nil
}

func (r *reader) readBytes(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.data) {
		return nil, fmt.Errorf("%w: unexpected EOF", ErrInvalidBundle)
	}
	b := r.data[r.pos : r.pos+n]
	r.pos += n
	return b, nil
}

// readTypeAndArg reads a Core Deterministic CBOR initial byte and argument,
// enforcing preferred shortest encoding and safe-uint bounds (0..2^53-1).
func (r *reader) readTypeAndArg() (major byte, arg uint64, err error) {
	ib, err := r.readByte()
	if err != nil {
		return 0, 0, err
	}
	major = ib >> 5
	ai := ib & 0x1F
	switch {
	case ai <= 23:
		arg = uint64(ai)
	case ai == 24:
		b, err := r.readByte()
		if err != nil {
			return 0, 0, err
		}
		if b < 24 {
			return 0, 0, fmt.Errorf("%w: non-minimal 1-byte integer %d", ErrInvalidBundle, b)
		}
		arg = uint64(b)
	case ai == 25:
		bs, err := r.readBytes(2)
		if err != nil {
			return 0, 0, err
		}
		v := binary.BigEndian.Uint16(bs)
		if v <= 0xFF {
			return 0, 0, fmt.Errorf("%w: non-minimal 2-byte integer %d", ErrInvalidBundle, v)
		}
		arg = uint64(v)
	case ai == 26:
		bs, err := r.readBytes(4)
		if err != nil {
			return 0, 0, err
		}
		v := binary.BigEndian.Uint32(bs)
		if v <= 0xFFFF {
			return 0, 0, fmt.Errorf("%w: non-minimal 4-byte integer %d", ErrInvalidBundle, v)
		}
		arg = uint64(v)
	case ai == 27:
		bs, err := r.readBytes(8)
		if err != nil {
			return 0, 0, err
		}
		v := binary.BigEndian.Uint64(bs)
		if v <= 0xFFFFFFFF {
			return 0, 0, fmt.Errorf("%w: non-minimal 8-byte integer %d", ErrInvalidBundle, v)
		}
		arg = v
	default:
		return 0, 0, fmt.Errorf("%w: disallowed additional info %d", ErrInvalidBundle, ai)
	}
	if major != majorSimple && arg > crdt.MaxSafeUint {
		return 0, 0, fmt.Errorf("%w: integer %d exceeds safe uint ceiling", ErrInvalidBundle, arg)
	}
	return major, arg, nil
}

func (r *reader) readSafeUint() (uint64, error) {
	m, v, err := r.readTypeAndArg()
	if err != nil {
		return 0, err
	}
	if m != majorUint {
		return 0, fmt.Errorf("%w: expected uint, got major type %d", ErrInvalidBundle, m)
	}
	return v, nil
}

func (r *reader) readTstr() (string, error) {
	m, n, err := r.readTypeAndArg()
	if err != nil {
		return "", err
	}
	if m != majorTstr {
		return "", fmt.Errorf("%w: expected tstr, got major type %d", ErrInvalidBundle, m)
	}
	rem := max(0, r.remaining())
	if n > uint64(rem) { // #nosec G115 -- rem >= 0
		return "", fmt.Errorf("%w: tstr length %d exceeds remaining bytes", ErrInvalidBundle, n)
	}
	bs, err := r.readBytes(int(n)) // #nosec G115 -- n <= rem <= math.MaxInt
	if err != nil {
		return "", err
	}
	s := string(bs)
	if err := crdt.ValidateAssignables(s); err != nil {
		return "", fmt.Errorf("%w: invalid tstr: %v", ErrInvalidBundle, err)
	}
	return s, nil
}

func (r *reader) readNullableTstr() (*string, error) {
	b, err := r.peekByte()
	if err != nil {
		return nil, err
	}
	if b == cborNull {
		r.pos++
		return nil, nil
	}
	s, err := r.readTstr()
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *reader) readMapHeader(expectedLen uint64) error {
	m, n, err := r.readTypeAndArg()
	if err != nil {
		return err
	}
	if m != majorMap || n != expectedLen {
		return fmt.Errorf("%w: expected map(%d), got major=%d len=%d", ErrInvalidBundle, expectedLen, m, n)
	}
	return nil
}

func (r *reader) readArrayHeader(expectedLen uint64) error {
	m, n, err := r.readTypeAndArg()
	if err != nil {
		return err
	}
	if m != majorArray || n != expectedLen {
		return fmt.Errorf("%w: expected array(%d), got major=%d len=%d", ErrInvalidBundle, expectedLen, m, n)
	}
	return nil
}

func (r *reader) expectMapKey(expected uint64) error {
	k, err := r.readSafeUint()
	if err != nil {
		return err
	}
	if k != expected {
		return fmt.Errorf("%w: expected map key %d, got %d", ErrInvalidBundle, expected, k)
	}
	return nil
}
