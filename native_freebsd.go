//go:build freebsd

package sysctl

import "github.com/zombocoder/go-freebsd-sysctl/internal/native"

type nativeImpl struct{}

func nativeBackend() (Backend, error) { return nativeImpl{}, nil }

func (nativeImpl) NameToMIB(name string) ([]int32, error) {
	m, err := native.NameToMIB(name)
	return m, nativeErr(err)
}

func (nativeImpl) Name(mib []int32) (string, error) {
	s, err := native.Name(mib)
	return s, nativeErr(err)
}

func (nativeImpl) Format(mib []int32) (Kind, Flags, string, error) {
	f, err := native.Format(mib)
	if err != nil {
		return KindUnknown, 0, "", nativeErr(err)
	}
	return kindFromType(f.Type()), Flags(f.Flags()), f.Format, nil
}

func (nativeImpl) Description(mib []int32) (string, error) {
	s, err := native.Description(mib)
	return s, nativeErr(err)
}

func (nativeImpl) Next(mib []int32, noSkip bool) ([]int32, error) {
	m, err := native.Next(mib, noSkip)
	return m, nativeErr(err)
}

func (nativeImpl) Read(mib []int32, buf []byte) (int, error) {
	n, err := native.Read(mib, buf)
	return n, nativeErr(err)
}

func (nativeImpl) Write(mib []int32, value []byte) error {
	return nativeErr(native.Write(mib, value))
}
