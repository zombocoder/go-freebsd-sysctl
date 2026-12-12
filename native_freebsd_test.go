//go:build freebsd

package sysctl_test

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/zombocoder/go-freebsd-sysctl"
)

// These tests read the running kernel and compare with sysctl(8), which
// serves only as a test oracle. They need no privileges and change nothing.

func oracle(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("/sbin/sysctl", args...).Output()
	if err != nil {
		t.Fatalf("sysctl %v: %v", args, err)
	}
	return strings.TrimSuffix(string(out), "\n")
}

func nativeClient(t *testing.T) *sysctl.Client {
	t.Helper()
	c, err := sysctl.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestNativeMatchesOracle(t *testing.T) {
	c := nativeClient(t)
	for _, name := range []string{"kern.ostype", "kern.osrelease", "hw.machine", "hw.ncpu", "hw.physmem",
		"kern.maxfiles", "kern.ipc.somaxconn", "net.inet.tcp.mssdflt", "vm.stats.vm.v_page_count", "kern.hz"} {
		v, err := c.Get(ctx, name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got, want := v.String(), oracle(t, "-n", name); got != want {
			t.Errorf("%s: got %q, sysctl(8) says %q", name, got, want)
		}
	}
}

func TestNativeArray(t *testing.T) {
	c := nativeClient(t)
	v, err := c.Get(ctx, "kern.cp_time")
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != sysctl.KindLong || v.Len() != 5 {
		t.Fatalf("kern.cp_time: %s with %d elements", v.Kind, v.Len())
	}
}

func TestNativeDescribe(t *testing.T) {
	c := nativeClient(t)
	md, err := c.Describe(ctx, "kern.maxfiles")
	if err != nil {
		t.Fatal(err)
	}
	if md.Kind != sysctl.KindInt || !md.Readable() || !md.Writable() {
		t.Errorf("kern.maxfiles: %+v", md)
	}
	if want := oracle(t, "-nd", "kern.maxfiles"); md.Description != want {
		t.Errorf("description %q, sysctl(8) says %q", md.Description, want)
	}
	if got, want := oracle(t, "-Nt", "kern.maxfiles"), "kern.maxfiles: integer"; got != want {
		t.Logf("oracle type line %q", got)
	}
	ro, err := c.Describe(ctx, "kern.ostype")
	if err != nil || ro.Writable() || ro.Kind != sysctl.KindString {
		t.Errorf("kern.ostype: %+v %v", ro, err)
	}
	tun, err := c.Describe(ctx, "kern.ipc.nmbclusters")
	if err != nil || !tun.Tunable() {
		t.Errorf("kern.ipc.nmbclusters: %+v %v", tun, err)
	}
	mib, err := c.Resolve(ctx, "kern.ostype")
	if err != nil || len(mib) != 2 || mib[0] != 1 || mib[1] != 1 { // CTL_KERN, KERN_OSTYPE
		t.Errorf("kern.ostype MIB %v %v", mib, err)
	}
}

func TestNativeListMatchesOracle(t *testing.T) {
	c := nativeClient(t)
	// sysctl -N walks with CTL_SYSCTL_NEXTNOSKIP: every node, skipped or
	// interior. That is exactly ListWith(IncludeSkipped, IncludeNodes).
	want := strings.Split(oracle(t, "-N", "kern.ipc"), "\n")
	all, err := c.ListWith(ctx, "kern.ipc", sysctl.ListOptions{IncludeSkipped: true, IncludeNodes: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(want) {
		t.Fatalf("ListWith has %d nodes, sysctl -N %d", len(all), len(want))
	}
	for i := range want {
		if all[i].Name != want[i] {
			t.Fatalf("node %d: %s, sysctl -N says %s", i, all[i].Name, want[i])
		}
	}

	// List (like sysctl -a) leaves out interior and CTLFLAG_SKIP nodes.
	leaves, err := c.List(ctx, "kern.ipc")
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, m := range leaves {
		if !strings.HasPrefix(m.Name, "kern.ipc.") || m.Flags&sysctl.FlagSkip != 0 {
			t.Errorf("List returned %s (%#x)", m.Name, uint32(m.Flags))
		}
		have[m.Name] = true
	}
	for i, m := range all {
		if have[m.Name] {
			continue
		}
		interior := m.Kind == sysctl.KindNode && i+1 < len(all) && strings.HasPrefix(all[i+1].Name, m.Name+".")
		if !interior && m.Flags&sysctl.FlagSkip == 0 {
			t.Errorf("List misses %s, which is neither interior nor skipped", m.Name)
		}
	}
	if _, ok := have["kern.ipc.somaxconn"]; ok {
		t.Error("kern.ipc.somaxconn is CTLFLAG_SKIP and must not be listed")
	}
}

func TestNativeWholeTreeTerminates(t *testing.T) {
	c := nativeClient(t)
	all, err := c.List(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 1000 {
		t.Errorf("only %d nodes", len(all))
	}
}

func TestNativeRawMIBWithArguments(t *testing.T) {
	c := nativeClient(t)
	mib, err := c.Resolve(ctx, "kern.proc.pid")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.GetRawMIB(ctx, append(mib, os.Getpid()))
	if err != nil || len(raw) == 0 {
		t.Fatalf("kern.proc.pid.%d: %d bytes, %v", os.Getpid(), len(raw), err)
	}
}

func TestNativeErrors(t *testing.T) {
	c := nativeClient(t)
	_, err := c.Get(ctx, "kern.no_such_node_here")
	if !errors.Is(err, sysctl.ErrNotFound) || !errors.Is(err, syscall.ENOENT) {
		t.Errorf("missing: %v", err)
	}
	if err := c.SetString(ctx, "kern.ostype", "x"); !errors.Is(err, sysctl.ErrReadOnly) {
		t.Errorf("read-only: %v", err)
	}
	if os.Getuid() != 0 {
		n, _ := c.GetInt(ctx, "kern.maxfiles")
		if err := c.SetInt(ctx, "kern.maxfiles", n); !errors.Is(err, sysctl.ErrPermission) {
			t.Errorf("unprivileged write: %v", err)
		}
	}
	if _, err := c.GetInt(ctx, "kern.maxfiles"); err != nil {
		t.Error(err)
	}
	if n, err := c.GetInt(ctx, "hw.ncpu"); err != nil || strconv.FormatInt(n, 10) != oracle(t, "-n", "hw.ncpu") {
		t.Errorf("hw.ncpu %d %v", n, err)
	}
}

func BenchmarkNativeGetInt(b *testing.B) {
	c, err := sysctl.New()
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := c.GetInt(ctx, "kern.maxfiles"); err != nil {
			b.Fatal(err)
		}
	}
}
