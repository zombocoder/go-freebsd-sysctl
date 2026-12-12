package sysctl

import (
	"context"
	"fmt"
	"strings"
)

// ConfEntry is one candidate line for sysctl.conf(5).
type ConfEntry struct {
	Metadata Metadata
	Value    Value
}

// ConfSkip explains why an entry was left out of a sysctl.conf export.
type ConfSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// FormatConf renders entries as sysctl.conf(5) lines, "name=value", in
// the given order. Only settings that sysctl.conf can apply at boot are
// written: writable single integers and plain strings. Everything else
// is returned as a skip with a reason, including boot-time tunables that
// are not writable at runtime (they belong in loader.conf), additive
// nodes, and names or strings that could inject extra lines or comments.
//
// Runtime-writable does not mean the setting persists or that applying
// it at boot is safe; review the output before installing it.
func FormatConf(entries []ConfEntry) ([]byte, []ConfSkip) {
	var b strings.Builder
	var skips []ConfSkip
	skip := func(name, why string) { skips = append(skips, ConfSkip{Name: name, Reason: why}) }
	for _, e := range entries {
		md, v := e.Metadata, e.Value
		switch {
		case ValidateName(md.Name) != nil || strings.ContainsAny(md.Name, "#\"'\\$`"):
			skip(md.Name, "name is not safe in sysctl.conf")
		case additive[md.Name]:
			skip(md.Name, "additive node; writing it at boot is not an assignment")
		case md.Tunable() && !md.Writable():
			skip(md.Name, "boot-time tunable; set it in loader.conf")
		case !md.Writable():
			skip(md.Name, "read-only")
		case v.Kind != md.Kind:
			skip(md.Name, fmt.Sprintf("value kind %s does not match node kind %s", v.Kind, md.Kind))
		case md.Kind.IsInteger():
			if v.Len() != 1 {
				skip(md.Name, "arrays cannot be set from sysctl.conf")
				continue
			}
			fmt.Fprintf(&b, "%s=%s\n", md.Name, v)
		case md.Kind == KindString:
			if !confSafe(v.Text) {
				skip(md.Name, "string is empty or has characters that are not safe in sysctl.conf")
				continue
			}
			fmt.Fprintf(&b, "%s=%s\n", md.Name, v.Text)
		default:
			skip(md.Name, fmt.Sprintf("%s nodes cannot be set from sysctl.conf", md.Kind))
		}
	}
	return []byte(b.String()), skips
}

// confSafe allows non-empty printable ASCII without whitespace, quotes,
// comment, escape or expansion characters.
func confSafe(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte("#=\"'\\$`;|&<>(){}", c) >= 0 {
			return false
		}
	}
	return true
}

// ExportConf reads the named nodes and renders their current values with
// FormatConf. Nodes that cannot be read are skipped with the error.
func (c *Client) ExportConf(ctx context.Context, names []string) ([]byte, []ConfSkip, error) {
	var entries []ConfEntry
	var skips []ConfSkip
	for _, name := range names {
		if err := c.check(ctx); err != nil {
			return nil, nil, opErr("export", name, nil, err)
		}
		md, err := c.Describe(ctx, name)
		if err != nil {
			skips = append(skips, ConfSkip{Name: name, Reason: err.Error()})
			continue
		}
		v, err := c.GetMIB(ctx, md.MIB)
		if err != nil {
			skips = append(skips, ConfSkip{Name: name, Reason: err.Error()})
			continue
		}
		entries = append(entries, ConfEntry{Metadata: md, Value: v})
	}
	out, more := FormatConf(entries)
	return out, append(skips, more...), nil
}
