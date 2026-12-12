# Architecture

## Layers

```text
cmd/sysctlctl, examples     thin clients of the public API
sysctl (root package)       Client: validation, decoding, walk, Apply, export
  Backend interface         7 primitive operations
internal/native (freebsd)   __sysctl system call + CTL_SYSCTL protocol
internal/abi                constants and checked decoders, pure Go
sysctltest                  in-memory Backend for tests (any OS)
```

Only `internal/native` makes system calls, and it has no cgo: it uses
`syscall.Syscall6(SYS___SYSCTL, ...)`. Everything above the `Backend`
interface is pure Go and is tested on Linux and macOS against
`sysctltest.Tree`.

## Kernel protocol

| Operation | MIB | Reply |
|---|---|---|
| Name to MIB | `{0, 3}`, new = name without NUL | `int[]` |
| MIB to name | `{0, 1, oid...}` | NUL-terminated string |
| Kind and format | `{0, 4, oid...}` | `u_int kind` + NUL-terminated format |
| Description | `{0, 5, oid...}` | NUL-terminated string; ENOENT if none |
| Next leaf | `{0, 2, oid...}` | `int[]`; ENOENT at the end |
| Next node | `{0, 7, oid...}` (NEXTNOSKIP) | `int[]`; also interior and skipped nodes |
| Read | `oid`, old = buffer | value bytes; old = NULL returns the size |
| Write | `oid`, new = bytes | — |

Facts verified against `sys/kern/kern_sysctl.c` and `sbin/sysctl/sysctl.c`
of 15.1:

- `CTL_SYSCTL_NEXT` returns leaves and nodes that have their own handler,
  skipping `CTLFLAG_SKIP` and `CTLFLAG_DORMANT` subtrees.
  `CTL_SYSCTL_NEXTNOSKIP` returns every node. `sysctl(8)` uses NEXTNOSKIP
  whenever a name or `-N`, `-d`, `-t` is given, so `sysctl -N kern.ipc`
  prints interior and skipped nodes; `List` matches `sysctl -a` and
  `ListWith` the other walk.
- The kernel walks each level in increasing `oid_number`. Automatic OIDs
  are allocated downward from near `INT_MAX`, so they come after static
  ones. `List` rejects a reply that does not advance (`ErrABI`).
- A string is returned with its NUL; `sysctl(8)` writes strings without
  it, and so does `Set`.

## Reads

`Get` resolves the name, asks for the format, refuses interior nodes and
non-readable nodes, then reads: a size query, a buffer of that size
(bounded by `WithMaxResponseBytes`), and the read. If the value grew in
between, the kernel answers ENOMEM and the read starts over, at most
`WithRetries` times. Partial data is never returned. Integer data must be
a whole number of elements of the node's width or the read fails with
`ErrABI`.

## Writes and Apply

`Set` encodes for the node's actual kind: signed and unsigned values are
converted only when they fit, nothing is truncated, strings may not
contain NUL, opaque data needs `SetRaw`.

`Apply` runs in two phases under the client's write lock:

1. Validate all changes: resolve, writable, encodable, no duplicates,
   opt-ins, read the current value, compare `Expected`. Any failure aborts
   with nothing written.
2. For each change: re-read; stop with `ErrConflict` if it differs from
   phase 1; skip if already equal; write; read back. A failed write whose
   read-back shows the new value counts as applied, the old value as
   failed, anything else as indeterminate. With `Verify` a successful
   write that reads back differently (the kernel clamped it) fails with
   `ErrConflict`.

Rollback walks the applied changes in reverse and restores the old value
only if the node still holds what this batch wrote or read back.
Additive or action nodes are never rolled back. This is compensation, not
a transaction: other processes can always write in between.

## Errors

The backend returns bare `syscall.Errno` values. The client wraps them in
`*OpError` with an `errnoError` that matches both the errno and the
package sentinels. Malformed replies become `ErrABI`.
