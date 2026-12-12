package sysctl

import (
	"errors"
	"fmt"
	"syscall"

	"github.com/zombocoder/go-freebsd-sysctl/internal/abi"
)

// kindFromType maps a CTLTYPE value to a Kind.
func kindFromType(t uint32) Kind {
	switch t & abi.CtlTypeMask {
	case abi.CtlTypeNode:
		return KindNode
	case abi.CtlTypeInt:
		return KindInt
	case abi.CtlTypeString:
		return KindString
	case abi.CtlTypeS64:
		return KindInt64
	case abi.CtlTypeOpaque:
		return KindOpaque
	case abi.CtlTypeUint:
		return KindUint
	case abi.CtlTypeLong:
		return KindLong
	case abi.CtlTypeULong:
		return KindULong
	case abi.CtlTypeU64:
		return KindUint64
	case abi.CtlTypeU8:
		return KindUint8
	case abi.CtlTypeU16:
		return KindUint16
	case abi.CtlTypeS8:
		return KindInt8
	case abi.CtlTypeS16:
		return KindInt16
	case abi.CtlTypeS32:
		return KindInt32
	case abi.CtlTypeU32:
		return KindUint32
	}
	return KindUnknown
}

// nativeErr turns malformed replies into ErrABI and leaves errnos bare,
// as the Backend contract requires.
func nativeErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, abi.ErrMalformed):
		return fmt.Errorf("%w: %v", ErrABI, err)
	case errors.Is(err, syscall.EOVERFLOW):
		return fmt.Errorf("%w: kernel reported more bytes than the buffer holds", ErrABI)
	}
	return err
}
