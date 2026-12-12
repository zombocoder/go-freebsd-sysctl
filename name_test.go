package sysctl

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	good := []string{"kern.ostype", "dev.em.0.%desc", "net.inet.tcp.cc.algorithm", "a", "hw.machine_arch"}
	for _, n := range good {
		if err := ValidateName(n); err != nil {
			t.Errorf("%q: %v", n, err)
		}
	}
	bad := []string{"", ".", "kern.", ".kern", "kern..ostype", "kern.os type", "kern.ostype=1",
		"kern\x00ostype", "kern.\n", strings.Repeat("a", 1024), strings.Repeat("a.", 24) + "a", "\xff"}
	for _, n := range bad {
		if err := ValidateName(n); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", n, err)
		}
	}
}

func TestValidateMIB(t *testing.T) {
	if err := ValidateMIB([]int{1, 1}); err != nil {
		t.Error(err)
	}
	for _, m := range [][]int{nil, {}, {-1}, {math.MaxInt32 + 1}, make([]int, 25)} {
		if err := ValidateMIB(m); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", m, err)
		}
	}
}

func FuzzValidateName(f *testing.F) {
	f.Add("kern.ostype")
	f.Add("a..b")
	f.Fuzz(func(t *testing.T, s string) {
		if ValidateName(s) != nil {
			return
		}
		if strings.ContainsAny(s, "= \n\x00") || strings.Contains(s, "..") || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") {
			t.Fatalf("accepted %q", s)
		}
	})
}
