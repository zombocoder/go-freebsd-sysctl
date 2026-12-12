// Package native calls the FreeBSD __sysctl system call directly, without
// cgo or libc. It knows nothing about the public types. It builds only on
// FreeBSD.
package native
