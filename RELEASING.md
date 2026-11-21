# Releasing (by hand)

There is no CI. Release binaries are built locally and uploaded to a GitHub
release. The install script always uses the **latest** release:

```sh
curl -fsSL https://github.com/PeterDeKok/adventofcode-runner-2026/releases/latest/download/install.sh | sh
```

## 1. Build

On Linux with Go and Node, from a clean, committed tree:

```sh
make check                       # gofmt, vet, race tests, fresh-clone build
git tag -s v0.1.0 -m v0.1.0      # signed tag; the version comes from git describe
make dist                        # refuses a dirty tree
```

`make dist` builds the dashboard and then four static binaries with the
dashboard embedded: linux and darwin, each for amd64 and arm64. It writes this
to `bin/dist/`:

| File | What |
| --- | --- |
| `aoc_<os>_<arch>.tar.gz` | `aoc` + README. Names carry no version, so `releases/latest/download/…` works. Archives are reproducible: sorted, zeroed mtimes and owners, `gzip -n`. |
| `SHA256SUMS` | checksums of the archives and `install.sh`; the install script refuses an archive that does not match |
| `install.sh` | copy of `scripts/install.sh` |

Check before uploading:

```sh
(cd bin/dist && sha256sum -c SHA256SUMS)
tar -xzOf bin/dist/aoc_linux_amd64.tar.gz aoc > /tmp/aoc && chmod +x /tmp/aoc && /tmp/aoc version
# aoc v0.1.0 (<commit>, linux/amd64, dashboard embedded)
```

## 2. Publish

Push the signed history and the tag first. Then upload **all** files in
`bin/dist/` to a release for that tag:

```sh
git push origin main v0.1.0
gh release create v0.1.0 bin/dist/* --title v0.1.0 --notes "…"
```

Without `gh`: on GitHub, open Releases → Draft a new release, choose the tag,
attach every file from `bin/dist/`, and publish. Mark it as the latest release,
since the install script follows `latest`.

## 3. Verify

On a machine (or a fresh user) without aoc:

```sh
AOC_NO_SETUP=1 sh -c "$(curl -fsSL https://github.com/PeterDeKok/adventofcode-runner-2026/releases/latest/download/install.sh)"
~/.local/bin/aoc version
```

The end-to-end test, `cmd/aoc/install_test.go`, covers the same path against a
local server: install, setup, a scaffolded day that runs, and refusal of a
tampered archive.

## Without a release

From a clone (Go and Node needed): `make install` builds the dashboard and the
binary, installs to `~/.local/bin` (`PREFIX=…` to change), and runs
`aoc setup` (`SETUP=` to skip). `go install …/cmd/aoc@latest` also works, but
builds without the dashboard; `aoc version` says so.
