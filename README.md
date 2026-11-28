<p align="center">
  <img alt="isobump" src="https://shieldcn.dev/header/grid.svg?title=isobump&subtitle=Keep+a+directory+of+bootable+ISOs+current.&logo=lu%3AUsb&mode=dark&align=left&border=false">
</p>

<p align="center">
  A single-binary CLI that resolves the latest release of every distro ISO in a directory, verifies the checksum, and replaces the old file - unattended.
</p>

<p align="center">
  <a href="https://github.com/depado/isobump/actions"><img src="https://shieldcn.dev/github/ci/depado/isobump.svg?variant=branded" alt="CI" /></a>
  <a href="https://github.com/depado/isobump/releases"><img src="https://shieldcn.dev/github/release/depado/isobump.svg?variant=branded" alt="Release" /></a>
  <a href="https://github.com/depado/isobump/blob/main/LICENSE"><img src="https://shieldcn.dev/github/license/depado/isobump.svg?variant=branded" alt="License" /></a>
  <a href="https://github.com/depado/isobump"><img src="https://shieldcn.dev/github/last-commit/depado/isobump.svg?variant=branded" alt="Last Commit" /></a>
  <a href="https://github.com/depado/isobump"><img src="https://shieldcn.dev/github/stars/depado/isobump.svg?variant=branded" alt="Stars" /></a>
  <a href="https://github.com/depado/isobump/graphs/contributors"><img src="https://shieldcn.dev/github/contributors/depado/isobump.svg?variant=branded" alt="Contributors" /></a>
  <a href="https://github.com/depado/isobump/issues"><img src="https://shieldcn.dev/github/issues/depado/isobump.svg?variant=branded" alt="Issues" /></a>
  <a href="https://github.com/depado/isobump/pkgs/container/isobump"><img src="https://shieldcn.dev/badge/container-ghcr.io%2Fdepado%2Fisobump-2496ED.svg?logo=docker&variant=branded" alt="container image" /></a>
</p>

Point it at a [Ventoy](https://www.ventoy.net) stick, a plain `isos/` folder, or any mounted
drive. Ventoy is the usual home for it, but nothing here depends on Ventoy: it is just a
directory of bootable images that should not go stale.

- [Features](#features)
- [Supported sources](#supported-sources)
- [Install](#install)
- [Usage](#usage)
- [Adding images](#adding-images)
- [What it does to the directory](#what-it-does-to-the-directory)
- [Docker](#docker)
- [Automation](#automation)
- [Development](#development)
- [Repository layout](#repository-layout)
- [Limitations](#limitations)
- [License](#license)

## Features

- **Eleven images, one command** - Ubuntu Desktop/Server, Debian netinst/DVD, Proxmox VE, Proxmox Backup Server, CloneZilla, Manjaro GNOME/KDE/XFCE and CachyOS.
- **First run is a choice** - `isobump add` lists every image with its version and size and lets you pick what to download; a fresh `update` never turns into a 39 GiB bulk pull.
- **Official metadata, not scraping** - checksum files and index listings published by each project (Manjaro is the one exception, see [Limitations](#limitations)).
- **Verified replacements** - the download goes to a `.part` file, is hashed while it streams, and only replaces the old ISO after the checksum matches.
- **Resumable** - an interrupted 6 GB download continues where it stopped, with a full-restart fallback for mirrors that ignore `Range`.
- **Layout-agnostic** - finds ISOs anywhere under the given directory and updates them in place; no Ventoy or special layout required.
- **Safe by construction** - only files matching a source's own filename pattern are ever deleted; free space is checked before the transfer.
- **Scriptable** - `check` exits `2` when something is outdated, `--json` emits machine-readable rows.

## Supported sources

| ID | OS | Track |
|----|----|-------|
| `ubuntu-desktop` | Ubuntu Desktop | newest LTS (pin with `--ubuntu-series`) |
| `ubuntu-server` | Ubuntu Server | newest LTS |
| `debian` | Debian netinst | stable |
| `debian-dvd` | Debian DVD-1 | stable |
| `proxmox-ve` | Proxmox VE | latest stable ISO |
| `proxmox-backup-server` | Proxmox Backup Server | latest stable ISO |
| `clonezilla` | CloneZilla Live | stable |
| `manjaro-gnome` | Manjaro GNOME | latest release |
| `manjaro-kde` | Manjaro KDE | latest release |
| `manjaro-xfce` | Manjaro XFCE | latest release |
| `cachyos` | CachyOS Desktop | latest dated build |

amd64 only. Filter with `--only` / `--skip` or by passing IDs as arguments.

## Install

```sh
go install github.com/depado/isobump@latest
```

Release archives (linux/darwin, amd64/arm64) and a multi-arch container image are published by CI.
`isobump version` prints the version, commit and build date (also available as `--version`).

## Usage

The first argument is the directory that holds the ISOs. `-d`/`--dir` and `$ISOBUMP_DIR` work
too, for scripts:

```sh
isobump /media/you/VENTOY                 # same as list
isobump /media/you/VENTOY add             # pick images to download
isobump /media/you/VENTOY list            # every supported image vs what is installed
isobump /media/you/VENTOY check           # exit 2 if an installed image is outdated
isobump /media/you/VENTOY update          # update installed images
isobump /media/you/VENTOY update -y       # no confirmation
isobump /media/you/VENTOY update -n       # dry run
isobump /media/you/VENTOY update ubuntu-server debian
isobump version
```

```
  -d, --dir PATH        ISO directory (default: first argument or $ISOBUMP_DIR)
    --only a,b        restrict to these source IDs
    --skip a,b        exclude these source IDs
    --ubuntu-series S pin Ubuntu to a series, e.g. 24.04 (default: newest LTS)
-y, --yes             do not ask for confirmation
    --keep-old        keep the previous ISO instead of deleting it
-n, --dry-run         resolve and report, download nothing
    --json            machine-readable output
```

Exit codes: `0` success, `1` error, `2` updates available (`check`) or bad usage.

## Adding images

`isobump add` opens an interactive picker listing every supported image with its latest
version and size:

```sh
isobump /media/you/VENTOY add
```

Move with `↑`/`↓` (or `j`/`k`), `Space` toggles an image, `a` selects all, `Enter` confirms
and `q` cancels. Images already present and current are marked "up to date" and skipped. The
picker needs a terminal; for scripts, pass the sources directly and skip it:

```sh
isobump /media/you/VENTOY add --only debian,manjaro-kde
```

`update` on a directory that contains no ISOs opens the same picker, so a first run is never a
surprise 39 GiB download. Non-interactive runs must name what they want (`--only` or source
IDs) and otherwise exit with an error.

## What it does to the directory

```
isos/
  ubuntu-desktop/ubuntu-26.04.1-desktop-amd64.iso
  ubuntu-server/ubuntu-26.04.1-live-server-amd64.iso
  debian/debian-13.8.0-amd64-netinst.iso
  proxmox-ve/proxmox-ve_9.3-1.iso
  proxmox-backup-server/proxmox-backup-server_4.2-1.iso
  clonezilla/clonezilla-live-3.3.5-3-amd64.iso
  manjaro-gnome/manjaro-gnome-26.1.0-260812-linux71.iso
  cachyos/cachyos-desktop-linux-261123.iso
```

ISOs are looked up anywhere under the root, so a flat directory, per-OS subdirectories, or a
mix all work. An ISO that is already there is replaced where it lives; a source that is not
installed yet is downloaded to `<root>/<source-id>/`.

`check` and `update` only consider images that are actually on disk: missing sources are not
resolved, not shown and not counted. `list` and `add` show the full catalog.

Only files matching a source's own name pattern are ever deleted, and vendor metadata such as
Ventoy's `.ventoy/` is never touched. On a Ventoy stick, no further step is needed: Ventoy
rescans the partition at boot and the boot entries pick up the new filenames.

## Docker

```sh
docker run --rm -it \
  -v /media/you/VENTOY:/isos \
  ghcr.io/depado/isobump /isos check
```

The mount must be read-write for `update`. The image is distroless (no shell), so pass
commands and flags directly as shown. `add` needs `-it` for the picker; non-interactive runs
should pass `--only`. `-e ISOBUMP_DIR=/isos` can replace the directory argument.

## Automation

```cron
17 8 * * * /usr/local/bin/isobump /media/you/VENTOY update -y >> ~/.local/state/isobump.log 2>&1
```

Or a systemd timer: daily `check --json` for notifications, weekly `update -y`. `check` exits
`2` when at least one installed ISO is outdated, `1` on any resolution error.

## Development

```sh
just check    # gofmt check + go vet + go test -race
just test
just build    # ./isobump
go run . /tmp/isos list
```

Tests never touch the network: upstream responses are captured in
`internal/source/testdata/` and served through `httptest`.

## Repository layout

```
main.go              signal context + cli.Run
internal/cli/        flags, dispatch, gorich table/progress, JSON, exit codes
internal/store/      recursive scan, resumable download, checksum, prune
internal/source/     Source implementations, shared HTTP client, version compare
internal/version/    build metadata injected with -ldflags
```

Dependency direction is one-way: `cli -> store -> source`.

## Limitations

- Same-version rebuilds are not detected: an image re-spun without a version bump (Ubuntu
  respins, CachyOS dated rebuilds) still reports "up to date".
- Checksums come from the HTTPS origin (SHA256, MD5 for CloneZilla); GPG signatures are not
  verified.
- Manjaro has no directory listing or `latest` alias, so its version is read from the download
  page. If that page changes layout, `list` reports an explicit error instead of pretending
  everything is fine.
- On FAT32 volumes, ISOs larger than 4 GB (Ubuntu Desktop, Manjaro) do not fit. Ventoy's data
  partition is exFAT, so this only matters for other targets.

## License

MIT - see [LICENSE](LICENSE).
