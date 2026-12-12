# Compatibility

Support is per FreeBSD release and architecture, and only after the
native qualification below passes on it. Version strings alone are never
trusted: the ABI gate compares constants with the installed headers.

| Release | Arch | ABI gate | Native read tests | Integration (root) | Evidence |
|---|---|---|---|---|---|
| 15.1-RELEASE-p8 | amd64 | pass | pass | pass | [tests/results/15.1-RELEASE-p8/amd64](../tests/results/15.1-RELEASE-p8/amd64/qualification.json) |
| 15.1-RELEASE | arm64 | — | — | — | builds (`CGO_ENABLED=0`); unqualified |
| 15.0-RELEASE | amd64 | — | — | — | unqualified |
| 14.5-RELEASE | amd64 | CI | CI | CI | runs in CI; no stored evidence yet |

## Platform assumptions

- `int` and `u_int` are 32-bit; `long` and `u_long` are the pointer width
  (64-bit on amd64 and arm64). The ABI gate checks `sizeof(int)`.
- Values are in native byte order.
- `SYS___sysctl` is 202 and taken from Go's `syscall` package; the ABI
  gate compares it with `<sys/syscall.h>`.

## Qualifying a release

1. On the target machine: `make test-unit` (includes the ABI gate and
   native read tests) and `doas make test-integration`.
2. Store the evidence as `tests/results/<release>/<arch>/qualification.json`
   (kernel and userland versions, Go and cc versions, header hash,
   results), with no host names or addresses.
3. Add the row above.
