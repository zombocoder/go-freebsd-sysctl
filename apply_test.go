package sysctl_test

import (
	"encoding/binary"
	"errors"
	"syscall"
	"testing"

	"github.com/zombocoder/go-freebsd-sysctl"
	"github.com/zombocoder/go-freebsd-sysctl/sysctltest"
)

func statuses(r sysctl.ApplyResult) []sysctl.Status {
	var out []sysctl.Status
	for _, it := range r.Items {
		out = append(out, it.Status)
	}
	return out
}

func want(t *testing.T, r sysctl.ApplyResult, s ...sysctl.Status) {
	t.Helper()
	got := statuses(r)
	if len(got) != len(s) {
		t.Fatalf("statuses %v, want %v", got, s)
	}
	for i := range s {
		if got[i] != s[i] {
			t.Fatalf("statuses %v, want %v", got, s)
		}
	}
}

func intOf(t *testing.T, c *sysctl.Client, name string) int64 {
	t.Helper()
	n, err := c.GetInt(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestApplySuccess(t *testing.T) {
	c, tree := fixture(t)
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.maxfiles", Value: sysctl.IntValue(2048)},
		{Name: "net.inet.tcp.cc.algorithm", Value: sysctl.StringValue("cubic")},
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(536)}, // already so
	}, sysctl.ApplyOptions{Verify: true})
	if err != nil {
		t.Fatal(err)
	}
	want(t, res, sysctl.StatusApplied, sysctl.StatusApplied, sysctl.StatusUnchanged)
	if res.Items[0].Before.Int != 1024 || res.Items[0].After.Int != 2048 {
		t.Errorf("before/after %+v", res.Items[0])
	}
	if len(tree.Writes()) != 2 {
		t.Errorf("writes %v", tree.Writes())
	}
}

func TestApplyDryRunWritesNothing(t *testing.T) {
	c, tree := fixture(t)
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.maxfiles", Value: sysctl.IntValue(2048)},
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(536)},
	}, sysctl.ApplyOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	want(t, res, sysctl.StatusPlanned, sysctl.StatusUnchanged)
	if len(tree.Writes()) != 0 {
		t.Error("dry run wrote")
	}
}

func TestApplyPreflightRejectsWholeBatch(t *testing.T) {
	cases := map[string]struct {
		changes []sysctl.Change
		opts    sysctl.ApplyOptions
		err     error
	}{
		"duplicate": {[]sysctl.Change{
			{Name: "kern.maxfiles", Value: sysctl.IntValue(1)},
			{Name: "kern.maxfiles", Value: sysctl.IntValue(2)},
		}, sysctl.ApplyOptions{}, sysctl.ErrInvalid},
		"read-only": {[]sysctl.Change{
			{Name: "kern.maxfiles", Value: sysctl.IntValue(1)},
			{Name: "kern.ostype", Value: sysctl.StringValue("x")},
		}, sysctl.ApplyOptions{}, sysctl.ErrReadOnly},
		"overflow": {[]sysctl.Change{
			{Name: "kern.maxfiles", Value: sysctl.IntValue(1)},
			{Name: "hw.ncpu8", Value: sysctl.UintValue(300)},
		}, sysctl.ApplyOptions{}, sysctl.ErrInvalid},
		"expected mismatch": {[]sysctl.Change{
			{Name: "kern.maxfiles", Value: sysctl.IntValue(1)},
			{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460), Expected: ptr(sysctl.IntValue(1000))},
		}, sysctl.ApplyOptions{}, sysctl.ErrConflict},
		"additive without opt-in": {[]sysctl.Change{
			{Name: "net.inet.carp.demotion", Value: sysctl.IntValue(240)},
		}, sysctl.ApplyOptions{}, sysctl.ErrInvalid},
		"missing": {[]sysctl.Change{
			{Name: "kern.nope", Value: sysctl.IntValue(1)},
		}, sysctl.ApplyOptions{}, sysctl.ErrNotFound},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, tree := fixture(t)
			res, err := c.Apply(ctx, tc.changes, tc.opts)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			if errors.Is(err, sysctl.ErrPartialApply) || len(tree.Writes()) != 0 || res.Changed() {
				t.Fatalf("wrote despite preflight failure: %v", tree.Writes())
			}
			for _, it := range res.Items {
				if it.Status != sysctl.StatusSkipped {
					t.Fatalf("status %v", statuses(res))
				}
			}
		})
	}
}

func ptr(v sysctl.Value) *sysctl.Value { return &v }

func TestApplyExpectedMatches(t *testing.T) {
	c, _ := fixture(t)
	_, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.maxfiles", Value: sysctl.IntValue(5), Expected: ptr(sysctl.IntValue(1024))},
	}, sysctl.ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestApplyStopsOnConcurrentModification(t *testing.T) {
	c, tree := fixture(t)
	reads := 0
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpRead && name == "net.inet.tcp.mssdflt" {
			reads++
			if reads == 3 { // after validation, before the write
				tree.Put("net.inet.tcp.mssdflt", sysctltest.Encode(sysctl.KindInt, 1400))
			}
		}
		return nil
	})
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.maxfiles", Value: sysctl.IntValue(2048)},
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460)},
	}, sysctl.ApplyOptions{RollbackOnError: true})
	if !errors.Is(err, sysctl.ErrConflict) {
		t.Fatalf("err %v", err)
	}
	want(t, res, sysctl.StatusRolledBack, sysctl.StatusFailed)
	if intOf(t, c, "net.inet.tcp.mssdflt") != 1400 {
		t.Error("clobbered the other writer's value")
	}
	if intOf(t, c, "kern.maxfiles") != 1024 {
		t.Error("not rolled back")
	}
}

func TestApplyWriteFailureRollsBack(t *testing.T) {
	c, tree := fixture(t)
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpWrite && name == "net.inet.tcp.mssdflt" {
			return syscall.EINVAL
		}
		return nil
	})
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.maxfiles", Value: sysctl.IntValue(2048)},
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460)},
		{Name: "net.inet.tcp.cc.algorithm", Value: sysctl.StringValue("cubic")},
	}, sysctl.ApplyOptions{RollbackOnError: true})
	if !errors.Is(err, syscall.EINVAL) || errors.Is(err, sysctl.ErrPartialApply) {
		t.Fatalf("err %v", err)
	}
	want(t, res, sysctl.StatusRolledBack, sysctl.StatusFailed, sysctl.StatusSkipped)
	if intOf(t, c, "kern.maxfiles") != 1024 {
		t.Error("not rolled back")
	}
}

func TestApplyWithoutRollbackReportsPartial(t *testing.T) {
	c, tree := fixture(t)
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpWrite && name == "net.inet.tcp.mssdflt" {
			return syscall.EINVAL
		}
		return nil
	})
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.maxfiles", Value: sysctl.IntValue(2048)},
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460)},
	}, sysctl.ApplyOptions{})
	if !errors.Is(err, sysctl.ErrPartialApply) || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("err %v", err)
	}
	want(t, res, sysctl.StatusApplied, sysctl.StatusFailed)
}

func TestApplyVerifyCatchesClamp(t *testing.T) {
	c, tree := fixture(t)
	tree.SetWriteFilter(func(name string, data []byte) ([]byte, error) {
		if name == "net.inet.tcp.mssdflt" && binary.NativeEndian.Uint32(data) > 1000 {
			return sysctltest.Encode(sysctl.KindInt, 1000), nil // kernel clamps
		}
		return data, nil
	})
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.maxfiles", Value: sysctl.IntValue(2048)},
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460)},
	}, sysctl.ApplyOptions{Verify: true, RollbackOnError: true})
	if !errors.Is(err, sysctl.ErrConflict) {
		t.Fatalf("err %v", err)
	}
	want(t, res, sysctl.StatusRolledBack, sysctl.StatusRolledBack)
	if intOf(t, c, "net.inet.tcp.mssdflt") != 536 || intOf(t, c, "kern.maxfiles") != 1024 {
		t.Error("not restored")
	}
}

func TestApplyIndeterminate(t *testing.T) {
	c, tree := fixture(t)
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpWrite && name == "net.inet.tcp.mssdflt" {
			tree.Put(name, sysctltest.Encode(sysctl.KindInt, 777))
			return syscall.EIO
		}
		return nil
	})
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460)},
	}, sysctl.ApplyOptions{})
	if !errors.Is(err, sysctl.ErrIndeterminate) || !errors.Is(err, syscall.EIO) {
		t.Fatalf("err %v", err)
	}
	want(t, res, sysctl.StatusIndeterminate)
}

func TestApplyWriteErrorButValueTook(t *testing.T) {
	c, tree := fixture(t)
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpWrite && name == "net.inet.tcp.mssdflt" {
			tree.Put(name, sysctltest.Encode(sysctl.KindInt, 1460))
			return syscall.EINTR
		}
		return nil
	})
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460)},
	}, sysctl.ApplyOptions{})
	if err != nil {
		t.Fatalf("err %v", err)
	}
	want(t, res, sysctl.StatusApplied)
}

func TestApplyRollbackSkipsExternallyChanged(t *testing.T) {
	c, tree := fixture(t)
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpWrite && name == "net.inet.tcp.mssdflt" {
			tree.Put("kern.maxfiles", sysctltest.Encode(sysctl.KindInt, 9999)) // someone else
			return syscall.EINVAL
		}
		return nil
	})
	res, _ := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.maxfiles", Value: sysctl.IntValue(2048)},
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460)},
	}, sysctl.ApplyOptions{RollbackOnError: true})
	want(t, res, sysctl.StatusRollbackSkipped, sysctl.StatusFailed)
	if intOf(t, c, "kern.maxfiles") != 9999 {
		t.Error("rollback clobbered the external value")
	}
}

func TestApplyActionIsNotRolledBack(t *testing.T) {
	c, tree := fixture(t)
	tree.SetHook(func(op sysctltest.Op, name string) error {
		if op == sysctltest.OpWrite && name == "net.inet.tcp.mssdflt" {
			return syscall.EINVAL
		}
		return nil
	})
	res, _ := c.Apply(ctx, []sysctl.Change{
		{Name: "net.inet.carp.demotion", Value: sysctl.IntValue(240)},
		{Name: "net.inet.tcp.mssdflt", Value: sysctl.IntValue(1460)},
	}, sysctl.ApplyOptions{RollbackOnError: true, AllowNonReversible: true})
	want(t, res, sysctl.StatusRollbackSkipped, sysctl.StatusFailed)
	ws := tree.Writes()
	if len(ws) != 1 || ws[0].Name != "net.inet.carp.demotion" {
		t.Errorf("writes %v", ws)
	}
}

func TestApplyOpaqueNeedsOptIn(t *testing.T) {
	c, tree := fixture(t)
	tree.AddOpaque("kern.blob", []byte{0, 0}, rw)
	ch := []sysctl.Change{{Name: "kern.blob", Value: sysctl.OpaqueValue([]byte{1, 2})}}
	if _, err := c.Apply(ctx, ch, sysctl.ApplyOptions{}); !errors.Is(err, sysctl.ErrInvalid) {
		t.Fatalf("without opt-in: %v", err)
	}
	if _, err := c.Apply(ctx, ch, sysctl.ApplyOptions{AllowOpaqueWrite: true}); err != nil {
		t.Fatalf("with opt-in: %v", err)
	}
	if raw, _ := tree.Raw("kern.blob"); raw[1] != 2 {
		t.Errorf("blob %v", raw)
	}
}
