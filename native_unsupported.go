//go:build !freebsd

package sysctl

import "fmt"

func nativeBackend() (Backend, error) {
	return nil, fmt.Errorf("%w: the native backend needs FreeBSD; pass WithBackend", ErrUnsupported)
}
