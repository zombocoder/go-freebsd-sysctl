//go:build freebsd

package abi

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// TestHeaderConstants is the ABI gate for this package: it compiles a C
// program against the installed <sys/sysctl.h> and <sys/syscall.h> and
// compares every constant with the Go value. It is the only place cgo-free
// code meets the headers. It needs the base system compiler (cc).
func TestHeaderConstants(t *testing.T) {
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("cc not installed")
	}
	consts := map[string]int64{
		"CTL_MAXNAME": MaxName, "CTL_SYSCTL": CtlSysctl,
		"CTL_SYSCTL_NAME": CtlSysctlName, "CTL_SYSCTL_NEXT": CtlSysctlNext,
		"CTL_SYSCTL_NAME2OID": CtlSysctlName2OID, "CTL_SYSCTL_OIDFMT": CtlSysctlOIDFmt,
		"CTL_SYSCTL_OIDDESCR": CtlSysctlOIDDescr, "CTL_SYSCTL_OIDLABEL": CtlSysctlOIDLabel,
		"CTL_SYSCTL_NEXTNOSKIP": CtlSysctlNextNoSkip,
		"CTLTYPE":               CtlTypeMask, "CTLTYPE_NODE": CtlTypeNode, "CTLTYPE_INT": CtlTypeInt,
		"CTLTYPE_STRING": CtlTypeString, "CTLTYPE_S64": CtlTypeS64, "CTLTYPE_OPAQUE": CtlTypeOpaque,
		"CTLTYPE_UINT": CtlTypeUint, "CTLTYPE_LONG": CtlTypeLong, "CTLTYPE_ULONG": CtlTypeULong,
		"CTLTYPE_U64": CtlTypeU64, "CTLTYPE_U8": CtlTypeU8, "CTLTYPE_U16": CtlTypeU16,
		"CTLTYPE_S8": CtlTypeS8, "CTLTYPE_S16": CtlTypeS16, "CTLTYPE_S32": CtlTypeS32,
		"CTLTYPE_U32": CtlTypeU32,
		"CTLFLAG_RD":  CtlFlagRD, "CTLFLAG_WR": CtlFlagWR, "CTLFLAG_DORMANT": CtlFlagDormant,
		"CTLFLAG_ANYBODY": CtlFlagAnybody, "CTLFLAG_SECURE": CtlFlagSecure,
		"CTLFLAG_PRISON": CtlFlagPrison, "CTLFLAG_DYN": CtlFlagDyn, "CTLFLAG_SKIP": CtlFlagSkip,
		"CTLMASK_SECURE": CtlMaskSecure, "CTLFLAG_TUN": CtlFlagTun, "CTLFLAG_MPSAFE": CtlFlagMPSafe,
		"CTLFLAG_VNET": CtlFlagVnet, "CTLFLAG_DYING": CtlFlagDying, "CTLFLAG_CAPRD": CtlFlagCapRD,
		"CTLFLAG_CAPWR": CtlFlagCapWR, "CTLFLAG_STATS": CtlFlagStats,
		"CTLFLAG_NOFETCH": CtlFlagNoFetch, "CTLFLAG_NEEDGIANT": CtlFlagNeedGiant,
		"CTLSHIFT_SECURE": CtlShiftSecure,
		"SYS___sysctl":    int64(syscall.SYS___SYSCTL),
		"sizeof(int)":     4,
		"sizeof(u_int)":   4,
	}
	var src bytes.Buffer
	src.WriteString("#include <sys/types.h>\n#include <sys/sysctl.h>\n#include <sys/syscall.h>\n#include <stdio.h>\nint main(void) {\n")
	for name := range consts {
		fmt.Fprintf(&src, "\tprintf(\"%%s %%lld\\n\", %q, (long long)(%s));\n", name, name)
	}
	src.WriteString("\treturn 0;\n}\n")

	dir := t.TempDir()
	c := filepath.Join(dir, "probe.c")
	bin := filepath.Join(dir, "probe")
	if err := os.WriteFile(c, src.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-std=c17", "-Wall", "-Werror", "-o", bin, c).CombinedOutput(); err != nil {
		t.Fatalf("compile probe: %v\n%s", err, out)
	}
	out, err := exec.Command(bin).Output()
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		name, val, _ := strings.Cut(sc.Text(), " ")
		got, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			t.Fatalf("probe line %q", sc.Text())
		}
		seen++
		if want := consts[name]; got != want {
			t.Errorf("%s: header %#x, Go %#x", name, got, want)
		}
	}
	if seen != len(consts) {
		t.Errorf("probe printed %d of %d constants", seen, len(consts))
	}
}
