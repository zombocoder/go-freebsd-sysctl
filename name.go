package sysctl

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zombocoder/go-freebsd-sysctl/internal/abi"
)

// ValidateName checks a dotted sysctl name without asking the kernel:
// non-empty, at most 1023 bytes and 24 components, valid UTF-8, no empty
// components, and no NUL, control, space or '=' characters. Characters
// that real names use, such as '%' in dev.em.0.%desc, are allowed.
func ValidateName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: empty name", ErrInvalid)
	}
	if len(name) > abi.MaxNameLen {
		return fmt.Errorf("%w: name of %d bytes is too long", ErrInvalid, len(name))
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("%w: name is not valid UTF-8", ErrInvalid)
	}
	for _, r := range name {
		if r == '=' || unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("%w: name contains %q", ErrInvalid, r)
		}
	}
	parts := strings.Split(name, ".")
	if len(parts) > abi.MaxName {
		return fmt.Errorf("%w: name has %d components (maximum %d)", ErrInvalid, len(parts), abi.MaxName)
	}
	for _, p := range parts {
		if p == "" {
			return fmt.Errorf("%w: name %q has an empty component", ErrInvalid, name)
		}
	}
	return nil
}

// ValidateMIB checks a numeric MIB: 1 to 24 non-negative components that
// fit in a C int.
func ValidateMIB(mib []int) error {
	if len(mib) == 0 || len(mib) > abi.MaxName {
		return fmt.Errorf("%w: MIB has %d components (1 to %d allowed)", ErrInvalid, len(mib), abi.MaxName)
	}
	for i, c := range mib {
		if c < 0 || c > math.MaxInt32 {
			return fmt.Errorf("%w: MIB component %d (%d) is out of range", ErrInvalid, i, c)
		}
	}
	return nil
}

func toInt32s(mib []int) []int32 {
	out := make([]int32, len(mib))
	for i, c := range mib {
		out[i] = int32(c)
	}
	return out
}

func toInts(mib []int32) []int {
	out := make([]int, len(mib))
	for i, c := range mib {
		out[i] = int(c)
	}
	return out
}

func hasPrefix(mib, prefix []int32) bool {
	if len(prefix) > len(mib) {
		return false
	}
	for i := range prefix {
		if mib[i] != prefix[i] {
			return false
		}
	}
	return true
}

// mibLess orders MIBs the way the kernel walks the tree.
func mibLess(a, b []int32) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}
