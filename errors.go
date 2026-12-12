package sysctl

import (
	"errors"
	"strconv"
	"strings"
	"syscall"
)

// Sentinel errors. Errors returned by this package match them with
// errors.Is; errors that came from the kernel also match their
// syscall.Errno (for example errors.Is(err, syscall.ENOENT)).
var (
	// ErrUnsupported: the platform or kernel does not support the operation.
	ErrUnsupported = errors.New("sysctl: unsupported")
	// ErrNotFound: no node has this name or MIB (ENOENT).
	ErrNotFound = errors.New("sysctl: not found")
	// ErrPermission: the caller lacks the privilege (EPERM, EACCES).
	ErrPermission = errors.New("sysctl: permission denied")
	// ErrReadOnly: the node is not writable.
	ErrReadOnly = errors.New("sysctl: read-only node")
	// ErrInvalid: the input was rejected before or by the kernel (EINVAL).
	ErrInvalid = errors.New("sysctl: invalid argument")
	// ErrConflict: the value changed under the caller, or a postcondition
	// did not hold (for example the kernel clamped a written value).
	ErrConflict = errors.New("sysctl: conflict")
	// ErrBusy: the kernel reported a transient condition (EBUSY, EAGAIN).
	ErrBusy = errors.New("sysctl: busy")
	// ErrABI: a kernel reply did not have the shape this library expects.
	ErrABI = errors.New("sysctl: unexpected kernel ABI")
	// ErrLimit: a configured bound (response bytes, nodes, retries) was hit.
	ErrLimit = errors.New("sysctl: limit exceeded")
	// ErrPartialApply: a batch stopped after changing some values.
	ErrPartialApply = errors.New("sysctl: partially applied")
	// ErrIndeterminate: a write failed and reading back could not tell
	// whether it took effect. Read the value before trying again.
	ErrIndeterminate = errors.New("sysctl: outcome indeterminate")
	// ErrClosed: the client was closed.
	ErrClosed = errors.New("sysctl: client closed")
)

// OpError describes a failed operation on one node.
type OpError struct {
	Op   string // "get", "set", "resolve", "describe", "list", "apply", ...
	Name string // dotted name, if known
	MIB  []int  // numeric MIB, if known
	Err  error
}

// Error implements error.
func (e *OpError) Error() string {
	var b strings.Builder
	b.WriteString("sysctl ")
	b.WriteString(e.Op)
	if e.Name != "" {
		b.WriteString(" ")
		b.WriteString(e.Name)
	} else if len(e.MIB) > 0 {
		b.WriteString(" ")
		b.WriteString(formatMIB(e.MIB))
	}
	b.WriteString(": ")
	b.WriteString(e.Err.Error())
	return b.String()
}

// Unwrap returns the underlying error.
func (e *OpError) Unwrap() error { return e.Err }

func formatMIB(mib []int) string {
	parts := make([]string, len(mib))
	for i, c := range mib {
		parts[i] = strconv.Itoa(c)
	}
	return strings.Join(parts, ".")
}

// errnoError keeps the kernel's errno and maps it onto a sentinel.
type errnoError struct {
	errno syscall.Errno
}

func (e errnoError) Error() string { return e.errno.Error() }
func (e errnoError) Unwrap() error { return e.errno }

func (e errnoError) Is(target error) bool {
	switch target {
	case ErrNotFound:
		return e.errno == syscall.ENOENT
	case ErrPermission:
		return e.errno == syscall.EPERM || e.errno == syscall.EACCES
	case ErrInvalid:
		return e.errno == syscall.EINVAL
	case ErrBusy:
		return e.errno == syscall.EBUSY || e.errno == syscall.EAGAIN
	case ErrUnsupported:
		return e.errno == syscall.EOPNOTSUPP || e.errno == syscall.ENOSYS
	case ErrLimit:
		return e.errno == syscall.ENOMEM || e.errno == syscall.ENAMETOOLONG
	}
	return false
}

// wrapErrno converts a backend error: a bare syscall.Errno gains sentinel
// matching; anything else is returned unchanged.
func wrapErrno(err error) error {
	var en syscall.Errno
	if errors.As(err, &en) {
		if _, ok := err.(syscall.Errno); ok {
			return errnoError{errno: en}
		}
	}
	return err
}

func opErr(op, name string, mib []int32, err error) error {
	if err == nil {
		return nil
	}
	var m []int
	if len(mib) > 0 {
		m = toInts(mib)
	}
	return &OpError{Op: op, Name: name, MIB: m, Err: wrapErrno(err)}
}
