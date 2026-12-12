package sysctl

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/zombocoder/go-freebsd-sysctl/internal/abi"
)

// Defaults for the client's bounds.
const (
	DefaultMaxResponseBytes = 16 << 20
	DefaultMaxNodes         = 100_000
	DefaultRetries          = 3
)

// Option configures a Client.
type Option func(*config) error

type config struct {
	backend  Backend
	maxBytes int
	maxNodes int
	retries  int
	now      func() time.Time
}

// WithBackend replaces the native backend, for tests or a fake tree.
func WithBackend(b Backend) Option {
	return func(c *config) error {
		if b == nil {
			return fmt.Errorf("%w: nil backend", ErrInvalid)
		}
		c.backend = b
		return nil
	}
}

// WithMaxResponseBytes bounds the size of one value read (default 16 MiB).
func WithMaxResponseBytes(n int) Option {
	return func(c *config) error {
		if n <= 0 {
			return fmt.Errorf("%w: max response bytes %d", ErrInvalid, n)
		}
		c.maxBytes = n
		return nil
	}
}

// WithMaxNodes bounds the number of nodes one List visits (default 100000).
func WithMaxNodes(n int) Option {
	return func(c *config) error {
		if n <= 0 {
			return fmt.Errorf("%w: max nodes %d", ErrInvalid, n)
		}
		c.maxNodes = n
		return nil
	}
}

// WithRetries bounds how often a read is retried when the value grows
// between sizing and reading (default 3).
func WithRetries(n int) Option {
	return func(c *config) error {
		if n < 0 {
			return fmt.Errorf("%w: retries %d", ErrInvalid, n)
		}
		c.retries = n
		return nil
	}
}

// Client reads and writes sysctl values. Reads may run concurrently;
// writes through one Client are serialized. Nothing serializes against
// other processes, so batch writes check their preconditions (see Apply).
//
// The zero value is not usable; call New.
type Client struct {
	cfg    config
	writeM sync.Mutex
	mu     sync.RWMutex
	closed bool
}

// New returns a client. It does not touch the system. On platforms other
// than FreeBSD it fails with ErrUnsupported unless WithBackend is given.
func New(opts ...Option) (*Client, error) {
	c := &Client{cfg: config{
		maxBytes: DefaultMaxResponseBytes,
		maxNodes: DefaultMaxNodes,
		retries:  DefaultRetries,
		now:      time.Now,
	}}
	for _, o := range opts {
		if err := o(&c.cfg); err != nil {
			return nil, err
		}
	}
	if c.cfg.backend == nil {
		b, err := nativeBackend()
		if err != nil {
			return nil, err
		}
		c.cfg.backend = b
	}
	return c, nil
}

// Close marks the client closed; later calls fail with ErrClosed. Close
// is idempotent. The native backend holds no descriptors.
func (c *Client) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *Client) check(ctx context.Context) error {
	c.mu.RLock()
	closed := c.closed
	c.mu.RUnlock()
	if closed {
		return ErrClosed
	}
	return ctx.Err()
}

// resolve validates and resolves a name.
func (c *Client) resolve(name string) ([]int32, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	mib, err := c.cfg.backend.NameToMIB(name)
	if err != nil {
		return nil, err
	}
	if len(mib) == 0 || len(mib) > abi.MaxName {
		return nil, fmt.Errorf("%w: name resolved to a MIB of %d components", ErrABI, len(mib))
	}
	return mib, nil
}

// Resolve returns the numeric MIB of a name. The result is a fresh copy;
// it is not cached, because dynamic nodes come and go.
func (c *Client) Resolve(ctx context.Context, name string) ([]int, error) {
	if err := c.check(ctx); err != nil {
		return nil, opErr("resolve", name, nil, err)
	}
	mib, err := c.resolve(name)
	if err != nil {
		return nil, opErr("resolve", name, nil, err)
	}
	return toInts(mib), nil
}

// Exists reports whether a node with this name exists. Errors other than
// "not found" are returned.
func (c *Client) Exists(ctx context.Context, name string) (bool, error) {
	_, err := c.Resolve(ctx, name)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (c *Client) describe(mib []int32, name string) (Metadata, error) {
	kind, flags, format, err := c.cfg.backend.Format(mib)
	if err != nil {
		return Metadata{}, err
	}
	if name == "" {
		if name, err = c.cfg.backend.Name(mib); err != nil {
			return Metadata{}, err
		}
	}
	descr, err := c.cfg.backend.Description(mib)
	if err != nil && !errors.Is(err, syscall.ENOENT) {
		return Metadata{}, err
	}
	return Metadata{
		Name:        name,
		MIB:         toInts(mib),
		Kind:        kind,
		Format:      format,
		Description: descr,
		Flags:       flags,
	}, nil
}

// Describe returns the metadata of a node.
func (c *Client) Describe(ctx context.Context, name string) (Metadata, error) {
	if err := c.check(ctx); err != nil {
		return Metadata{}, opErr("describe", name, nil, err)
	}
	mib, err := c.resolve(name)
	if err != nil {
		return Metadata{}, opErr("describe", name, nil, err)
	}
	md, err := c.describe(mib, name)
	return md, opErr("describe", name, mib, err)
}

// DescribeMIB returns the metadata of a node given by MIB.
func (c *Client) DescribeMIB(ctx context.Context, mib []int) (Metadata, error) {
	if err := c.check(ctx); err != nil {
		return Metadata{}, opErr("describe", "", nil, err)
	}
	if err := ValidateMIB(mib); err != nil {
		return Metadata{}, opErr("describe", "", nil, err)
	}
	m := toInt32s(mib)
	md, err := c.describe(m, "")
	return md, opErr("describe", "", m, err)
}

// readRaw reads a node's bytes: size, allocate, read, and retry with a
// fresh size when the value grew in between. It never returns partial
// data.
func (c *Client) readRaw(mib []int32) ([]byte, error) {
	b := c.cfg.backend
	for attempt := 0; ; attempt++ {
		n, err := b.Read(mib, nil)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, fmt.Errorf("%w: negative size %d", ErrABI, n)
		}
		if n > c.cfg.maxBytes {
			return nil, fmt.Errorf("%w: value of %d bytes exceeds %d", ErrLimit, n, c.cfg.maxBytes)
		}
		if n == 0 {
			return []byte{}, nil
		}
		buf := make([]byte, n)
		got, err := b.Read(mib, buf)
		if errors.Is(err, syscall.ENOMEM) {
			if attempt >= c.cfg.retries {
				return nil, fmt.Errorf("%w: value kept growing after %d retries", ErrLimit, attempt)
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if got < 0 || got > n {
			return nil, fmt.Errorf("%w: read returned %d bytes into a %d-byte buffer", ErrABI, got, n)
		}
		return buf[:got], nil
	}
}

func (c *Client) get(mib []int32) (Value, Metadata, error) {
	kind, flags, format, err := c.cfg.backend.Format(mib)
	if err != nil {
		return Value{}, Metadata{}, err
	}
	md := Metadata{MIB: toInts(mib), Kind: kind, Flags: flags, Format: format}
	if kind == KindNode {
		return Value{}, md, fmt.Errorf("%w: node has no value of its own", ErrInvalid)
	}
	if !flags.Readable() {
		return Value{}, md, fmt.Errorf("%w: node is not readable", ErrPermission)
	}
	raw, err := c.readRaw(mib)
	if err != nil {
		return Value{}, md, err
	}
	if kind == KindUnknown {
		return Value{Kind: KindUnknown, Raw: raw}, md, nil
	}
	v, err := decodeValue(kind, raw)
	return v, md, err
}

// Get reads a node by name and decodes it by its actual kind.
func (c *Client) Get(ctx context.Context, name string) (Value, error) {
	if err := c.check(ctx); err != nil {
		return Value{}, opErr("get", name, nil, err)
	}
	mib, err := c.resolve(name)
	if err != nil {
		return Value{}, opErr("get", name, nil, err)
	}
	v, _, err := c.get(mib)
	return v, opErr("get", name, mib, err)
}

// GetMIB reads a node by numeric MIB.
func (c *Client) GetMIB(ctx context.Context, mib []int) (Value, error) {
	if err := c.check(ctx); err != nil {
		return Value{}, opErr("get", "", nil, err)
	}
	if err := ValidateMIB(mib); err != nil {
		return Value{}, opErr("get", "", nil, err)
	}
	m := toInt32s(mib)
	v, _, err := c.get(m)
	return v, opErr("get", "", m, err)
}

// GetRaw reads the bytes of a node without asking for its metadata, for
// nodes whose format query fails or that take extra MIB components
// (pass them with GetRawMIB).
func (c *Client) GetRaw(ctx context.Context, name string) ([]byte, error) {
	if err := c.check(ctx); err != nil {
		return nil, opErr("get", name, nil, err)
	}
	mib, err := c.resolve(name)
	if err != nil {
		return nil, opErr("get", name, nil, err)
	}
	raw, err := c.readRaw(mib)
	return raw, opErr("get", name, mib, err)
}

// GetRawMIB reads the bytes of a MIB without asking for metadata. Use it
// for handler nodes that take arguments as extra components, such as
// kern.proc.pid.<pid>.
func (c *Client) GetRawMIB(ctx context.Context, mib []int) ([]byte, error) {
	if err := c.check(ctx); err != nil {
		return nil, opErr("get", "", nil, err)
	}
	if err := ValidateMIB(mib); err != nil {
		return nil, opErr("get", "", nil, err)
	}
	m := toInt32s(mib)
	raw, err := c.readRaw(m)
	return raw, opErr("get", "", m, err)
}

// GetInt reads a single signed integer of any width.
func (c *Client) GetInt(ctx context.Context, name string) (int64, error) {
	v, err := c.Get(ctx, name)
	if err != nil {
		return 0, err
	}
	if !v.Kind.IsSigned() || v.Len() != 1 {
		return 0, opErr("get", name, nil, fmt.Errorf("%w: %s value with %d elements is not one signed integer", ErrInvalid, v.Kind, v.Len()))
	}
	return v.Int, nil
}

// GetUint reads a single unsigned integer of any width.
func (c *Client) GetUint(ctx context.Context, name string) (uint64, error) {
	v, err := c.Get(ctx, name)
	if err != nil {
		return 0, err
	}
	if !v.Kind.IsInteger() || v.Kind.IsSigned() || v.Len() != 1 {
		return 0, opErr("get", name, nil, fmt.Errorf("%w: %s value with %d elements is not one unsigned integer", ErrInvalid, v.Kind, v.Len()))
	}
	return v.Uint, nil
}

// GetString reads a string node.
func (c *Client) GetString(ctx context.Context, name string) (string, error) {
	v, err := c.Get(ctx, name)
	if err != nil {
		return "", err
	}
	if v.Kind != KindString {
		return "", opErr("get", name, nil, fmt.Errorf("%w: %s value is not a string", ErrInvalid, v.Kind))
	}
	return v.Text, nil
}

// ListOptions widen a List walk.
type ListOptions struct {
	// IncludeSkipped also returns nodes hidden with CTLFLAG_SKIP and
	// their descendants (deprecated aliases such as kern.ipc.somaxconn).
	IncludeSkipped bool
	// IncludeNodes also returns interior nodes, before their children.
	// This is what sysctl -N prints.
	IncludeNodes bool
}

// List returns the metadata of every leaf under prefix ("" for the whole
// tree), in the kernel's walk order, like sysctl -a. A prefix that is
// itself a leaf returns just that leaf. Nodes hidden with CTLFLAG_SKIP
// are left out; use ListWith to include them or interior nodes.
//
// Nodes that disappear during the walk are skipped. If the walk fails or
// hits the node limit, List returns what it collected with the error.
// Cancelling ctx stops the walk.
func (c *Client) List(ctx context.Context, prefix string) ([]Metadata, error) {
	return c.ListWith(ctx, prefix, ListOptions{})
}

// ListWith is List with options.
func (c *Client) ListWith(ctx context.Context, prefix string, opts ListOptions) ([]Metadata, error) {
	if err := c.check(ctx); err != nil {
		return nil, opErr("list", prefix, nil, err)
	}
	var root []int32
	if prefix != "" {
		var err error
		if root, err = c.resolve(prefix); err != nil {
			return nil, opErr("list", prefix, nil, err)
		}
		kind, _, _, err := c.cfg.backend.Format(root)
		if err != nil {
			return nil, opErr("list", prefix, root, err)
		}
		if kind != KindNode {
			md, err := c.describe(root, prefix)
			if err != nil {
				return nil, opErr("list", prefix, root, err)
			}
			return []Metadata{md}, nil
		}
	}

	// CTL_SYSCTL_NEXT returns leaves only and honors CTLFLAG_SKIP.
	// CTL_SYSCTL_NEXTNOSKIP returns every node, skipped or interior; the
	// filtering below then removes what was not asked for.
	noSkip := opts.IncludeSkipped || opts.IncludeNodes
	var out []Metadata
	var skipRoot []int32 // last CTLFLAG_SKIP node seen, to drop its subtree
	cur := root
	for visited := 0; ; visited++ {
		if err := ctx.Err(); err != nil {
			return out, opErr("list", prefix, root, err)
		}
		if visited >= c.cfg.maxNodes {
			return out, opErr("list", prefix, root, fmt.Errorf("%w: more than %d nodes", ErrLimit, c.cfg.maxNodes))
		}
		next, err := c.cfg.backend.Next(cur, noSkip)
		if errors.Is(err, syscall.ENOENT) {
			return dropInterior(out, opts), nil // end of tree
		}
		if err != nil {
			return dropInterior(out, opts), opErr("list", prefix, cur, err)
		}
		if len(next) == 0 || len(next) > abi.MaxName || (len(cur) > 0 && !mibLess(cur, next)) {
			return dropInterior(out, opts), opErr("list", prefix, cur, fmt.Errorf("%w: next OID %v does not advance past %v", ErrABI, next, cur))
		}
		if !hasPrefix(next, root) {
			return dropInterior(out, opts), nil
		}
		cur = next
		md, err := c.describe(next, "")
		if errors.Is(err, syscall.ENOENT) {
			continue // removed while we walked
		}
		if err != nil {
			return dropInterior(out, opts), opErr("list", prefix, next, err)
		}
		if noSkip && !opts.IncludeSkipped {
			if skipRoot != nil && hasPrefix(next, skipRoot) {
				continue
			}
			skipRoot = nil
			if md.Flags&FlagSkip != 0 {
				skipRoot = next
				continue
			}
		}
		out = append(out, md)
	}
}

// dropInterior removes interior nodes (a node followed by a descendant)
// when they were walked only to reach skipped leaves. Nodes without
// children, which the kernel treats as leaves because they have their
// own handler, are kept.
func dropInterior(mds []Metadata, opts ListOptions) []Metadata {
	if opts.IncludeNodes {
		return mds
	}
	out := mds[:0]
	for i, m := range mds {
		if m.Kind == KindNode && i+1 < len(mds) && hasPrefix(toInt32s(mds[i+1].MIB), toInt32s(m.MIB)) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// Snapshot reads each name in turn. Errors are recorded per item; the
// returned error is non-nil only for a closed client or cancelled ctx.
func (c *Client) Snapshot(ctx context.Context, names []string) (Snapshot, error) {
	s := Snapshot{Taken: c.cfg.now()}
	for _, name := range names {
		if err := c.check(ctx); err != nil {
			return s, opErr("snapshot", name, nil, err)
		}
		it := SnapshotItem{Name: name}
		v, err := c.Get(ctx, name)
		it.Read = c.cfg.now()
		if err != nil {
			it.Err = err
			it.Error = err.Error()
		} else {
			it.Kind = v.Kind
			it.Value = &v
		}
		s.Items = append(s.Items, it)
	}
	return s, nil
}

// Set writes one value. The value is encoded for the node's actual kind;
// integers that do not fit, strings with NUL bytes and opaque data are
// rejected before the kernel is called (use SetRaw for opaque nodes).
// Set does not read the value back; use Apply for verified changes.
func (c *Client) Set(ctx context.Context, name string, v Value) error {
	return c.set(ctx, name, nil, v, false)
}

// SetMIB writes one value to a node given by MIB.
func (c *Client) SetMIB(ctx context.Context, mib []int, v Value) error {
	if err := ValidateMIB(mib); err != nil {
		return opErr("set", "", nil, err)
	}
	return c.set(ctx, "", toInt32s(mib), v, false)
}

// SetRaw writes raw bytes to an opaque node. This is the explicit opt-in
// for opaque writes; the bytes are passed to the kernel unchanged.
func (c *Client) SetRaw(ctx context.Context, name string, b []byte) error {
	return c.set(ctx, name, nil, OpaqueValue(b), true)
}

// SetInt writes a signed integer, range-checked against the node's width.
func (c *Client) SetInt(ctx context.Context, name string, v int64) error {
	return c.Set(ctx, name, IntValue(v))
}

// SetUint writes an unsigned integer, range-checked against the node's width.
func (c *Client) SetUint(ctx context.Context, name string, v uint64) error {
	return c.Set(ctx, name, UintValue(v))
}

// SetString writes a string.
func (c *Client) SetString(ctx context.Context, name string, s string) error {
	return c.Set(ctx, name, StringValue(s))
}

func (c *Client) set(ctx context.Context, name string, mib []int32, v Value, allowOpaque bool) error {
	if err := c.check(ctx); err != nil {
		return opErr("set", name, mib, err)
	}
	if mib == nil {
		var err error
		if mib, err = c.resolve(name); err != nil {
			return opErr("set", name, nil, err)
		}
	}
	kind, flags, _, err := c.cfg.backend.Format(mib)
	if err != nil {
		return opErr("set", name, mib, err)
	}
	if !flags.Writable() {
		return opErr("set", name, mib, ErrReadOnly)
	}
	data, err := encodeFor(kind, v, allowOpaque)
	if err != nil {
		return opErr("set", name, mib, err)
	}
	c.writeM.Lock()
	defer c.writeM.Unlock()
	return opErr("set", name, mib, c.cfg.backend.Write(mib, data))
}

// String returns a short description, for debugging.
func (m Metadata) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s", m.Name, m.Kind)
	if m.Writable() {
		b.WriteString(", rw")
	} else {
		b.WriteString(", ro")
	}
	if m.Tunable() {
		b.WriteString(", tunable")
	}
	b.WriteString(")")
	return b.String()
}
