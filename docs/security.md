# Security

## Threat model

The library runs inside a program that may hold root. Its inputs (names,
values, change files) may come from less trusted sources such as an API
request. It must not let such input write somewhere else than intended,
corrupt a value, or exhaust memory.

## Measures

- **Validation before the kernel.** Names are checked (length, component
  count, no NUL, control, space or `=`); MIBs are checked (1 to 24
  non-negative components). Values are range-checked for the node's real
  width; nothing is truncated.
- **Metadata is advisory.** `CTLFLAG_WR` is checked to fail early, but it
  is never treated as authorization, and writability never implies a value
  is reversible or persistent.
- **Opaque writes need an explicit opt-in** (`SetRaw`,
  `AllowOpaqueWrite`), and additive or action nodes need
  `AllowNonReversible`.
- **No clobbering.** `Apply` stops if a node changed since validation and
  rollback restores only values that still hold what the batch wrote.
- **Bounded resources.** Value size (default 16 MiB), nodes per walk
  (100000), read retries (3) and metadata replies (64 KiB) are bounded.
  Kernel replies are length-checked before decoding; malformed replies
  return `ErrABI`.
- **No process execution, no cgo.** Enforced by `TestNoExecNoCgo`.
- **Safe export.** `FormatConf` writes only single integers and strings
  from a conservative character set, so no value can add a line, a
  comment or a shell expansion to `sysctl.conf`.
- **No logging.** The library logs nothing.

## Responsibilities of the consuming program

- Decide which nodes a caller may read or write (an allowlist). The
  library will write any writable node the process may write.
- Do not expose raw sysctl writes to unauthenticated callers.
- Keep console access: a wrong network setting can cut off remote
  management, and the library cannot prevent that.
