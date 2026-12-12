# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.0] - 2026-12-12

First release.

### Added

- Pure-Go native backend over the `__sysctl` system call: no cgo, no libc,
  no `sysctl(8)`. Builds with `CGO_ENABLED=0` for amd64 and arm64.
- Reads by name or MIB decoded by the node's real kind and width (all
  integer sizes, C `int`/`long`, strings, opaque, arrays), plus `GetRaw`
  and `GetRawMIB` for handler nodes that take extra MIB components.
- Metadata: `Resolve`, `Exists`, `Describe`, `DescribeMIB`; tree walks
  with `List` (like `sysctl -a`) and `ListWith` (skipped and interior
  nodes, like `sysctl -N`), bounded and cancellable.
- Range-checked writes (`Set`, `SetInt`, `SetUint`, `SetString`) and an
  explicit opt-in for opaque writes (`SetRaw`).
- `Apply`: validated batches with expected-value preconditions, dry run,
  concurrent-modification detection, read-back verification, indeterminate
  outcome detection, and rollback that never overwrites a foreign change.
  Additive nodes (`net.inet.carp.demotion`) are never rolled back.
- `Snapshot`, `Compare`, deterministic JSON for values, metadata and
  results, and `ExportConf`/`FormatConf` for injection-safe `sysctl.conf`
  lines that leave boot-time tunables to `loader.conf`.
- `*OpError` with sentinels that also match the kernel's errno.
- `sysctltest`: an in-memory tree implementing `Backend`, with hooks for
  failures, concurrent writers and kernel clamping.
- `sysctlctl` diagnostic CLI and `examples/osinfo`.
- ABI gate: a C probe compiled in the tests compares every constant with
  the installed `<sys/sysctl.h>`. Qualification evidence for
  15.1-RELEASE-p8 amd64 in `tests/results`.
- GitHub Actions CI (Linux and macOS lint/race/fuzz, FreeBSD 14.5 and 15.1
  VMs with native and integration tests), issue and PR templates,
  Dependabot, Code of Conduct and funding links.

[Unreleased]: https://github.com/zombocoder/go-freebsd-sysctl/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/zombocoder/go-freebsd-sysctl/releases/tag/v0.1.0
