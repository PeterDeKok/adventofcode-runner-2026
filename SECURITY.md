# Security policy

## Reporting a vulnerability

Please report security problems privately through GitHub's
[private vulnerability reporting](https://github.com/PeterDeKok/adventofcode-runner-2026/security/advisories/new),
not in a public issue.

Include what you found, how to reproduce it, and which version you ran
(`aoc version`). This is a personal project: I will reply as soon as I can,
usually within a few days.

## Supported versions

Only the latest release and the current `main` get fixes. Release binaries
update themselves (see the README), so updating is the fix.

## What matters most

Reports in these areas are especially welcome:

- **The Advent of Code session cookie:** it should never leave the daemon,
  reach a solution, a VM, a log, the dashboard or git.
- **VM isolation:** solutions run in a VM with no network access beyond what
  the runner allows; anything that escapes it, or reaches the host or your
  SSH agent from inside.
- **The dashboard:** it listens on localhost and needs a session token; any
  way around that token, or a page on another site driving it.
- **Self-update:** releases are verified against a signed SHA256SUMS; any way
  to make the runner install something unsigned.
- **Your puzzle data:** inputs and answers must stay out of commits; any way
  `aoc commit` lets them through.
