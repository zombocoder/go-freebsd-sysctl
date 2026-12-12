package sysctl_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/zombocoder/go-freebsd-sysctl"
)

func TestFormatConf(t *testing.T) {
	md := func(name string, k sysctl.Kind, f sysctl.Flags) sysctl.Metadata {
		return sysctl.Metadata{Name: name, Kind: k, Flags: f}
	}
	entries := []sysctl.ConfEntry{
		{md("kern.maxfiles", sysctl.KindInt, rw), sysctl.Value{Kind: sysctl.KindInt, Int: 4096}},
		{md("net.inet.tcp.cc.algorithm", sysctl.KindString, rw), sysctl.Value{Kind: sysctl.KindString, Text: "cubic"}},
		{md("net.inet.tcp.cc.evil", sysctl.KindString, rw), sysctl.Value{Kind: sysctl.KindString, Text: "x\nkern.securelevel=-1"}},
		{md("net.inet.tcp.cc.space", sysctl.KindString, rw), sysctl.Value{Kind: sysctl.KindString, Text: "a b"}},
		{md("net.inet.tcp.cc.hash", sysctl.KindString, rw), sysctl.Value{Kind: sysctl.KindString, Text: "a#b"}},
		{md("net.inet.tcp.cc.empty", sysctl.KindString, rw), sysctl.Value{Kind: sysctl.KindString, Text: ""}},
		{md("kern.evil\nname", sysctl.KindInt, rw), sysctl.Value{Kind: sysctl.KindInt, Int: 1}},
		{md("kern.ipc.nmbclusters", sysctl.KindInt, sysctl.FlagRead|sysctl.FlagTunable), sysctl.Value{Kind: sysctl.KindInt, Int: 1}},
		{md("kern.ostype", sysctl.KindString, sysctl.FlagRead), sysctl.Value{Kind: sysctl.KindString, Text: "FreeBSD"}},
		{md("net.inet.carp.demotion", sysctl.KindInt, rw), sysctl.Value{Kind: sysctl.KindInt, Int: 0}},
		{md("kern.boottime", sysctl.KindOpaque, rw), sysctl.Value{Kind: sysctl.KindOpaque, Raw: []byte{1}}},
		{md("kern.mismatch", sysctl.KindInt, rw), sysctl.Value{Kind: sysctl.KindString, Text: "1"}},
	}
	out, skips := sysctl.FormatConf(entries)
	wantOut := "kern.maxfiles=4096\nnet.inet.tcp.cc.algorithm=cubic\n"
	if string(out) != wantOut {
		t.Errorf("output %q", out)
	}
	if len(skips) != len(entries)-2 {
		t.Errorf("%d skips: %+v", len(skips), skips)
	}
	for _, s := range skips {
		if s.Reason == "" {
			t.Errorf("empty reason for %q", s.Name)
		}
		if s.Name == "kern.ipc.nmbclusters" && !strings.Contains(s.Reason, "loader.conf") {
			t.Errorf("tunable reason %q", s.Reason)
		}
	}
}

func TestExportConf(t *testing.T) {
	c, _ := fixture(t)
	out, skips, err := c.ExportConf(ctx, []string{"kern.maxfiles", "kern.ostype", "kern.nope"})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "kern.maxfiles=1024\n" || len(skips) != 2 {
		t.Errorf("%q %+v", out, skips)
	}
}

func FuzzFormatConf(f *testing.F) {
	f.Add("kern.x", "value")
	f.Add("a.b", "x\ny=1")
	f.Fuzz(func(t *testing.T, name, text string) {
		out, _ := sysctl.FormatConf([]sysctl.ConfEntry{{
			Metadata: sysctl.Metadata{Name: name, Kind: sysctl.KindString, Flags: rw},
			Value:    sysctl.Value{Kind: sysctl.KindString, Text: text},
		}})
		if len(out) == 0 {
			return
		}
		if bytes.Count(out, []byte("\n")) != 1 || bytes.Count(out, []byte("=")) != 1 || bytes.ContainsAny(out, "#\r\x00 ") {
			t.Fatalf("unsafe line %q", out)
		}
	})
}
