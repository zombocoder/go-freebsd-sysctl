# Security Policy

## Supported versions

Security fixes are made on the `main` branch and released as a new version
of the latest release (currently 0.x).

## Reporting a vulnerability

Please **do not open a public issue** for security problems. Report them
privately through GitHub:
[Report a vulnerability](https://github.com/zombocoder/go-freebsd-sysctl/security/advisories/new).

Please include what you can of the following:

- the affected function and the commit you tested;
- the FreeBSD version (`freebsd-version -ku`) and the architecture;
- a minimal program or the steps that reproduce the problem;
- the expected impact, for example a write to the wrong node, a value
  truncated or misdecoded, an unbounded allocation, or a `sysctl.conf`
  export that injects extra settings.

You should get a first response within a week. When a fix is available,
the advisory is published with credit to the reporter unless you prefer
otherwise.

## Scope

The library, its system call wrapper, its decoding of kernel replies and
its `sysctl.conf` export. Bugs in kernel sysctl handlers belong to
[FreeBSD](https://bugs.freebsd.org/). See [docs/security.md](docs/security.md)
for the threat model.
