package abi

import (
	"encoding/binary"
	"errors"
	"testing"
)

func TestParseOIDFmt(t *testing.T) {
	b := binary.NativeEndian.AppendUint32(nil, CtlFlagRD|CtlFlagWR|CtlTypeInt)
	b = append(b, "I\x00junk"...)
	f, err := ParseOIDFmt(b)
	if err != nil || f.Type() != CtlTypeInt || f.Flags() != CtlFlagRD|CtlFlagWR || f.Format != "I" {
		t.Fatalf("%+v %v", f, err)
	}
	for _, bad := range [][]byte{nil, {1, 2, 3}, {1, 0, 0, 0}, {1, 0, 0, 0, 'I'}, {1, 0, 0, 0, 0xff, 0}} {
		if _, err := ParseOIDFmt(bad); !errors.Is(err, ErrMalformed) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

func TestDecodeMIB(t *testing.T) {
	var b []byte
	for _, v := range []uint32{1, 6, 300} {
		b = binary.NativeEndian.AppendUint32(b, v)
	}
	m, err := DecodeMIB(b)
	if err != nil || len(m) != 3 || m[2] != 300 {
		t.Fatalf("%v %v", m, err)
	}
	neg := binary.NativeEndian.AppendUint32(nil, 0xffffffff)
	for _, bad := range [][]byte{nil, {1, 2}, neg, make([]byte, 4*(MaxName+1))} {
		if _, err := DecodeMIB(bad); !errors.Is(err, ErrMalformed) {
			t.Errorf("%d bytes: %v", len(bad), err)
		}
	}
}

func TestMagicMIB(t *testing.T) {
	m, err := MagicMIB(CtlSysctlOIDFmt, []int32{1, 2})
	if err != nil || len(m) != 4 || m[0] != CtlSysctl || m[1] != CtlSysctlOIDFmt {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := MagicMIB(CtlSysctlNext, make([]int32, MaxName-1)); err == nil {
		t.Error("accepted over-long MIB")
	}
}

func FuzzParseOIDFmt(f *testing.F) {
	f.Add([]byte{2, 0, 0, 0x80, 'I', 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		fm, err := ParseOIDFmt(b)
		if err == nil && len(fm.Format) > len(b)-5 {
			t.Fatal("format longer than its buffer")
		}
	})
}

func FuzzDecodeMIB(f *testing.F) {
	f.Add([]byte{1, 0, 0, 0, 6, 0, 0, 0})
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := DecodeMIB(b)
		if err != nil {
			return
		}
		if len(m) == 0 || len(m) > MaxName || len(m)*4 != len(b) {
			t.Fatalf("bad MIB %v from %d bytes", m, len(b))
		}
		for _, c := range m {
			if c < 0 {
				t.Fatal("negative component")
			}
		}
	})
}
