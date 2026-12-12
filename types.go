package sysctl

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Kind is the data type of a sysctl node, decoded from its CTLTYPE.
type Kind uint8

// Kinds. Int, Uint, Long and ULong are the C types int, u_int, long and
// u_long of the running kernel; the sized kinds have a fixed width.
const (
	KindUnknown Kind = iota // a CTLTYPE this library does not know
	KindNode                // an interior node, or a node with its own handler
	KindInt
	KindUint
	KindLong
	KindULong
	KindInt8
	KindInt16
	KindInt32
	KindInt64
	KindUint8
	KindUint16
	KindUint32
	KindUint64
	KindString
	KindOpaque
)

var kindNames = [...]string{
	KindUnknown: "unknown",
	KindNode:    "node",
	KindInt:     "int",
	KindUint:    "uint",
	KindLong:    "long",
	KindULong:   "ulong",
	KindInt8:    "int8",
	KindInt16:   "int16",
	KindInt32:   "int32",
	KindInt64:   "int64",
	KindUint8:   "uint8",
	KindUint16:  "uint16",
	KindUint32:  "uint32",
	KindUint64:  "uint64",
	KindString:  "string",
	KindOpaque:  "opaque",
}

// String returns the lower-case name of the kind, as used in JSON.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "kind(" + strconv.Itoa(int(k)) + ")"
}

// ParseKind is the inverse of Kind.String.
func ParseKind(s string) (Kind, error) {
	for k, n := range kindNames {
		if n == s {
			return Kind(k), nil
		}
	}
	return KindUnknown, fmt.Errorf("%w: unknown kind %q", ErrInvalid, s)
}

// MarshalText implements encoding.TextMarshaler.
func (k Kind) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (k *Kind) UnmarshalText(b []byte) error {
	v, err := ParseKind(string(b))
	if err != nil {
		return err
	}
	*k = v
	return nil
}

// IsInteger reports whether the kind is any integer type.
func (k Kind) IsInteger() bool { return k >= KindInt && k <= KindUint64 }

// IsSigned reports whether the kind is a signed integer type.
func (k Kind) IsSigned() bool {
	switch k {
	case KindInt, KindLong, KindInt8, KindInt16, KindInt32, KindInt64:
		return true
	}
	return false
}

// Width returns the size in bytes of one element of an integer kind on
// the running platform, and 0 for every other kind.
func (k Kind) Width() int {
	switch k {
	case KindInt8, KindUint8:
		return 1
	case KindInt16, KindUint16:
		return 2
	case KindInt, KindUint, KindInt32, KindUint32:
		return 4
	case KindInt64, KindUint64:
		return 8
	case KindLong, KindULong:
		return strconv.IntSize / 8 // C long is the pointer width on FreeBSD
	}
	return 0
}

// Flags are the CTLFLAG bits of a node, with the same values as in
// <sys/sysctl.h>. They describe how the kernel registered the node; they
// are advisory and never by themselves an authorization to write.
type Flags uint32

// Flag bits.
const (
	FlagRead     Flags = 0x80000000 // CTLFLAG_RD
	FlagWrite    Flags = 0x40000000 // CTLFLAG_WR
	FlagDormant  Flags = 0x20000000 // CTLFLAG_DORMANT
	FlagAnybody  Flags = 0x10000000 // CTLFLAG_ANYBODY: any user may write
	FlagSecure   Flags = 0x08000000 // CTLFLAG_SECURE: write needs low securelevel
	FlagPrison   Flags = 0x04000000 // CTLFLAG_PRISON: jailed root may write
	FlagDynamic  Flags = 0x02000000 // CTLFLAG_DYN: may disappear at any time
	FlagSkip     Flags = 0x01000000 // CTLFLAG_SKIP: hidden from listings
	FlagTunable  Flags = 0x00080000 // CTLFLAG_TUN: default comes from loader(8)
	FlagMPSafe   Flags = 0x00040000 // CTLFLAG_MPSAFE
	FlagVnet     Flags = 0x00020000 // CTLFLAG_VNET: per-VNET value
	FlagDying    Flags = 0x00010000 // CTLFLAG_DYING
	FlagCapRead  Flags = 0x00008000 // CTLFLAG_CAPRD
	FlagCapWrite Flags = 0x00004000 // CTLFLAG_CAPWR
	FlagStats    Flags = 0x00002000 // CTLFLAG_STATS: a statistic, not a tunable
	FlagNoFetch  Flags = 0x00001000 // CTLFLAG_NOFETCH
)

// Readable reports CTLFLAG_RD.
func (f Flags) Readable() bool { return f&FlagRead != 0 }

// Writable reports CTLFLAG_WR.
func (f Flags) Writable() bool { return f&FlagWrite != 0 }

// Tunable reports CTLFLAG_TUN: the boot-time default is read from the
// loader environment (loader.conf), whether or not it is writable later.
func (f Flags) Tunable() bool { return f&FlagTunable != 0 }

// SecureLevel returns the securelevel above which a CTLFLAG_SECURE node
// refuses writes, and false if the node is not CTLFLAG_SECURE.
func (f Flags) SecureLevel() (int, bool) {
	if f&FlagSecure == 0 {
		return 0, false
	}
	return int((uint32(f) & 0x00F00000) >> 20), true
}

// Metadata describes one node of the sysctl tree.
type Metadata struct {
	Name        string `json:"name"`
	MIB         []int  `json:"mib"`
	Kind        Kind   `json:"kind"`
	Format      string `json:"format"`
	Description string `json:"description,omitempty"`
	Flags       Flags  `json:"flags"`
}

// Readable reports whether the node allows reads.
func (m Metadata) Readable() bool { return m.Flags.Readable() }

// Writable reports whether the node is registered as writable.
func (m Metadata) Writable() bool { return m.Flags.Writable() }

// Tunable reports whether the node takes its default from loader.conf.
func (m Metadata) Tunable() bool { return m.Flags.Tunable() }

// Width returns the element width of an integer node, 0 otherwise.
func (m Metadata) Width() int { return m.Kind.Width() }

// Value is a sysctl value.
//
// A read always fills Kind and Raw (a copy of the exact bytes the kernel
// returned). Integer reads that return exactly one element also fill Int
// (signed kinds) or Uint (unsigned kinds); use Ints or Uints for nodes
// that return arrays, such as kern.cp_time. String reads fill Text with
// the bytes before the first NUL.
//
// Values built for writing with Int, Uint, String or Opaque carry only the
// field for their kind; Set encodes them for the target node's actual
// kind and width, rejecting anything that does not fit.
type Value struct {
	Kind Kind
	Int  int64
	Uint uint64
	Text string
	Raw  []byte
}

// IntValue returns a value for writing a signed integer.
func IntValue(v int64) Value { return Value{Kind: KindInt64, Int: v} }

// UintValue returns a value for writing an unsigned integer.
func UintValue(v uint64) Value { return Value{Kind: KindUint64, Uint: v} }

// StringValue returns a value for writing a string.
func StringValue(s string) Value { return Value{Kind: KindString, Text: s} }

// OpaqueValue returns a value for writing raw bytes. Opaque writes are
// refused unless explicitly allowed (SetRaw, ApplyOptions.AllowOpaqueWrite).
func OpaqueValue(b []byte) Value {
	return Value{Kind: KindOpaque, Raw: append([]byte(nil), b...)}
}

// Len returns the number of elements of an integer value read from the
// kernel (len(Raw)/width), and 1 for a value built with IntValue or
// UintValue. It returns 0 for non-integer kinds.
func (v Value) Len() int {
	w := v.Kind.Width()
	if w == 0 {
		return 0
	}
	if v.Raw == nil {
		return 1
	}
	return len(v.Raw) / w
}

// Ints decodes every element of a signed integer value.
func (v Value) Ints() ([]int64, error) {
	if !v.Kind.IsSigned() {
		return nil, fmt.Errorf("%w: %s value is not signed", ErrInvalid, v.Kind)
	}
	if v.Raw == nil {
		return []int64{v.Int}, nil
	}
	return decodeInts(v.Kind, v.Raw)
}

// Uints decodes every element of an unsigned integer value.
func (v Value) Uints() ([]uint64, error) {
	if !v.Kind.IsInteger() || v.Kind.IsSigned() {
		return nil, fmt.Errorf("%w: %s value is not unsigned", ErrInvalid, v.Kind)
	}
	if v.Raw == nil {
		return []uint64{v.Uint}, nil
	}
	return decodeUints(v.Kind, v.Raw)
}

// Equal reports whether two values have the same kind and content.
func (v Value) Equal(o Value) bool {
	if v.Kind != o.Kind {
		return false
	}
	if v.Kind == KindString {
		return v.Text == o.Text
	}
	if v.Raw != nil && o.Raw != nil {
		return string(v.Raw) == string(o.Raw)
	}
	if v.Kind.IsInteger() && (v.Len() != 1 || o.Len() != 1) {
		return false
	}
	switch {
	case v.Kind.IsSigned():
		return v.Int == o.Int
	case v.Kind.IsInteger():
		return v.Uint == o.Uint
	case v.Kind == KindString:
		return v.Text == o.Text
	}
	return string(v.Raw) == string(o.Raw)
}

// String formats the value the way sysctl(8) prints it: integers in
// decimal (arrays separated by spaces), strings verbatim, opaque data as
// a byte count.
func (v Value) String() string {
	switch {
	case v.Kind.IsSigned():
		if xs, err := v.Ints(); err == nil && len(xs) != 1 {
			parts := make([]string, len(xs))
			for i, x := range xs {
				parts[i] = strconv.FormatInt(x, 10)
			}
			return strings.Join(parts, " ")
		}
		return strconv.FormatInt(v.Int, 10)
	case v.Kind.IsInteger():
		if xs, err := v.Uints(); err == nil && len(xs) != 1 {
			parts := make([]string, len(xs))
			for i, x := range xs {
				parts[i] = strconv.FormatUint(x, 10)
			}
			return strings.Join(parts, " ")
		}
		return strconv.FormatUint(v.Uint, 10)
	case v.Kind == KindString:
		return v.Text
	}
	return fmt.Sprintf("<%s, %d bytes>", v.Kind, len(v.Raw))
}

// valueJSON is the stable JSON form of a Value.
type valueJSON struct {
	Kind   Kind     `json:"kind"`
	Int    *int64   `json:"int,omitempty"`
	Uint   *uint64  `json:"uint,omitempty"`
	Ints   []int64  `json:"ints,omitempty"`
	Uints  []uint64 `json:"uints,omitempty"`
	Text   *string  `json:"text,omitempty"`
	Opaque []byte   `json:"opaque,omitempty"`
}

// MarshalJSON emits a stable form: the kind, and exactly one of int,
// uint, ints, uints, text or opaque (base64).
func (v Value) MarshalJSON() ([]byte, error) {
	j := valueJSON{Kind: v.Kind}
	switch {
	case v.Kind.IsSigned():
		xs, err := v.Ints()
		if err != nil {
			return nil, err
		}
		if len(xs) == 1 {
			j.Int = &xs[0]
		} else {
			j.Ints = xs
		}
	case v.Kind.IsInteger():
		xs, err := v.Uints()
		if err != nil {
			return nil, err
		}
		if len(xs) == 1 {
			j.Uint = &xs[0]
		} else {
			j.Uints = xs
		}
	case v.Kind == KindString:
		t := v.Text
		j.Text = &t
	default:
		j.Opaque = v.Raw
		if j.Opaque == nil {
			j.Opaque = []byte{}
		}
	}
	return json.Marshal(j)
}

// UnmarshalJSON accepts the form MarshalJSON emits. A single int or uint
// becomes a value for writing (no Raw); arrays keep their encoding in Raw.
func (v *Value) UnmarshalJSON(b []byte) error {
	var j valueJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	out := Value{Kind: j.Kind}
	set := 0
	if j.Int != nil {
		out.Int = *j.Int
		set++
	}
	if j.Uint != nil {
		out.Uint = *j.Uint
		set++
	}
	if j.Text != nil {
		out.Text = *j.Text
		set++
	}
	if j.Ints != nil {
		raw, err := encodeInts(j.Kind, j.Ints)
		if err != nil {
			return err
		}
		out.Raw = raw
		set++
	}
	if j.Uints != nil {
		raw, err := encodeUints(j.Kind, j.Uints)
		if err != nil {
			return err
		}
		out.Raw = raw
		set++
	}
	if j.Opaque != nil {
		out.Raw = j.Opaque
		set++
	}
	if set != 1 {
		return fmt.Errorf("%w: value JSON must carry exactly one of int, uint, ints, uints, text, opaque", ErrInvalid)
	}
	switch {
	case j.Int != nil || j.Ints != nil:
		if !j.Kind.IsSigned() {
			return fmt.Errorf("%w: int given for %s value", ErrInvalid, j.Kind)
		}
	case j.Uint != nil || j.Uints != nil:
		if !j.Kind.IsInteger() || j.Kind.IsSigned() {
			return fmt.Errorf("%w: uint given for %s value", ErrInvalid, j.Kind)
		}
	case j.Text != nil:
		if j.Kind != KindString {
			return fmt.Errorf("%w: text given for %s value", ErrInvalid, j.Kind)
		}
	default:
		if j.Kind != KindOpaque && j.Kind != KindUnknown {
			return fmt.Errorf("%w: opaque given for %s value", ErrInvalid, j.Kind)
		}
	}
	*v = out
	return nil
}

// Snapshot is a set of values read one after another. It is not atomic:
// each item has its own read time.
type Snapshot struct {
	Taken time.Time      `json:"taken"`
	Items []SnapshotItem `json:"items"`
}

// SnapshotItem is one value of a snapshot, or the error reading it.
type SnapshotItem struct {
	Name  string    `json:"name"`
	Kind  Kind      `json:"kind"`
	Value *Value    `json:"value,omitempty"`
	Error string    `json:"error,omitempty"`
	Err   error     `json:"-"`
	Read  time.Time `json:"read"`
}

// Get returns the item for name.
func (s Snapshot) Get(name string) (SnapshotItem, bool) {
	for _, it := range s.Items {
		if it.Name == name {
			return it, true
		}
	}
	return SnapshotItem{}, false
}

// Difference is one entry of Compare.
type Difference struct {
	Name   string `json:"name"`
	Before *Value `json:"before,omitempty"`
	After  *Value `json:"after,omitempty"`
	// Note explains a difference that is not a plain value change:
	// "added", "removed", "error before", "error after", "kind changed".
	Note string `json:"note,omitempty"`
}

// Compare returns the differences between two snapshots, in the order of
// the names in before followed by names only in after.
func Compare(before, after Snapshot) []Difference {
	var out []Difference
	seen := make(map[string]bool, len(before.Items))
	for _, b := range before.Items {
		seen[b.Name] = true
		a, ok := after.Get(b.Name)
		switch {
		case !ok:
			out = append(out, Difference{Name: b.Name, Before: b.Value, Note: "removed"})
		case b.Value == nil && a.Value == nil:
		case b.Value == nil:
			out = append(out, Difference{Name: b.Name, After: a.Value, Note: "error before"})
		case a.Value == nil:
			out = append(out, Difference{Name: b.Name, Before: b.Value, Note: "error after"})
		case b.Value.Kind != a.Value.Kind:
			out = append(out, Difference{Name: b.Name, Before: b.Value, After: a.Value, Note: "kind changed"})
		case !b.Value.Equal(*a.Value):
			out = append(out, Difference{Name: b.Name, Before: b.Value, After: a.Value})
		}
	}
	for _, a := range after.Items {
		if !seen[a.Name] {
			out = append(out, Difference{Name: a.Name, After: a.Value, Note: "added"})
		}
	}
	return out
}
