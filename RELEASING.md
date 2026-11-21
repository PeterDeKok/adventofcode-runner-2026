# Releasing (by hand)

There is no CI. Release binaries are built locally and uploaded to a GitHub
release. The install script always uses the **latest** release:

```sh
curl -fsSL https://github.com/PeterDeKok/adventofcode-runner-2026/releases/latest/download/install.sh | sh
```

## 0. Once: the release signing key

Release binaries update themselves, but only to a release whose `SHA256SUMS`
is signed by a key embedded in them. Create the key once and keep it safe and
off the repo:

```sh
make build
bin/aoc dev release-key -out ~/.config/aoc-release/release.key
```

Put the printed `ed25519 …` line in `internal/update/release.pub` and commit
it. Every release from then on carries that key. `make dist` refuses to sign
with a key the binaries would not trust.

To rotate: add the new key's line, release once (still signed with the old
key), then sign with the new key and remove the old line.

## 1. Build

On Linux with Go and Node, from a clean, committed tree:

```sh
bin/aoc vm kernel-check          # the guest kernel must be the newest LTS (else bump, make vm, make test-vm)
make check                       # gofmt, vet, race tests, fresh-clone build
git tag -s v0.1.0 -m v0.1.0      # signed tag; the version comes from git describe
make dist                        # refuses a dirty tree
```

`make dist` builds the dashboard, then four static release binaries with
the dashboard embedded (linux and darwin, each for amd64 and arm64), then the
VM assets with Docker (kernel and executor images, linux/amd64). It signs
`SHA256SUMS` with `RELEASE_KEY` (default `~/.config/aoc-release/release.key`)
and writes everything to `bin/dist/`:

| File | What |
| --- | --- |
| `aoc_<os>_<arch>.tar.gz` | `aoc` + README. Names carry no version, so `releases/latest/download/…` works. Archives are reproducible: sorted, zeroed mtimes and owners, `gzip -n`. |
| `SHA256SUMS` | checksums of the archives and `install.sh`; the install script refuses an archive that does not match |
| `SHA256SUMS.sig` | Ed25519 signature over `SHA256SUMS`; installed binaries update only when it verifies |
| `install.sh` | copy of `scripts/install.sh` |
| `aoc-vm_kernel_amd64.gz`, `aoc-vm_<executor>_amd64.ext4.gz`, `aoc-vm_cache_amd64.ext4.gz` | VM kernel, executor images, empty dependency cache. Release binaries download them on the first `aoc run -vm` (or `aoc vm fetch`) and check them against the signed `SHA256SUMS`. The images are large (hundreds of MB compressed); upload them with the rest. |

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

Within a day, installed release binaries pick the release up by themselves,
outside their quiet windows. `aoc update` installs it right away.

The end-to-end tests in `cmd/aoc/` cover the same paths against local servers:
install, setup, a scaffolded day that runs, refusal of a tampered archive, and
a release binary updating itself and rolling back.

## Without a release

From a clone (Go and Node needed): `make install` builds the dashboard and the
binary, installs to `~/.local/bin` (`PREFIX=…` to change), and runs
`aoc setup` (`SETUP=` to skip). `go install …/cmd/aoc@latest` also works, but
builds without the dashboard; `aoc version` says so.
