# Releasing (by hand)

There is no CI. Release binaries are built locally and uploaded to a GitHub
release. The install script always uses the **latest** release:

```sh
curl -fsSL https://github.com/PeterDeKok/adventofcode-runner-2026/releases/latest/download/install.sh | sh
```

## 0. Once: the release signing key

Release binaries update themselves, but only to a release whose `SHA256SUMS`
carries an SSH signature by a key embedded in them. The private key never
touches the repo or a plain file: it lives in an SSH agent (here Bitwarden's),
and `make dist` asks the agent to sign through `ssh-keygen -Y sign`.

1. In Bitwarden, create a new **SSH key** item of type Ed25519 (for example
   "aoc release"), separate from your git signing key. Make sure the
   Bitwarden SSH agent is enabled and `SSH_AUTH_SOCK` points at it.
2. Copy the item's public key into a file (only the public key):

   ```sh
   mkdir -p ~/.config/aoc-release
   echo 'ssh-ed25519 AAAA… aoc release' > ~/.config/aoc-release/release.pub
   ```

3. Check it and get the line to trust:

   ```sh
   make build
   bin/aoc dev release-key -pub ~/.config/aoc-release/release.pub
   ```

   It prints the key's fingerprint, the line to add to
   `internal/update/release.pub`, and whether your agent offers the key.
4. Add that line to `internal/update/release.pub` and commit it. Every
   release from then on trusts that key.

`make dist` refuses to finish with a signature by a key the binaries would not
trust. Bitwarden asks you to approve each signature.

To rotate: add the new key's line, release once (still signed with the old
key), then sign with the new key and remove the old line.

## 1. Build

On Linux with Go and Node, from a clean, committed tree:

```sh
bin/aoc vm kernel-check          # the guest kernel must be the newest LTS (else bump, make vm, make test-vm)
make check                       # gofmt, vet, race tests, dashboard tsc/vitest, fresh-clone build
git tag -s v0.1.0 -m v0.1.0      # signed tag; the version comes from git describe
make dist                        # refuses a dirty tree
```

`make dist` builds the dashboard, then four static release binaries with
the dashboard embedded (linux and darwin, each for amd64 and arm64), then the
VM kernel with Docker (linux/amd64) and its source tarball. It signs
`SHA256SUMS` with the key whose public half is `RELEASE_KEY` (default
`~/.config/aoc-release/release.pub`; the private key in your SSH agent)
and writes everything to `bin/dist/`:

| File | What |
| --- | --- |
| `aoc_<os>_<arch>.tar.gz` | `aoc` + README. Names carry no version, so `releases/latest/download/…` works. Archives are reproducible: sorted, zeroed mtimes and owners, `gzip -n`. |
| `SHA256SUMS` | checksums of the archives and `install.sh`; the install script refuses an archive that does not match |
| `SHA256SUMS.sig` | SSH signature (namespace `aoc-release`) over `SHA256SUMS`; installed binaries update only when it verifies. Check it yourself: `ssh-keygen -Y verify -f <(echo "release $(cat ~/.config/aoc-release/release.pub)") -I release -n aoc-release -s SHA256SUMS.sig < SHA256SUMS` |
| `install.sh` | copy of `scripts/install.sh` |
| `executors.toml` | the executor recipes (copy of `internal/vmimage/executors.toml`). Release binaries take it from the latest release only (never one older than the highest seen), checked against the signed `SHA256SUMS`, so a pin can move without a new binary; a recipe that needs a newer aoc is passed over with "run aoc update". |
| `aoc-vm_kernel_amd64.gz` | the VM kernel, the only GPL binary in a release. Release binaries download it on the first VM run (or `aoc vm fetch`) and check it against the signed `SHA256SUMS`. |
| `aoc-vm_agent_amd64.gz` | the VM guest agent (`cmd/aoc-agent`, static linux/amd64). Fetched with the kernel; VMs boot it from its own small disk, so the images never contain it. |
| `aoc-vm_kernel-source.tar` | its corresponding source: the unmodified kernel.org tarball (checked against the pin in `internal/vm/files/kernel/Dockerfile`; `make dist` downloads it into `bin/vm/dist-assets/downloads/`), that Dockerfile and `aoc.config`. |

Releases carry no executor images: each aoc builds them from the recipes, downloading the parts from upstream, so aoc distributes none of Debian's, Go's or Node's files.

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
