# go-freebsd-sysctl

[![CI](https://github.com/zombocoder/go-freebsd-sysctl/actions/workflows/ci.yml/badge.svg)](https://github.com/zombocoder/go-freebsd-sysctl/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/zombocoder/go-freebsd-sysctl.svg)](https://pkg.go.dev/github.com/zombocoder/go-freebsd-sysctl)
[![Go Report Card](https://goreportcard.com/badge/github.com/zombocoder/go-freebsd-sysctl)](https://goreportcard.com/report/github.com/zombocoder/go-freebsd-sysctl)
[![License](https://img.shields.io/badge/license-BSD--2--Clause-green.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-%3E%3D1.25-00ADD8.svg)](https://golang.org/)

Typed access to FreeBSD kernel parameters, sysctl(3), from Go.

The library calls the `__sysctl` system call directly and asks the kernel
itself for each node's type, width, flags and description. It does not
use cgo or libc, and it does not run or parse `sysctl(8)`. Binaries build
with `CGO_ENABLED=0` and cross-compile to any FreeBSD architecture.

- Read by name or numeric MIB, decoded by the node's real type: every
  integer width, `int`/`long` of the running kernel, strings, opaque data
  and arrays such as `kern.cp_time`.
- Walk the tree like `sysctl -a`, or every node like `sysctl -N`.
- Write with range checks; nothing is ever truncated.
- Apply a batch of changes with preconditions, read-back verification,
  partial-failure reports and rollback that never overwrites someone
  else's change.
- Snapshots and diffs, deterministic JSON, and safe `sysctl.conf` export.
- An in-memory tree (`sysctltest`) for testing code built on it, on any OS.

## Requirements

- FreeBSD 15.1 or 14.x, amd64 (tested on 15.1-RELEASE-p8; CI runs 14.5
  and 15.1). arm64 builds but is not qualified yet; see
  [docs/compatibility.md](docs/compatibility.md).
- Go 1.25 or later. No C compiler is needed to build or use the library.
- Reads need no privileges for most nodes; writes need root, or a jail
  where the node is marked `CTLFLAG_PRISON` or `CTLFLAG_VNET`.

## Installation

```sh
go get github.com/zombocoder/go-freebsd-sysctl
```

## Quick start

```go
ctx := context.Background()

c, err := sysctl.New()
if err != nil {
	return err
}
defer c.Close()

release, err := c.GetString(ctx, "kern.osrelease")
ncpu, err := c.GetInt(ctx, "hw.ncpu")

md, err := c.Describe(ctx, "kern.ipc.somaxconn")
fmt.Println(md.Kind, md.Writable(), md.Tunable(), md.Description)

// Every writable integer under net.inet.tcp, like `sysctl -a net.inet.tcp`.
nodes, err := c.List(ctx, "net.inet.tcp")
```

Writing a batch:

```go
old := sysctl.IntValue(128)
res, err := c.Apply(ctx, []sysctl.Change{
	{Name: "kern.ipc.soacceptqueue", Value: sysctl.UintValue(4096), Expected: &old},
	{Name: "net.inet.tcp.cc.algorithm", Value: sysctl.StringValue("cubic")},
}, sysctl.ApplyOptions{Verify: true, RollbackOnError: true})
for _, it := range res.Items {
	fmt.Println(it.Name, it.Status, it.Before, it.After)
}
```

`Apply` validates the whole batch before writing anything. Right before
each write it checks that the node still holds the value it saw (or
`Expected`), so it stops instead of overwriting a concurrent change. On
failure it restores, in reverse order, only values that still hold what
it wrote. Writes are not atomic: read `res` to see what happened.

More: [examples/osinfo](examples/osinfo).

## API overview

| Area | Methods |
|---|---|
| Lifecycle | `New`, `Close`, options `WithBackend`, `WithMaxResponseBytes`, `WithMaxNodes`, `WithRetries` |
| Read | `Get`, `GetMIB`, `GetInt`, `GetUint`, `GetString`, `GetRaw`, `GetRawMIB` |
| Metadata | `Resolve`, `Exists`, `Describe`, `DescribeMIB`, `List`, `ListWith` |
| Write | `Set`, `SetMIB`, `SetInt`, `SetUint`, `SetString`, `SetRaw` (opaque opt-in) |
| Batches | `Apply` with `DryRun`, `Verify`, `RollbackOnError`, `AllowOpaqueWrite`, `AllowNonReversible` |
| State | `Snapshot`, `Compare`, `ExportConf`, `FormatConf` |
| Testing | `sysctltest.Tree` (hooks for failures, concurrent writers, clamping) |

## Errors

Every error is an `*OpError` (operation, name or MIB, cause). It matches
the package sentinels and, when the kernel produced it, its errno:

```go
_, err := c.Get(ctx, "net.inet.carp.demotion")
if errors.Is(err, sysctl.ErrNotFound) { // also errors.Is(err, syscall.ENOENT)
	// carp(4) is not loaded
}
```

| Sentinel | Meaning |
|---|---|
| `ErrNotFound` | No such node (ENOENT) |
| `ErrPermission` | Not allowed (EPERM, EACCES) |
| `ErrReadOnly` | The node is not writable |
| `ErrInvalid` | Rejected input: bad name, value does not fit, wrong kind (also EINVAL) |
| `ErrConflict` | Changed under us, precondition failed, or the kernel adjusted a write |
| `ErrIndeterminate` | A write failed and reading back could not tell whether it took effect |
| `ErrPartialApply` | A batch stopped after changing something |
| `ErrABI` | The kernel replied in a shape this library does not expect |
| `ErrLimit` | A size, node-count or retry bound was hit |
| `ErrBusy`, `ErrUnsupported`, `ErrClosed` | As named |

## Command-line tool

`sysctlctl` is a thin diagnostic client of the library:

```sh
sysctlctl get --json kern.osrelease hw.ncpu
sysctlctl describe kern.ipc.soacceptqueue
sysctlctl list --skipped net.inet.tcp
echo '["kern.maxfiles","kern.ipc.soacceptqueue"]' | sysctlctl snapshot --names -
sysctlctl apply --file changes.json --dry-run
doas sysctlctl apply --file changes.json --apply --verify --rollback
sysctlctl export kern.maxfiles kern.ipc.soacceptqueue
```

`apply` writes nothing unless `--apply` is given.

## How it works

See [docs/architecture.md](docs/architecture.md). In short: names are
resolved with `CTL_SYSCTL_NAME2OID`, types come from `CTL_SYSCTL_OIDFMT`,
the tree is walked with `CTL_SYSCTL_NEXT` (or `NEXTNOSKIP`), and values are
read with a size query, a bounded allocation and a retry if the value
grew in between. All of the ABI constants are compared with the installed
`<sys/sysctl.h>` by a C probe in the test suite, so a header change fails
the tests instead of corrupting data.

## Development

```sh
make fmt-check vet test-unit test-race   # test-race: Linux/macOS
make test-fuzz FUZZTIME=30s
doas make test-integration               # FreeBSD test machine only
make remote TEST_HOST=myhost T=test-integration
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

BSD 2-Clause. See [LICENSE](LICENSE).
