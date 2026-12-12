// Package sysctltest provides an in-memory sysctl tree that implements
// sysctl.Backend, so code built on go-freebsd-sysctl can be tested on any
// OS without touching a kernel.
//
//	tree := sysctltest.New()
//	tree.AddInt("kern.maxfiles", sysctl.KindInt, 1024, sysctl.FlagRead|sysctl.FlagWrite)
//	tree.AddString("kern.ostype", "FreeBSD", sysctl.FlagRead)
//	c, _ := sysctl.New(sysctl.WithBackend(tree))
//
// Hooks inject failures, concurrent modifications and kernel clamping.
package sysctltest

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"sync"
	"syscall"

	"github.com/zombocoder/go-freebsd-sysctl"
)

// Op names an operation for hooks.
type Op string

// Operations a hook can intercept.
const (
	OpNameToMIB   Op = "name2oid"
	OpName        Op = "name"
	OpFormat      Op = "oidfmt"
	OpDescription Op = "oiddescr"
	OpNext        Op = "next"
	OpRead        Op = "read"
	OpWrite       Op = "write"
)

// Hook runs before an operation on the node with the given name (the
// name is "" for Next and for unknown MIBs). Returning an error makes the
// operation fail with it; return a syscall.Errno to imitate the kernel.
// Hooks run without the tree's lock held, so they may modify the tree.
type Hook func(op Op, name string) error

// WriteFilter decides what a write stores: it gets the bytes written and
// returns the bytes to keep, to imitate a kernel that clamps or rewrites
// values. Returning an error fails the write without storing anything.
type WriteFilter func(name string, data []byte) ([]byte, error)

type node struct {
	name   string
	mib    []int32
	kind   sysctl.Kind
	flags  sysctl.Flags
	format string
	descr  string
	value  []byte
}

// Tree is an in-memory sysctl tree. The zero value is not usable; call
// New. Tree is safe for concurrent use.
type Tree struct {
	mu       sync.Mutex
	nodes    map[string]*node
	children map[string]int32 // parent name -> last child number
	hook     Hook
	filter   WriteFilter
	writes   []Write
}

// Write records one successful write.
type Write struct {
	Name string
	Data []byte
}

var _ sysctl.Backend = (*Tree)(nil)

// New returns an empty tree.
func New() *Tree {
	return &Tree{nodes: map[string]*node{}, children: map[string]int32{}}
}

// SetHook installs h (nil removes it).
func (t *Tree) SetHook(h Hook) {
	t.mu.Lock()
	t.hook = h
	t.mu.Unlock()
}

// SetWriteFilter installs f (nil removes it).
func (t *Tree) SetWriteFilter(f WriteFilter) {
	t.mu.Lock()
	t.filter = f
	t.mu.Unlock()
}

// Writes returns the successful writes so far.
func (t *Tree) Writes() []Write {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Write(nil), t.writes...)
}

func defaultFormat(k sysctl.Kind) string {
	switch k {
	case sysctl.KindNode:
		return "N"
	case sysctl.KindInt:
		return "I"
	case sysctl.KindUint:
		return "IU"
	case sysctl.KindLong:
		return "L"
	case sysctl.KindULong:
		return "LU"
	case sysctl.KindInt64:
		return "Q"
	case sysctl.KindUint64:
		return "QU"
	case sysctl.KindString:
		return "A"
	case sysctl.KindInt8:
		return "C"
	case sysctl.KindUint8:
		return "CU"
	case sysctl.KindInt16:
		return "S"
	case sysctl.KindUint16:
		return "SU"
	case sysctl.KindInt32:
		return "I"
	case sysctl.KindUint32:
		return "IU"
	}
	return "S,opaque"
}

// add creates the node and any missing parents. Parents are nodes.
func (t *Tree) add(name string, kind sysctl.Kind, flags sysctl.Flags, value []byte, descr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n, ok := t.nodes[name]; ok {
		n.kind, n.flags, n.format, n.value, n.descr = kind, flags, defaultFormat(kind), value, descr
		return
	}
	parts := strings.Split(name, ".")
	var mib []int32
	for i := range parts {
		path := strings.Join(parts[:i+1], ".")
		if n, ok := t.nodes[path]; ok {
			mib = n.mib
			continue
		}
		parent := strings.Join(parts[:i], ".")
		t.children[parent]++
		mib = append(append([]int32(nil), mib...), t.children[parent])
		n := &node{name: path, mib: mib, kind: sysctl.KindNode, flags: sysctl.FlagRead, format: "N"}
		if i == len(parts)-1 {
			n.kind, n.flags, n.format, n.value, n.descr = kind, flags, defaultFormat(kind), value, descr
		}
		t.nodes[path] = n
	}
}

// AddInt adds an integer node of the given integer kind. It panics if v
// does not fit, because that is a bug in the test.
func (t *Tree) AddInt(name string, kind sysctl.Kind, v int64, flags sysctl.Flags) {
	t.add(name, kind, flags, Encode(kind, uint64(v)), "")
}

// AddUint adds an unsigned integer node.
func (t *Tree) AddUint(name string, kind sysctl.Kind, v uint64, flags sysctl.Flags) {
	t.add(name, kind, flags, Encode(kind, v), "")
}

// AddInts adds an integer array node, such as kern.cp_time.
func (t *Tree) AddInts(name string, kind sysctl.Kind, vs []int64, flags sysctl.Flags) {
	var b []byte
	for _, v := range vs {
		b = append(b, Encode(kind, uint64(v))...)
	}
	t.add(name, kind, flags, b, "")
}

// AddString adds a string node. The kernel returns strings with their NUL
// terminator, and so does the tree.
func (t *Tree) AddString(name, v string, flags sysctl.Flags) {
	t.add(name, sysctl.KindString, flags, append([]byte(v), 0), "")
}

// AddOpaque adds an opaque node with the given bytes.
func (t *Tree) AddOpaque(name string, v []byte, flags sysctl.Flags) {
	t.add(name, sysctl.KindOpaque, flags, append([]byte(nil), v...), "")
}

// AddRaw adds a node with any kind, flags and bytes, for malformed data.
func (t *Tree) AddRaw(name string, kind sysctl.Kind, flags sysctl.Flags, raw []byte) {
	t.add(name, kind, flags, append([]byte(nil), raw...), "")
}

// Describe sets a node's description.
func (t *Tree) Describe(name, descr string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n, ok := t.nodes[name]; ok {
		n.descr = descr
	}
}

// Put replaces a node's bytes directly, as another process would.
func (t *Tree) Put(name string, raw []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n, ok := t.nodes[name]; ok {
		n.value = append([]byte(nil), raw...)
	}
}

// Raw returns a copy of a node's bytes.
func (t *Tree) Raw(name string) ([]byte, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n, ok := t.nodes[name]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), n.value...), true
}

// Remove deletes a node and everything under it.
func (t *Tree) Remove(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k := range t.nodes {
		if k == name || strings.HasPrefix(k, name+".") {
			delete(t.nodes, k)
		}
	}
}

// Encode returns v in the native encoding of an integer kind. It panics
// if v does not fit.
func Encode(kind sysctl.Kind, v uint64) []byte {
	w := kind.Width()
	b := make([]byte, w)
	switch w {
	case 1:
		b[0] = byte(v)
	case 2:
		binary.NativeEndian.PutUint16(b, uint16(v))
	case 4:
		binary.NativeEndian.PutUint32(b, uint32(v))
	case 8:
		binary.NativeEndian.PutUint64(b, v)
	default:
		panic(fmt.Sprintf("sysctltest: %s is not an integer kind", kind))
	}
	return b
}

func (t *Tree) runHook(op Op, name string) error {
	t.mu.Lock()
	h := t.hook
	t.mu.Unlock()
	if h == nil {
		return nil
	}
	return h(op, name)
}

func (t *Tree) byMIB(mib []int32) *node {
	for _, n := range t.nodes {
		if equal(n.mib, mib) {
			return n
		}
	}
	return nil
}

func (t *Tree) nameOf(mib []int32) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n := t.byMIB(mib); n != nil {
		return n.name
	}
	return ""
}

func equal(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func less(a, b []int32) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// NameToMIB implements sysctl.Backend.
func (t *Tree) NameToMIB(name string) ([]int32, error) {
	if err := t.runHook(OpNameToMIB, name); err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	n, ok := t.nodes[name]
	if !ok {
		return nil, syscall.ENOENT
	}
	return append([]int32(nil), n.mib...), nil
}

// Name implements sysctl.Backend.
func (t *Tree) Name(mib []int32) (string, error) {
	if err := t.runHook(OpName, t.nameOf(mib)); err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.byMIB(mib)
	if n == nil {
		return "", syscall.ENOENT
	}
	return n.name, nil
}

// Format implements sysctl.Backend.
func (t *Tree) Format(mib []int32) (sysctl.Kind, sysctl.Flags, string, error) {
	if err := t.runHook(OpFormat, t.nameOf(mib)); err != nil {
		return 0, 0, "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.byMIB(mib)
	if n == nil {
		return 0, 0, "", syscall.ENOENT
	}
	return n.kind, n.flags, n.format, nil
}

// Description implements sysctl.Backend.
func (t *Tree) Description(mib []int32) (string, error) {
	if err := t.runHook(OpDescription, t.nameOf(mib)); err != nil {
		return "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.byMIB(mib)
	if n == nil {
		return "", syscall.ENOENT
	}
	return n.descr, nil
}

// Next implements sysctl.Backend the way the kernel does: without noSkip
// it returns the next leaf (or childless node), leaving out CTLFLAG_SKIP
// nodes and their subtrees; with noSkip it returns the next node of any
// kind.
func (t *Tree) Next(mib []int32, noSkip bool) ([]int32, error) {
	if err := t.runHook(OpNext, ""); err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	all := make([]*node, 0, len(t.nodes))
	for _, n := range t.nodes {
		all = append(all, n)
	}
	sort.Slice(all, func(i, j int) bool { return less(all[i].mib, all[j].mib) })
	var skipped [][]int32
	for _, n := range all {
		if !noSkip {
			hidden := n.flags&sysctl.FlagSkip != 0
			for _, s := range skipped {
				if len(n.mib) > len(s) && equal(n.mib[:len(s)], s) {
					hidden = true
				}
			}
			if n.flags&sysctl.FlagSkip != 0 {
				skipped = append(skipped, n.mib)
			}
			if hidden || (n.kind == sysctl.KindNode && t.hasChildren(n)) {
				continue
			}
		}
		if len(mib) == 0 || less(mib, n.mib) {
			return append([]int32(nil), n.mib...), nil
		}
	}
	return nil, syscall.ENOENT
}

func (t *Tree) hasChildren(n *node) bool {
	for _, c := range t.nodes {
		if len(c.mib) > len(n.mib) && equal(c.mib[:len(n.mib)], n.mib) {
			return true
		}
	}
	return false
}

// Read implements sysctl.Backend.
func (t *Tree) Read(mib []int32, buf []byte) (int, error) {
	if err := t.runHook(OpRead, t.nameOf(mib)); err != nil {
		return 0, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	n := t.byMIB(mib)
	if n == nil {
		return 0, syscall.ENOENT
	}
	if buf == nil {
		return len(n.value), nil
	}
	if len(buf) < len(n.value) {
		return 0, syscall.ENOMEM
	}
	return copy(buf, n.value), nil
}

// Write implements sysctl.Backend. String writes store a NUL terminator,
// as the kernel does.
func (t *Tree) Write(mib []int32, value []byte) error {
	name := t.nameOf(mib)
	if err := t.runHook(OpWrite, name); err != nil {
		return err
	}
	t.mu.Lock()
	n := t.byMIB(mib)
	if n == nil {
		t.mu.Unlock()
		return syscall.ENOENT
	}
	if n.flags&sysctl.FlagWrite == 0 {
		t.mu.Unlock()
		return syscall.EPERM
	}
	if n.kind.IsInteger() && len(value) != n.kind.Width() {
		t.mu.Unlock()
		return syscall.EINVAL
	}
	f := t.filter
	kind := n.kind
	t.mu.Unlock()

	data := append([]byte(nil), value...)
	if f != nil {
		var err error
		if data, err = f(name, data); err != nil {
			return err
		}
	}
	if kind == sysctl.KindString {
		data = append(data, 0)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if n := t.byMIB(mib); n != nil {
		n.value = data
	}
	t.writes = append(t.writes, Write{Name: name, Data: append([]byte(nil), value...)})
	return nil
}
