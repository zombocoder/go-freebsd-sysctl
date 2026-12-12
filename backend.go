package sysctl

// Backend is the transport between a Client and the kernel's sysctl tree.
// New uses the native backend on FreeBSD; tests and programs that need a
// fake tree pass one with WithBackend (package sysctltest has one).
//
// MIBs are numeric OIDs as C ints. Errors that come from the kernel must
// be returned as a bare syscall.Errno so the client can map them;
// ENOENT means "no such node", or "no further node" from Next.
// Implementations must be safe for concurrent use.
type Backend interface {
	// NameToMIB resolves a dotted name.
	NameToMIB(name string) ([]int32, error)
	// Name returns the dotted name of a MIB.
	Name(mib []int32) (string, error)
	// Format returns the kind, flags and format string of a node.
	Format(mib []int32) (Kind, Flags, string, error)
	// Description returns the node's description; "" when it has none.
	Description(mib []int32) (string, error)
	// Next returns the leaf after mib in tree order. An empty mib asks
	// for the first leaf. noSkip includes CTLFLAG_SKIP nodes.
	Next(mib []int32, noSkip bool) ([]int32, error)
	// Read copies the node's value into buf and returns the byte count.
	// With a nil buf it returns the size the kernel suggests for a read.
	// A buf that is too small fails with ENOMEM.
	Read(mib []int32, buf []byte) (int, error)
	// Write sets the node's value.
	Write(mib []int32, value []byte) error
}
