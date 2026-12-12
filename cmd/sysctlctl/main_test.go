package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/zombocoder/go-freebsd-sysctl"
	"github.com/zombocoder/go-freebsd-sysctl/sysctltest"
)

func client(t *testing.T) (*sysctl.Client, *sysctltest.Tree) {
	tree := sysctltest.New()
	tree.AddString("kern.ostype", "FreeBSD", sysctl.FlagRead)
	tree.AddInt("kern.maxfiles", sysctl.KindInt, 1024, sysctl.FlagRead|sysctl.FlagWrite)
	c, err := sysctl.New(sysctl.WithBackend(tree))
	if err != nil {
		t.Fatal(err)
	}
	return c, tree
}

func call(t *testing.T, c *sysctl.Client, stdin string, args ...string) (string, error) {
	var out bytes.Buffer
	err := dispatch(context.Background(), c, args, strings.NewReader(stdin), &out)
	return out.String(), err
}

func TestGetAndList(t *testing.T) {
	c, _ := client(t)
	out, err := call(t, c, "", "get", "kern.ostype", "kern.maxfiles")
	if err != nil || out != "kern.ostype: FreeBSD\nkern.maxfiles: 1024\n" {
		t.Errorf("get: %q %v", out, err)
	}
	out, err = call(t, c, "", "get", "--json", "kern.maxfiles")
	if err != nil || !strings.Contains(out, `"int": 1024`) {
		t.Errorf("get --json: %q %v", out, err)
	}
	out, err = call(t, c, "", "list", "kern")
	if err != nil || strings.Count(out, "\n") != 2 {
		t.Errorf("list: %q %v", out, err)
	}
	if _, err := call(t, c, "", "bogus"); !errors.Is(err, errUsage) {
		t.Errorf("bogus: %v", err)
	}
}

func TestApplyNeedsExplicitMode(t *testing.T) {
	c, tree := client(t)
	changes := `[{"name":"kern.maxfiles","value":{"kind":"int","int":4096}}]`
	if _, err := call(t, c, changes, "apply", "--file", "-"); !errors.Is(err, errUsage) {
		t.Fatalf("no mode: %v", err)
	}
	out, err := call(t, c, changes, "apply", "--file", "-", "--dry-run")
	if err != nil || len(tree.Writes()) != 0 || !strings.Contains(out, `"planned"`) {
		t.Fatalf("dry run: %s %v", out, err)
	}
	out, err = call(t, c, changes, "apply", "--file", "-", "--apply", "--verify")
	if err != nil {
		t.Fatal(err)
	}
	var res sysctl.ApplyResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Items[0].Status != sysctl.StatusApplied {
		t.Errorf("apply: %s %v", out, err)
	}
	if _, err := call(t, c, `[{"name":"kern.maxfiles","bogus":1}]`, "apply", "--file", "-", "--apply"); err == nil {
		t.Error("unknown JSON field accepted")
	}
}
