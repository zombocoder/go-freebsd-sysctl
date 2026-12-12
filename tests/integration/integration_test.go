//go:build freebsd && integration

// Package integration writes real sysctl values as root. It only touches
// harmless knobs (kern.logsigexit, kern.corefile) and restores them, even
// when a test fails. Never run it on a production machine.
package integration

import (
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/zombocoder/go-freebsd-sysctl"
)

var ctx = context.Background()

func client(t *testing.T) *sysctl.Client {
	t.Helper()
	if os.Getuid() != 0 {
		t.Skip("integration tests need root")
	}
	c, err := sysctl.New()
	if err != nil {
		t.Fatal(err)
	}
	// Restore every knob these tests may touch.
	snap, err := c.Snapshot(ctx, []string{"kern.logsigexit", "kern.corefile", "net.inet.tcp.cc.algorithm"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, it := range snap.Items {
			if it.Value == nil {
				continue
			}
			v := *it.Value
			if it.Kind == sysctl.KindString {
				v = sysctl.StringValue(v.Text)
			}
			if err := c.Set(ctx, it.Name, v); err != nil {
				t.Errorf("restore %s: %v", it.Name, err)
			}
		}
		c.Close()
	})
	return c
}

func TestSetGetRoundTrip(t *testing.T) {
	c := client(t)
	old, err := c.GetInt(ctx, "kern.logsigexit")
	if err != nil {
		t.Fatal(err)
	}
	flip := 1 - old
	if err := c.SetInt(ctx, "kern.logsigexit", flip); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.GetInt(ctx, "kern.logsigexit"); got != flip {
		t.Errorf("kern.logsigexit %d, want %d", got, flip)
	}
	if err := c.SetString(ctx, "kern.corefile", "/var/tmp/%N.%P.core"); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.GetString(ctx, "kern.corefile"); got != "/var/tmp/%N.%P.core" {
		t.Errorf("kern.corefile %q", got)
	}
	if err := c.SetInt(ctx, "kern.logsigexit", 1<<40); !errors.Is(err, sysctl.ErrInvalid) {
		t.Errorf("overflow: %v", err)
	}
}

func TestApplyVerified(t *testing.T) {
	c := client(t)
	old, _ := c.GetInt(ctx, "kern.logsigexit")
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.logsigexit", Value: sysctl.IntValue(1 - old)},
		{Name: "kern.corefile", Value: sysctl.StringValue("/var/tmp/%N.core")},
	}, sysctl.ApplyOptions{Verify: true})
	if err != nil {
		t.Fatalf("%v (%+v)", err, res)
	}
	for _, it := range res.Items {
		if it.Status != sysctl.StatusApplied && it.Status != sysctl.StatusUnchanged {
			t.Errorf("%s: %s", it.Name, it.Status)
		}
	}
}

func TestApplyRollsBackOnKernelRejection(t *testing.T) {
	c := client(t)
	oldSig, _ := c.GetInt(ctx, "kern.logsigexit")
	oldCore, _ := c.GetString(ctx, "kern.corefile")
	res, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.logsigexit", Value: sysctl.IntValue(1 - oldSig)},
		{Name: "kern.corefile", Value: sysctl.StringValue("/var/tmp/rollback.core")},
		// Passes validation (it is a string) but the kernel refuses it.
		{Name: "net.inet.tcp.cc.algorithm", Value: sysctl.StringValue("no-such-cc-algorithm")},
	}, sysctl.ApplyOptions{Verify: true, RollbackOnError: true})
	if err == nil {
		t.Fatal("kernel accepted a bogus congestion control algorithm")
	}
	var en syscall.Errno
	if !errors.As(err, &en) {
		t.Errorf("errno lost: %v", err)
	}
	want := []sysctl.Status{sysctl.StatusRolledBack, sysctl.StatusRolledBack, sysctl.StatusFailed}
	for i, it := range res.Items {
		if it.Status != want[i] {
			t.Errorf("%s: %s, want %s (%s)", it.Name, it.Status, want[i], it.Error)
		}
	}
	if got, _ := c.GetInt(ctx, "kern.logsigexit"); got != oldSig {
		t.Error("kern.logsigexit not restored")
	}
	if got, _ := c.GetString(ctx, "kern.corefile"); got != oldCore {
		t.Error("kern.corefile not restored")
	}
}

func TestApplyExpectedConflict(t *testing.T) {
	c := client(t)
	old, _ := c.GetInt(ctx, "kern.logsigexit")
	wrong := sysctl.IntValue(1 - old)
	_, err := c.Apply(ctx, []sysctl.Change{
		{Name: "kern.logsigexit", Value: sysctl.IntValue(1 - old), Expected: &wrong},
	}, sysctl.ApplyOptions{})
	if !errors.Is(err, sysctl.ErrConflict) {
		t.Errorf("err %v", err)
	}
	if got, _ := c.GetInt(ctx, "kern.logsigexit"); got != old {
		t.Error("value changed despite failed precondition")
	}
}

func TestExportConf(t *testing.T) {
	c := client(t)
	out, skips, err := c.ExportConf(ctx, []string{"kern.logsigexit", "kern.corefile", "kern.ostype", "kern.maxusers"})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "kern.logsigexit=") {
		t.Errorf("output %q", out)
	}
	if len(skips) != 2 || !strings.Contains(skips[1].Reason, "loader.conf") {
		t.Errorf("skips %+v", skips)
	}
}
