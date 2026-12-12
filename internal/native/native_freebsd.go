//go:build freebsd

package native

// This file speaks the CTL_SYSCTL protocol (NAME2OID, NAME, OIDFMT,
// OIDDESCR, NEXT) over the raw __sysctl system call, without cgo or libc.
// Every function returns kernel failures as a bare syscall.Errno.

import (
	"errors"
	"syscall"
	"unsafe"

	"github.com/zombocoder/go-freebsd-sysctl/internal/abi"
)

// metaBufSize bounds replies of the metadata nodes. The kernel's own
// sysctl(8) uses BUFSIZ (1024) for formats; descriptions and names can be
// longer, so start there and grow up to metaMax.
const (
	metaBufSize = 1024
	metaMax     = 64 << 10
)

// sysctl is the raw system call. old/oldlen and new may be nil.
func sysctl(mib []int32, old []byte, oldlen *uintptr, newp []byte) error {
	if len(mib) == 0 {
		return syscall.EINVAL
	}
	var oldPtr, newPtr unsafe.Pointer
	if len(old) > 0 {
		oldPtr = unsafe.Pointer(&old[0])
	}
	if len(newp) > 0 {
		newPtr = unsafe.Pointer(&newp[0])
	}
	_, _, e := syscall.Syscall6(syscall.SYS___SYSCTL,
		uintptr(unsafe.Pointer(&mib[0])), uintptr(len(mib)),
		uintptr(oldPtr), uintptr(unsafe.Pointer(oldlen)),
		uintptr(newPtr), uintptr(len(newp)))
	if e != 0 {
		return e
	}
	return nil
}

// query reads a metadata reply into a growing buffer.
func query(mib []int32, newp []byte) ([]byte, error) {
	for size := metaBufSize; size <= metaMax; size *= 2 {
		buf := make([]byte, size)
		n := uintptr(len(buf))
		err := sysctl(mib, buf, &n, newp)
		if errors.Is(err, syscall.ENOMEM) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if n > uintptr(len(buf)) {
			return nil, syscall.EOVERFLOW
		}
		return buf[:n], nil
	}
	return nil, syscall.ENOMEM
}

// NameToMIB resolves a dotted name with CTL_SYSCTL_NAME2OID, as
// sysctlnametomib(3) does: the name is passed without its terminator.
func NameToMIB(name string) ([]int32, error) {
	if name == "" {
		return nil, syscall.EINVAL
	}
	buf := make([]byte, abi.MaxName*4)
	n := uintptr(len(buf))
	if err := sysctl([]int32{abi.CtlSysctl, abi.CtlSysctlName2OID}, buf, &n, []byte(name)); err != nil {
		return nil, err
	}
	if n > uintptr(len(buf)) {
		return nil, syscall.EOVERFLOW
	}
	return abi.DecodeMIB(buf[:n])
}

func magic(sel int32, mib []int32) ([]int32, error) {
	m, err := abi.MagicMIB(sel, mib)
	if err != nil {
		return nil, syscall.EINVAL
	}
	return m, nil
}

// Name returns the dotted name of mib (CTL_SYSCTL_NAME).
func Name(mib []int32) (string, error) {
	m, err := magic(abi.CtlSysctlName, mib)
	if err != nil {
		return "", err
	}
	b, err := query(m, nil)
	if err != nil {
		return "", err
	}
	return abi.CString(b)
}

// Format returns the raw kind and format string (CTL_SYSCTL_OIDFMT).
func Format(mib []int32) (abi.OIDFmt, error) {
	m, err := magic(abi.CtlSysctlOIDFmt, mib)
	if err != nil {
		return abi.OIDFmt{}, err
	}
	b, err := query(m, nil)
	if err != nil {
		return abi.OIDFmt{}, err
	}
	return abi.ParseOIDFmt(b)
}

// Description returns the description (CTL_SYSCTL_OIDDESCR). The kernel
// answers ENOENT for a node without one.
func Description(mib []int32) (string, error) {
	m, err := magic(abi.CtlSysctlOIDDescr, mib)
	if err != nil {
		return "", err
	}
	b, err := query(m, nil)
	if err != nil {
		return "", err
	}
	if len(b) == 0 {
		return "", nil
	}
	return abi.CString(b)
}

// Next returns the leaf after mib (CTL_SYSCTL_NEXT, or NEXTNOSKIP).
// ENOENT marks the end of the tree.
func Next(mib []int32, noSkip bool) ([]int32, error) {
	sel := int32(abi.CtlSysctlNext)
	if noSkip {
		sel = abi.CtlSysctlNextNoSkip
	}
	m, err := magic(sel, mib)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, abi.MaxName*4)
	n := uintptr(len(buf))
	if err := sysctl(m, buf, &n, nil); err != nil {
		return nil, err
	}
	if n > uintptr(len(buf)) {
		return nil, syscall.EOVERFLOW
	}
	return abi.DecodeMIB(buf[:n])
}

// Read reads a value. With a nil buf it returns the suggested size.
func Read(mib []int32, buf []byte) (int, error) {
	n := uintptr(len(buf))
	if err := sysctl(mib, buf, &n, nil); err != nil {
		return 0, err
	}
	if buf != nil && n > uintptr(len(buf)) {
		return 0, syscall.EOVERFLOW
	}
	return int(n), nil
}

// Write sets a value.
func Write(mib []int32, value []byte) error {
	if len(value) == 0 {
		// A zero-length new value is indistinguishable from "no write".
		return syscall.EINVAL
	}
	return sysctl(mib, nil, nil, value)
}
