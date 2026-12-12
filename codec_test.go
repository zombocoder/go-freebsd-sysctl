package sysctl

import (
	"errors"
	"math"
	"strconv"
	"testing"
)

func TestCodecRoundTripExtrema(t *testing.T) {
	longMin, longMax := int64(math.MinInt32), int64(math.MaxInt32)
	if strconv.IntSize == 64 {
		longMin, longMax = math.MinInt64, math.MaxInt64
	}
	signed := map[Kind][2]int64{
		KindInt8: {math.MinInt8, math.MaxInt8}, KindInt16: {math.MinInt16, math.MaxInt16},
		KindInt32: {math.MinInt32, math.MaxInt32}, KindInt: {math.MinInt32, math.MaxInt32},
		KindInt64: {math.MinInt64, math.MaxInt64}, KindLong: {longMin, longMax},
	}
	for k, r := range signed {
		for _, x := range []int64{r[0], -1, 0, 1, r[1]} {
			b, err := encodeFor(k, IntValue(x), false)
			if err != nil {
				t.Fatalf("%s %d: %v", k, x, err)
			}
			if len(b) != k.Width() {
				t.Fatalf("%s: %d bytes", k, len(b))
			}
			v, err := decodeValue(k, b)
			if err != nil || v.Int != x || v.Len() != 1 {
				t.Fatalf("%s %d: got %+v, %v", k, x, v, err)
			}
		}
		if r[1] < math.MaxInt64 {
			if _, err := encodeFor(k, IntValue(r[1]+1), false); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s overflow: %v", k, err)
			}
			if _, err := encodeFor(k, IntValue(r[0]-1), false); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s underflow: %v", k, err)
			}
		}
	}
	unsigned := map[Kind]uint64{
		KindUint8: math.MaxUint8, KindUint16: math.MaxUint16, KindUint32: math.MaxUint32,
		KindUint: math.MaxUint32, KindUint64: math.MaxUint64, KindULong: unsignedMax(KindULong.Width()),
	}
	for k, hi := range unsigned {
		for _, x := range []uint64{0, 1, hi} {
			b, err := encodeFor(k, UintValue(x), false)
			if err != nil {
				t.Fatalf("%s %d: %v", k, x, err)
			}
			v, err := decodeValue(k, b)
			if err != nil || v.Uint != x {
				t.Fatalf("%s %d: got %+v, %v", k, x, v, err)
			}
		}
		if hi < math.MaxUint64 {
			if _, err := encodeFor(k, UintValue(hi+1), false); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s overflow: %v", k, err)
			}
		}
	}
}

func TestEncodeConversions(t *testing.T) {
	if _, err := encodeFor(KindUint, IntValue(-1), false); !errors.Is(err, ErrInvalid) {
		t.Errorf("negative into uint: %v", err)
	}
	if b, err := encodeFor(KindUint, IntValue(7), false); err != nil || len(b) != 4 {
		t.Errorf("int into uint: %v", err)
	}
	if _, err := encodeFor(KindInt64, UintValue(math.MaxUint64), false); !errors.Is(err, ErrInvalid) {
		t.Errorf("huge uint into int64: %v", err)
	}
	if _, err := encodeFor(KindInt, StringValue("1"), false); !errors.Is(err, ErrInvalid) {
		t.Errorf("string into int: %v", err)
	}
	if _, err := encodeFor(KindString, StringValue("a\x00b"), false); !errors.Is(err, ErrInvalid) {
		t.Errorf("NUL in string: %v", err)
	}
	if b, err := encodeFor(KindString, StringValue("abc"), false); err != nil || string(b) != "abc" {
		t.Errorf("string: %q %v", b, err)
	}
	if _, err := encodeFor(KindOpaque, OpaqueValue([]byte{1}), false); !errors.Is(err, ErrInvalid) {
		t.Errorf("opaque without opt-in: %v", err)
	}
	if b, err := encodeFor(KindOpaque, OpaqueValue([]byte{1, 2}), true); err != nil || len(b) != 2 {
		t.Errorf("opaque with opt-in: %v", err)
	}
	if _, err := encodeFor(KindNode, IntValue(1), true); !errors.Is(err, ErrInvalid) {
		t.Errorf("node: %v", err)
	}
	arr, _ := decodeValue(KindInt, make([]byte, 8))
	if _, err := encodeFor(KindLong, arr, false); !errors.Is(err, ErrInvalid) {
		t.Errorf("array conversion: %v", err)
	}
	if b, err := encodeFor(KindInt, arr, false); err != nil || len(b) != 8 {
		t.Errorf("same-kind array: %v", err)
	}
}

func TestDecodeMalformedWidth(t *testing.T) {
	for _, k := range []Kind{KindInt, KindInt16, KindUint64, KindLong} {
		if _, err := decodeValue(k, make([]byte, k.Width()+1)); !errors.Is(err, ErrABI) {
			t.Errorf("%s: %v", k, err)
		}
	}
	v, err := decodeValue(KindInt, make([]byte, 12))
	if err != nil || v.Len() != 3 {
		t.Fatalf("array: %+v %v", v, err)
	}
	xs, err := v.Ints()
	if err != nil || len(xs) != 3 {
		t.Fatalf("ints: %v %v", xs, err)
	}
	if _, err := v.Uints(); !errors.Is(err, ErrInvalid) {
		t.Errorf("uints of signed: %v", err)
	}
}

func TestDecodeString(t *testing.T) {
	for raw, want := range map[string]string{"FreeBSD\x00": "FreeBSD", "x": "x", "\x00": "", "": "", "a\x00junk": "a"} {
		v, err := decodeValue(KindString, []byte(raw))
		if err != nil || v.Text != want || string(v.Raw) != raw {
			t.Errorf("%q: %+v %v", raw, v, err)
		}
	}
}

func FuzzDecodeValue(f *testing.F) {
	f.Add(uint8(KindInt), []byte{1, 0, 0, 0})
	f.Add(uint8(KindString), []byte("abc\x00"))
	f.Add(uint8(KindUint64), []byte{1, 2, 3})
	f.Fuzz(func(t *testing.T, k uint8, raw []byte) {
		kind := Kind(k % 16)
		v, err := decodeValue(kind, raw)
		if err != nil {
			return
		}
		if string(v.Raw) != string(raw) {
			t.Fatal("raw not preserved")
		}
		if kind.IsInteger() {
			if _, err := encodeFor(kind, v, false); len(raw) > 0 && err != nil {
				t.Fatalf("re-encode %s: %v", kind, err)
			}
		}
	})
}
