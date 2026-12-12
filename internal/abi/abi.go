// Package abi holds the FreeBSD sysctl ABI: the constants from
// <sys/sysctl.h> and checked decoders for the byte formats the kernel's
// CTL_SYSCTL "magic" nodes return.
//
// Every constant here is compared against the installed header by
// TestHeaderConstants on FreeBSD (see probe_freebsd_test.go). Nothing in
// this package touches the system, so it builds and is tested on any OS.
package abi

import (
	"encoding/binary"
	"errors"
	"fmt"
	"unicode/utf8"
)

// MaxName is CTL_MAXNAME, the largest number of components in a MIB.
const MaxName = 24

// MaxNameLen bounds a dotted name. The kernel's NAME2OID handler rejects
// names of MAXPATHLEN bytes or more with ENAMETOOLONG.
const MaxNameLen = 1023

// CTL_SYSCTL and its "magic" second-level selectors.
const (
	CtlSysctl            = 0
	CtlSysctlName        = 1
	CtlSysctlNext        = 2
	CtlSysctlName2OID    = 3
	CtlSysctlOIDFmt      = 4
	CtlSysctlOIDDescr    = 5
	CtlSysctlOIDLabel    = 6
	CtlSysctlNextNoSkip  = 7
	CtlSysctlMagicLength = 2 // components prepended to the target OID
)

// CTLTYPE values (the low four bits of an OID's kind).
const (
	CtlTypeMask   = 0xf
	CtlTypeNode   = 1
	CtlTypeInt    = 2
	CtlTypeString = 3
	CtlTypeS64    = 4
	CtlTypeOpaque = 5
	CtlTypeUint   = 6
	CtlTypeLong   = 7
	CtlTypeULong  = 8
	CtlTypeU64    = 9
	CtlTypeU8     = 0xa
	CtlTypeU16    = 0xb
	CtlTypeS8     = 0xc
	CtlTypeS16    = 0xd
	CtlTypeS32    = 0xe
	CtlTypeU32    = 0xf
)

// CTLFLAG values (the high bits of an OID's kind).
const (
	CtlFlagRD        = 0x80000000
	CtlFlagWR        = 0x40000000
	CtlFlagDormant   = 0x20000000
	CtlFlagAnybody   = 0x10000000
	CtlFlagSecure    = 0x08000000
	CtlFlagPrison    = 0x04000000
	CtlFlagDyn       = 0x02000000
	CtlFlagSkip      = 0x01000000
	CtlMaskSecure    = 0x00F00000
	CtlFlagTun       = 0x00080000
	CtlFlagMPSafe    = 0x00040000
	CtlFlagVnet      = 0x00020000
	CtlFlagDying     = 0x00010000
	CtlFlagCapRD     = 0x00008000
	CtlFlagCapWR     = 0x00004000
	CtlFlagStats     = 0x00002000
	CtlFlagNoFetch   = 0x00001000
	CtlFlagNeedGiant = 0x00000800
	CtlShiftSecure   = 20
)

// ErrMalformed reports a kernel response that does not have the expected
// shape. Callers wrap it into the public ErrABI.
var ErrMalformed = errors.New("malformed sysctl response")

// OIDFmt is the decoded reply of CTL_SYSCTL_OIDFMT: a native u_int kind
// followed by a NUL-terminated format string.
type OIDFmt struct {
	Kind   uint32
	Format string
}

// Type returns the CTLTYPE bits of the kind.
func (f OIDFmt) Type() uint32 { return f.Kind & CtlTypeMask }

// Flags returns the CTLFLAG bits of the kind.
func (f OIDFmt) Flags() uint32 { return f.Kind &^ CtlTypeMask }

// ParseOIDFmt decodes a CTL_SYSCTL_OIDFMT reply. The format string must be
// NUL-terminated inside the buffer and be valid UTF-8.
func ParseOIDFmt(b []byte) (OIDFmt, error) {
	if len(b) < 4 {
		return OIDFmt{}, fmt.Errorf("%w: oidfmt reply of %d bytes", ErrMalformed, len(b))
	}
	kind := binary.NativeEndian.Uint32(b[:4])
	s, err := CString(b[4:])
	if err != nil {
		return OIDFmt{}, fmt.Errorf("oidfmt format: %w", err)
	}
	return OIDFmt{Kind: kind, Format: s}, nil
}

// CString returns the bytes of b up to the first NUL, which must exist.
// The result must be valid UTF-8 (names, formats and descriptions are).
func CString(b []byte) (string, error) {
	for i, c := range b {
		if c == 0 {
			if !utf8.Valid(b[:i]) {
				return "", fmt.Errorf("%w: string is not valid UTF-8", ErrMalformed)
			}
			return string(b[:i]), nil
		}
	}
	return "", fmt.Errorf("%w: string of %d bytes has no NUL terminator", ErrMalformed, len(b))
}

// DecodeMIB decodes a reply that is an array of native C ints (NAME2OID,
// NEXT). It rejects lengths that are not a whole number of ints, empty or
// over-long MIBs, and negative components.
func DecodeMIB(b []byte) ([]int32, error) {
	if len(b)%4 != 0 {
		return nil, fmt.Errorf("%w: MIB reply of %d bytes is not a whole number of ints", ErrMalformed, len(b))
	}
	n := len(b) / 4
	if n == 0 || n > MaxName {
		return nil, fmt.Errorf("%w: MIB reply has %d components", ErrMalformed, n)
	}
	mib := make([]int32, n)
	for i := range mib {
		v := int32(binary.NativeEndian.Uint32(b[i*4:]))
		if v < 0 {
			return nil, fmt.Errorf("%w: MIB component %d is negative (%d)", ErrMalformed, i, v)
		}
		mib[i] = v
	}
	return mib, nil
}

// MagicMIB returns {CTL_SYSCTL, selector, oid...}, the MIB used to ask the
// kernel about oid. It fails if the result would exceed MaxName.
func MagicMIB(selector int32, oid []int32) ([]int32, error) {
	if len(oid)+CtlSysctlMagicLength > MaxName {
		return nil, fmt.Errorf("MIB of %d components is too long for a metadata query", len(oid))
	}
	m := make([]int32, 0, len(oid)+CtlSysctlMagicLength)
	m = append(m, CtlSysctl, selector)
	return append(m, oid...), nil
}
