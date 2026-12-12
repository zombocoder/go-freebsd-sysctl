// Package sysctl reads and writes FreeBSD kernel parameters (sysctl(3))
// from Go, without cgo, libc or running sysctl(8).
//
// It talks to the kernel through the __sysctl system call and the
// kernel's own CTL_SYSCTL metadata nodes, so it can resolve names, decode
// every value by the node's real type and width, walk the tree, and check
// a write before making it.
//
//	c, err := sysctl.New()
//	if err != nil {
//		return err
//	}
//	defer c.Close()
//
//	release, _ := c.GetString(ctx, "kern.osrelease")
//	ncpu, _ := c.GetInt(ctx, "hw.ncpu")
//
// # Writes
//
// Set encodes a value for the node's actual kind and refuses values that
// do not fit; it never truncates. Apply writes a batch in order: it
// validates every change first, checks each node has not changed since
// right before writing it, can read each value back, and can restore what
// it wrote when a later change fails. Writes are not atomic; the result
// says exactly which changes were applied, failed, skipped, rolled back
// or left indeterminate.
//
// Nodes whose writes are actions rather than assignments, such as the
// additive net.inet.carp.demotion, are never rolled back and need an
// explicit opt-in.
//
// # Errors
//
// Errors are *OpError values that match the package sentinels with
// errors.Is (ErrNotFound, ErrPermission, ErrReadOnly, ...) and, when the
// kernel produced them, their syscall.Errno as well.
//
// # Testing
//
// Package sysctltest has an in-memory tree that implements Backend, so
// code built on this package can be tested on any OS:
//
//	tree := sysctltest.New()
//	tree.AddInt("kern.maxfiles", sysctl.KindInt, 1024, sysctl.FlagRead|sysctl.FlagWrite)
//	c, _ := sysctl.New(sysctl.WithBackend(tree))
//
// On platforms other than FreeBSD, New without WithBackend returns
// ErrUnsupported.
package sysctl
