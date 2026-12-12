package sysctl

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

// decodeValue builds a Value of kind from the exact bytes the kernel
// returned. Integer data must be a whole number of elements.
func decodeValue(kind Kind, raw []byte) (Value, error) {
	v := Value{Kind: kind, Raw: append([]byte{}, raw...)}
	switch {
	case kind.IsSigned():
		xs, err := decodeInts(kind, raw)
		if err != nil {
			return Value{}, err
		}
		if len(xs) == 1 {
			v.Int = xs[0]
		}
	case kind.IsInteger():
		xs, err := decodeUints(kind, raw)
		if err != nil {
			return Value{}, err
		}
		if len(xs) == 1 {
			v.Uint = xs[0]
		}
	case kind == KindString:
		if i := bytes.IndexByte(raw, 0); i >= 0 {
			v.Text = string(raw[:i])
		} else {
			v.Text = string(raw)
		}
	}
	return v, nil
}

func checkWidth(kind Kind, n int) (int, error) {
	w := kind.Width()
	if w == 0 {
		return 0, fmt.Errorf("%w: %s is not an integer kind", ErrInvalid, kind)
	}
	if n%w != 0 {
		return 0, fmt.Errorf("%w: %d bytes is not a whole number of %d-byte %s elements", ErrABI, n, w, kind)
	}
	return w, nil
}

func decodeInts(kind Kind, raw []byte) ([]int64, error) {
	w, err := checkWidth(kind, len(raw))
	if err != nil {
		return nil, err
	}
	out := make([]int64, len(raw)/w)
	for i := range out {
		b := raw[i*w:]
		switch w {
		case 1:
			out[i] = int64(int8(b[0]))
		case 2:
			out[i] = int64(int16(binary.NativeEndian.Uint16(b)))
		case 4:
			out[i] = int64(int32(binary.NativeEndian.Uint32(b)))
		case 8:
			out[i] = int64(binary.NativeEndian.Uint64(b))
		}
	}
	return out, nil
}

func decodeUints(kind Kind, raw []byte) ([]uint64, error) {
	w, err := checkWidth(kind, len(raw))
	if err != nil {
		return nil, err
	}
	out := make([]uint64, len(raw)/w)
	for i := range out {
		b := raw[i*w:]
		switch w {
		case 1:
			out[i] = uint64(b[0])
		case 2:
			out[i] = uint64(binary.NativeEndian.Uint16(b))
		case 4:
			out[i] = uint64(binary.NativeEndian.Uint32(b))
		case 8:
			out[i] = binary.NativeEndian.Uint64(b)
		}
	}
	return out, nil
}

func signedRange(w int) (int64, int64) {
	switch w {
	case 1:
		return math.MinInt8, math.MaxInt8
	case 2:
		return math.MinInt16, math.MaxInt16
	case 4:
		return math.MinInt32, math.MaxInt32
	}
	return math.MinInt64, math.MaxInt64
}

func unsignedMax(w int) uint64 {
	switch w {
	case 1:
		return math.MaxUint8
	case 2:
		return math.MaxUint16
	case 4:
		return math.MaxUint32
	}
	return math.MaxUint64
}

func putElem(b []byte, w int, x uint64) {
	switch w {
	case 1:
		b[0] = byte(x)
	case 2:
		binary.NativeEndian.PutUint16(b, uint16(x))
	case 4:
		binary.NativeEndian.PutUint32(b, uint32(x))
	case 8:
		binary.NativeEndian.PutUint64(b, x)
	}
}

func encodeInts(kind Kind, xs []int64) ([]byte, error) {
	if !kind.IsSigned() {
		return nil, fmt.Errorf("%w: %s is not a signed kind", ErrInvalid, kind)
	}
	w := kind.Width()
	lo, hi := signedRange(w)
	out := make([]byte, len(xs)*w)
	for i, x := range xs {
		if x < lo || x > hi {
			return nil, fmt.Errorf("%w: %d does not fit in %s", ErrInvalid, x, kind)
		}
		putElem(out[i*w:], w, uint64(x))
	}
	return out, nil
}

func encodeUints(kind Kind, xs []uint64) ([]byte, error) {
	if !kind.IsInteger() || kind.IsSigned() {
		return nil, fmt.Errorf("%w: %s is not an unsigned kind", ErrInvalid, kind)
	}
	w := kind.Width()
	hi := unsignedMax(w)
	out := make([]byte, len(xs)*w)
	for i, x := range xs {
		if x > hi {
			return nil, fmt.Errorf("%w: %d does not fit in %s", ErrInvalid, x, kind)
		}
		putElem(out[i*w:], w, x)
	}
	return out, nil
}

// encodeFor encodes v for writing to a node of kind target. Integers are
// converted between signed and unsigned only when the value fits; nothing
// is ever truncated. Opaque data is passed through only when allowOpaque.
func encodeFor(target Kind, v Value, allowOpaque bool) ([]byte, error) {
	switch {
	case target.IsInteger():
		if v.Raw != nil && v.Kind == target {
			if _, err := checkWidth(target, len(v.Raw)); err != nil {
				return nil, err
			}
			if len(v.Raw) == 0 {
				return nil, fmt.Errorf("%w: empty %s value", ErrInvalid, target)
			}
			return append([]byte(nil), v.Raw...), nil
		}
		if !v.Kind.IsInteger() {
			return nil, fmt.Errorf("%w: cannot write a %s value to a %s node", ErrInvalid, v.Kind, target)
		}
		if v.Len() != 1 {
			return nil, fmt.Errorf("%w: cannot convert a %d-element %s array to %s", ErrInvalid, v.Len(), v.Kind, target)
		}
		if v.Kind.IsSigned() {
			if target.IsSigned() {
				return encodeInts(target, []int64{v.Int})
			}
			if v.Int < 0 {
				return nil, fmt.Errorf("%w: %d does not fit in %s", ErrInvalid, v.Int, target)
			}
			return encodeUints(target, []uint64{uint64(v.Int)})
		}
		if target.IsSigned() {
			if v.Uint > math.MaxInt64 {
				return nil, fmt.Errorf("%w: %d does not fit in %s", ErrInvalid, v.Uint, target)
			}
			return encodeInts(target, []int64{int64(v.Uint)})
		}
		return encodeUints(target, []uint64{v.Uint})
	case target == KindString:
		if v.Kind != KindString {
			return nil, fmt.Errorf("%w: cannot write a %s value to a string node", ErrInvalid, v.Kind)
		}
		if bytes.IndexByte([]byte(v.Text), 0) >= 0 {
			return nil, fmt.Errorf("%w: string contains a NUL byte", ErrInvalid)
		}
		// sysctl(8) passes the string without its terminator.
		return []byte(v.Text), nil
	case target == KindOpaque:
		if !allowOpaque {
			return nil, fmt.Errorf("%w: opaque writes need an explicit opt-in", ErrInvalid)
		}
		if v.Kind != KindOpaque {
			return nil, fmt.Errorf("%w: cannot write a %s value to an opaque node", ErrInvalid, v.Kind)
		}
		return append([]byte(nil), v.Raw...), nil
	}
	return nil, fmt.Errorf("%w: %s nodes cannot be written", ErrInvalid, target)
}
