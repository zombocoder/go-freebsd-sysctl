## What and why

<!-- What does this change do, and what problem does it solve? Link issues with "Fixes #123". -->

## How it was tested

<!-- CI runs the unit tests with -race on Linux and macOS and the native and integration tests in FreeBSD 14.x and 15.x VMs. If you also tested locally, say how, e.g.:
     make remote TEST_HOST=myhost T=test-integration on FreeBSD 15.1 -->

## Checklist

- [ ] New behavior is covered by tests (a failing test first, then the fix)
- [ ] Every kernel constant or reply format comes from the FreeBSD headers or source and is checked by `TestHeaderConstants` or a native test; nothing is guessed
- [ ] Raw system calls stay in `internal/native`; the rest is pure Go and builds on any OS
- [ ] No cgo, no `os/exec`, no shell in library code (`TestNoExecNoCgo`)
- [ ] Every exported identifier has a doc comment (`TestAllExportedHaveDocs`)
- [ ] Integration tests use the `integration` build tag, touch only harmless knobs and restore them
- [ ] Public API changes are documented (doc comments, README, examples) and listed in `CHANGELOG.md`; support changes update `FEATURES.md` and `docs/compatibility.md`
- [ ] `gofmt -l .` prints nothing
