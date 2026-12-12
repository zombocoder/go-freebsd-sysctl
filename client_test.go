package sysctl_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/zombocoder/go-freebsd-sysctl"
	"github.com/zombocoder/go-freebsd-sysctl/sysctltest"
)

const rw = sysctl.FlagRead | sysctl.FlagWrite

func fixture(t *testing.T, opts ...sysctl.Option) (*sysctl.Client, *sysctltest.Tree) {
	t.Helper()
	tree := sysctltest.New()
	tree.AddString("kern.ostype", "FreeBSD", sysctl.FlagRead)
	tree.AddInt("kern.maxfiles", sysctl.KindInt, 1024, rw)
	tree.Describe("kern.maxfiles", "Maximum number of files")
	tree.AddInt("kern.securelevel", sysctl.KindInt, -1, sysctl.FlagRead)
	tree.AddInts("kern.cp_time", sysctl.KindLong, []int64{1, 2, 3, 4, 5}, sysctl.FlagRead)
	tree.AddUint("hw.physmem", sysctl.KindULong, 1<<34, sysctl.FlagRead)
	tree.AddUint("hw.ncpu8", sysctl.KindUint8, 8, rw)
	tree.AddString("net.inet.tcp.cc.algorithm", "newreno", rw)
	tree.AddInt("net.inet.tcp.mssdflt", sysctl.KindInt, 536, rw)
	tree.AddInt("net.inet.tcp.hidden", sysctl.KindInt, 1, rw|sysctl.FlagSkip)
	tree.AddOpaque("kern.boottime", []byte{1, 2, 3, 4}, sysctl.FlagRead)
	tree.AddInt("net.inet.tcp.tunonly", sysctl.KindInt, 4, sysctl.FlagRead|sysctl.FlagTunable)
	tree.AddInt("net.inet.carp.demotion", sysctl.KindInt, 0, rw)
	c, err := sysctl.New(append([]sysctl.Option{sysctl.WithBackend(tree)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return c, tree
}

var ctx = context.Background()

func TestGetKinds(t *testing.T) {
	c, _ := fixture(t)
	if s, err := c.GetString(ctx, "kern.ostype"); err != nil || s != "FreeBSD" {
		t.Errorf("ostype %q %v", s, err)
	}
	if n, err := c.GetInt(ctx, "kern.securelevel"); err != nil || n != -1 {
		t.Errorf("securelevel %d %v", n, err)
	}
	if n, err := c.GetUint(ctx, "hw.physmem"); err != nil || n != 1<<34 {
		t.Errorf("physmem %d %v", n, err)
	}
	if n, err := c.GetUint(ctx, "hw.ncpu8"); err != nil || n != 8 {
		t.Errorf("ncpu8 %d %v", n, err)
	}
	v, err := c.Get(ctx, "kern.cp_time")
	if err != nil || v.Len() != 5 {
		t.Fatalf("cp_time %+v %v", v, err)
	}
	if xs, _ := v.Ints(); xs[4] != 5 {
		t.Errorf("cp_time %v", xs)
	}
	if _, err := c.GetInt(ctx, "kern.cp_time"); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("GetInt of array: %v", err)
	}
	if _, err := c.GetString(ctx, "kern.maxfiles"); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("GetString of int: %v", err)
	}
	o, err := c.Get(ctx, "kern.boottime")
	if err != nil || o.Kind != sysctl.KindOpaque || len(o.Raw) != 4 {
		t.Errorf("opaque %+v %v", o, err)
	}
	if _, err := c.Get(ctx, "kern"); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("node: %v", err)
	}
	mib, err := c.Resolve(ctx, "kern.maxfiles")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := c.GetMIB(ctx, mib); err != nil || v.Int != 1024 {
		t.Errorf("GetMIB %+v %v", v, err)
	}
	if raw, err := c.GetRaw(ctx, "kern.ostype"); err != nil || string(raw) != "FreeBSD\x00" {
		t.Errorf("GetRaw %q %v", raw, err)
	}
}

func TestErrorsKeepErrno(t *testing.T) {
	c, tree := fixture(t)
	_, err := c.Get(ctx, "kern.nope")
	if !errors.Is(err, sysctl.ErrNotFound) || !errors.Is(err, syscall.ENOENT) {
		t.Errorf("not found: %v", err)
	}
	var op *sysctl.OpError
	if !errors.As(err, &op) || op.Op != "get" || op.Name != "kern.nope" {
		t.Errorf("OpError: %#v", err)
	}
	if ok, err := c.Exists(ctx, "kern.nope"); ok || err != nil {
		t.Errorf("Exists: %v %v", ok, err)
	}
	if ok, err := c.Exists(ctx, "kern.ostype"); !ok || err != nil {
		t.Errorf("Exists: %v %v", ok, err)
	}
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpWrite {
			return syscall.EPERM
		}
		return nil
	})
	err = c.SetInt(ctx, "kern.maxfiles", 1)
	if !errors.Is(err, sysctl.ErrPermission) || !errors.Is(err, syscall.EPERM) {
		t.Errorf("permission: %v", err)
	}
	if err := c.SetString(ctx, "kern.ostype", "x"); !errors.Is(err, sysctl.ErrReadOnly) {
		t.Errorf("read-only: %v", err)
	}
	if _, err := c.Get(ctx, "kern..x"); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("bad name: %v", err)
	}
}

func TestSet(t *testing.T) {
	c, tree := fixture(t)
	if err := c.SetInt(ctx, "kern.maxfiles", 4096); err != nil {
		t.Fatal(err)
	}
	if n, _ := c.GetInt(ctx, "kern.maxfiles"); n != 4096 {
		t.Errorf("maxfiles %d", n)
	}
	if err := c.SetUint(ctx, "hw.ncpu8", 256); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("uint8 overflow: %v", err)
	}
	if err := c.SetInt(ctx, "kern.maxfiles", 1<<40); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("int overflow: %v", err)
	}
	if err := c.SetString(ctx, "net.inet.tcp.cc.algorithm", "cubic"); err != nil {
		t.Fatal(err)
	}
	if s, _ := c.GetString(ctx, "net.inet.tcp.cc.algorithm"); s != "cubic" {
		t.Errorf("cc %q", s)
	}
	if got := len(tree.Writes()); got != 2 {
		t.Errorf("%d writes, want 2", got)
	}
}

func TestReadRetriesWhenValueGrows(t *testing.T) {
	c, tree := fixture(t, sysctl.WithRetries(2))
	reads := 0
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpRead && name == "kern.boottime" {
			reads++
			if reads == 2 { // between sizing and reading, grow it
				tree.Put("kern.boottime", make([]byte, 64))
			}
		}
		return nil
	})
	v, err := c.Get(ctx, "kern.boottime")
	if err != nil || len(v.Raw) != 64 {
		t.Fatalf("got %d bytes, %v", len(v.Raw), err)
	}

	// Growing every time exhausts the retries.
	n := 4
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpRead && name == "kern.boottime" {
			n++
			tree.Put("kern.boottime", make([]byte, n*8))
		}
		return nil
	})
	if _, err := c.Get(ctx, "kern.boottime"); !errors.Is(err, sysctl.ErrLimit) {
		t.Errorf("endless growth: %v", err)
	}
}

func TestMaxResponseBytes(t *testing.T) {
	c, _ := fixture(t, sysctl.WithMaxResponseBytes(4))
	if _, err := c.Get(ctx, "kern.ostype"); !errors.Is(err, sysctl.ErrLimit) {
		t.Errorf("limit: %v", err)
	}
}

func TestDescribe(t *testing.T) {
	c, _ := fixture(t)
	md, err := c.Describe(ctx, "kern.maxfiles")
	if err != nil {
		t.Fatal(err)
	}
	if md.Kind != sysctl.KindInt || !md.Writable() || md.Description != "Maximum number of files" || md.Width() != 4 || md.Format != "I" {
		t.Errorf("%+v", md)
	}
	md2, err := c.DescribeMIB(ctx, md.MIB)
	if err != nil || md2.Name != "kern.maxfiles" {
		t.Errorf("DescribeMIB %+v %v", md2, err)
	}
	if md, _ := c.Describe(ctx, "net.inet.tcp.tunonly"); !md.Tunable() || md.Writable() {
		t.Errorf("tunable %+v", md)
	}
}

func names(mds []sysctl.Metadata) []string {
	var out []string
	for _, m := range mds {
		out = append(out, m.Name)
	}
	return out
}

func TestList(t *testing.T) {
	c, tree := fixture(t)
	got, err := c.List(ctx, "net.inet.tcp")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"net.inet.tcp.cc.algorithm", "net.inet.tcp.mssdflt", "net.inet.tcp.tunonly"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", names(got), want)
	}
	for i := range want {
		if got[i].Name != want[i] {
			t.Fatalf("got %v, want %v", names(got), want)
		}
	}
	if got, err := c.List(ctx, "kern.ostype"); err != nil || len(got) != 1 || got[0].Name != "kern.ostype" {
		t.Errorf("leaf prefix: %v %v", names(got), err)
	}
	all, err := c.List(ctx, "")
	if err != nil || len(all) != 11 {
		t.Errorf("whole tree: %d %v %v", len(all), names(all), err)
	}

	// A node that disappears mid-walk is skipped.
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpFormat && name == "net.inet.tcp.mssdflt" {
			return syscall.ENOENT
		}
		return nil
	})
	got, err = c.List(ctx, "net.inet.tcp")
	if err != nil || len(got) != 2 {
		t.Errorf("vanishing: %v %v", names(got), err)
	}

	// Other errors return the partial list.
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpFormat && name == "net.inet.tcp.mssdflt" {
			return syscall.EIO
		}
		return nil
	})
	got, err = c.List(ctx, "net.inet.tcp")
	if !errors.Is(err, syscall.EIO) || len(got) != 1 {
		t.Errorf("partial: %v %v", names(got), err)
	}
}

func TestListLimitsAndCancel(t *testing.T) {
	c, _ := fixture(t, sysctl.WithMaxNodes(2))
	got, err := c.List(ctx, "")
	if !errors.Is(err, sysctl.ErrLimit) || len(got) != 2 {
		t.Errorf("limit: %v %v", names(got), err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.List(cctx, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
}

// stuck returns the same OID forever from Next.
type stuck struct{ *sysctltest.Tree }

func (s stuck) Next(mib []int32, noSkip bool) ([]int32, error) { return []int32{1, 1}, nil }

func TestListRejectsNonProgress(t *testing.T) {
	tree := sysctltest.New()
	tree.AddInt("a.b", sysctl.KindInt, 1, rw)
	c, _ := sysctl.New(sysctl.WithBackend(stuck{tree}))
	_, err := c.List(ctx, "")
	if !errors.Is(err, sysctl.ErrABI) {
		t.Errorf("non-progress: %v", err)
	}
}

func TestSnapshotCompare(t *testing.T) {
	c, tree := fixture(t)
	names := []string{"kern.maxfiles", "net.inet.tcp.cc.algorithm", "kern.nope"}
	a, err := c.Snapshot(ctx, names)
	if err != nil {
		t.Fatal(err)
	}
	if it, _ := a.Get("kern.nope"); !errors.Is(it.Err, sysctl.ErrNotFound) || it.Value != nil {
		t.Errorf("missing item %+v", it)
	}
	tree.Put("kern.maxfiles", sysctltest.Encode(sysctl.KindInt, 9))
	b, _ := c.Snapshot(ctx, names)
	d := sysctl.Compare(a, b)
	if len(d) != 1 || d[0].Name != "kern.maxfiles" || d[0].After.Int != 9 {
		t.Errorf("diff %+v", d)
	}
}

func TestClosed(t *testing.T) {
	c, _ := fixture(t)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal("second close:", err)
	}
	if _, err := c.Get(ctx, "kern.ostype"); !errors.Is(err, sysctl.ErrClosed) {
		t.Errorf("after close: %v", err)
	}
}

func TestConcurrentReads(t *testing.T) {
	c, _ := fixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if _, err := c.Get(ctx, "kern.cp_time"); err != nil {
					t.Error(err)
					return
				}
				if _, err := c.List(ctx, "net"); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestNewWithoutBackend(t *testing.T) {
	if _, err := sysctl.New(sysctl.WithBackend(nil)); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("nil backend: %v", err)
	}
	if _, err := sysctl.New(sysctl.WithMaxNodes(0)); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("zero nodes: %v", err)
	}
}

func TestListWithSkippedAndNodes(t *testing.T) {
	c, tree := fixture(t)
	tree.AddInt("net.inet.tcp.alias.sub", sysctl.KindInt, 1, rw)
	tree.AddRaw("net.inet.tcp.alias", sysctl.KindNode, sysctl.FlagRead|sysctl.FlagSkip, nil)
	plain, _ := c.List(ctx, "net.inet.tcp")
	for _, m := range plain {
		if strings.Contains(m.Name, "hidden") || strings.Contains(m.Name, "alias") {
			t.Errorf("List returned skipped %s", m.Name)
		}
	}
	sk, err := c.ListWith(ctx, "net.inet.tcp", sysctl.ListOptions{IncludeSkipped: true})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(names(sk), " ")
	if !strings.Contains(got, "net.inet.tcp.hidden") || !strings.Contains(got, "net.inet.tcp.alias.sub") || strings.Contains(got, "net.inet.tcp.cc ") || strings.HasSuffix(got, "net.inet.tcp.cc") {
		t.Errorf("IncludeSkipped: %s", got)
	}
	nodes, _ := c.ListWith(ctx, "net.inet.tcp", sysctl.ListOptions{IncludeNodes: true})
	got = strings.Join(names(nodes), " ")
	if !strings.Contains(got, "net.inet.tcp.cc net.inet.tcp.cc.algorithm") || strings.Contains(got, "hidden") || strings.Contains(got, "alias") {
		t.Errorf("IncludeNodes: %s", got)
	}
}
