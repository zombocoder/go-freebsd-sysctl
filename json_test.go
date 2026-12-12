package sysctl_test

import (
	"encoding/json"
	"testing"

	"github.com/zombocoder/go-freebsd-sysctl"
)

func TestValueJSON(t *testing.T) {
	c, _ := fixture(t)
	for _, name := range []string{"kern.ostype", "kern.maxfiles", "kern.cp_time", "hw.physmem", "kern.boottime"} {
		v, err := c.Get(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		b2, _ := json.Marshal(v)
		if string(b) != string(b2) {
			t.Fatal("not deterministic")
		}
		var back sysctl.Value
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatalf("%s: %v (%s)", name, err, b)
		}
		if back.String() != v.String() || back.Kind != v.Kind {
			t.Errorf("%s: %s -> %s", name, v, back)
		}
	}
	var v sysctl.Value
	for _, bad := range []string{`{"kind":"int"}`, `{"kind":"int","int":1,"text":"x"}`, `{"kind":"string","int":1}`, `{"kind":"bogus","int":1}`} {
		if err := json.Unmarshal([]byte(bad), &v); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	b, _ := json.Marshal(sysctl.Value{Kind: sysctl.KindInt, Int: -5})
	if string(b) != `{"kind":"int","int":-5}` {
		t.Errorf("form %s", b)
	}
}
