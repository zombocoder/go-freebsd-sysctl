# go-freebsd-sysctl Features

Every feature, the requirement it covers from the P0 specification
(SYS-xx), and its qualification status. "Qualified" means a native test on
the named release passed; see [docs/compatibility.md](docs/compatibility.md).

| Feature | API | Spec | Status (15.1 amd64) |
|---|---|---|---|
| Read by name or MIB, name/MIB validation | `Get`, `GetMIB`, `ValidateName`, `ValidateMIB` | SYS-01 | qualified |
| Resolve names, no caching | `Resolve`, `Exists` | SYS-02 | qualified |
| Decode all integer kinds, strings, opaque, arrays | `Value`, `Ints`, `Uints` | SYS-03 | qualified |
| Raw reads without metadata, handler arguments | `GetRaw`, `GetRawMIB` | SYS-03 | qualified |
| Bounded, cancellable tree walk; strict progress | `List`, `ListWith` | SYS-04 | qualified |
| Metadata: kind, format, width, flags, description | `Describe`, `DescribeMIB`, `Metadata`, `Flags` | SYS-05 | qualified |
| Range-checked typed writes; opaque opt-in | `Set*`, `SetRaw` | SYS-06 | qualified (int, string) |
| Snapshots and diffs | `Snapshot`, `Compare` | SYS-07 | qualified |
| Ordered apply: preconditions, dry run, verify, rollback | `Apply` | SYS-08 | qualified |
| Deterministic JSON; safe `sysctl.conf` export | `MarshalJSON`, `ExportConf`, `FormatConf` | SYS-09 | qualified |
| Concurrent reads, serialized writes, bounded allocation | `Client` | SYS-10 | unit-tested with `-race` |
| In-memory tree for consumers' tests | `sysctltest.Tree` | — | — |
| Diagnostic CLI | `cmd/sysctlctl` | CLI | qualified |

Not provided, by design: editing `loader.conf` or `sysctl.conf` on disk,
loading kernel modules, tuning policy (see go-freebsd-tuning), or any
privileged RPC.
