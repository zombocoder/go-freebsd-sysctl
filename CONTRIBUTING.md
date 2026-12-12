# Contributing

Thanks for your interest in improving go-freebsd-sysctl.

## Ground rules

- **Never guess a kernel constant or reply format.** Every fact must come
  from the FreeBSD headers or source (`sys/sys/sysctl.h`,
  `sys/kern/kern_sysctl.c`, `sbin/sysctl/sysctl.c`) and be checked:
  constants by `TestHeaderConstants`, behavior by a native test that
  compares with `sysctl(8)`.
- **Raw system calls belong to `internal/native` and nowhere else.** The
  other packages are pure Go and must build and test on any OS.
- **No cgo, no shell, no `sysctl(8)`, no `os/exec`** in library code.
  `TestNoExecNoCgo` enforces this. Tests may run `sysctl(8)` as an oracle.
- **Every exported identifier has a GoDoc comment.**
  `TestAllExportedHaveDocs` enforces this.
- **Write the test first.** Use `sysctltest` hooks to reproduce failures,
  races with other writers, or kernel clamping.

## Running the tests

```sh
make fmt-check vet test-unit test-race   # test-race: Linux/macOS only
make test-fuzz FUZZTIME=30s
doas make test-integration               # FreeBSD test machine only
```

On FreeBSD, `make test-unit` also runs the native read-only tests and the
ABI gate (it needs `cc` from the base system).

From a non-FreeBSD workstation, `make remote T=<target> TEST_HOST=<host>`
runs a target on a FreeBSD host over ssh. The host's login shell may be
anything; root is reached through `doas`.

The integration suite writes `kern.logsigexit` and `kern.corefile`, and
tries an invalid `net.inet.tcp.cc.algorithm` that the kernel must reject.
It restores every value, even when a test fails. Never run it on a
production machine.

## Supporting a new FreeBSD release

Run the native and integration tests on the release, add its evidence
under `tests/results/<release>/<arch>/`, and update
[docs/compatibility.md](docs/compatibility.md). If `TestHeaderConstants`
fails, the release changed the ABI: add per-release handling rather than
editing a constant in place.

## Continuous integration

`.github/workflows/ci.yml` runs on every push to `main` and every pull
request:

- **Linux and macOS:** `gofmt`, `go mod tidy -diff`, `go vet` for the host
  and FreeBSD amd64/arm64, a cgo-free cross-build, unit tests with `-race`
  and a short fuzz run.
- **FreeBSD 14.5 and 15.1 VMs:** unit, native, ABI gate and integration
  tests as root.

## Pull requests

Keep changes focused. Update `CHANGELOG.md` and, when you change what is
supported, `FEATURES.md` and `docs/compatibility.md`. The pull request
template has a short checklist; CI must be green.
