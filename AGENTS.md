# AGENTS.md

`isobump` keeps a directory of bootable ISOs current: it resolves the newest release of each
supported OS, compares it with the files in the directory, and downloads, verifies and
replaces what changed. The directory is usually a Ventoy USB stick, but any folder works (the
second argument after the command); nothing in the code depends on Ventoy. User-facing docs
live in `README.md`; this file is the agent-side contract.

## Commands

```sh
just check                                  # fmt-check + vet + go test -race — run before finishing
just test                                   # race tests only
just build                                  # ./isobump
go test ./internal/source -run TestResolve  # one package, one test
go run . version                            # build metadata, no directory
go run . add /tmp/isos --only debian        # non-interactive add
go run . list /tmp/isos                     # directory must already exist
go run . update /tmp/isos -n                # dry run, no download
```

Tests never touch the network: upstream responses are captured in
`internal/source/testdata/` and served via `httptest`.

## Layout

```
main.go              signal context + cli.Run
internal/cli/        flags, dispatch, gorich table/progress, JSON, exit codes
internal/store/      recursive scan, resumable download, checksum, prune
internal/source/     Source implementations, shared HTTP client, version compare
```

Dependency direction is one-way: `cli -> store -> source`. Do not import `store` or `cli`
from `source`. Dependencies are `github.com/depado/gorich` and `golang.org/x/term` (used by
gorich anyway, imported directly for the TTY check); prefer the standard library over adding
another.

## Non-negotiable rules

- Never touch dot-directories (Ventoy's `.ventoy/`, etc.), and never delete a file that does
  not match a source's own `Pattern()`. Pruning is always scoped to one directory and one
  regexp.
- `store.Download` order: `.part` -> checksum match -> `Sync` -> `os.Rename` -> `Prune` old
  ISO. A failed download must leave the existing ISO and the `.part` in place.
- Resume: `Range: bytes=<n>-`; `206` append, `200` restart, `416` drop the part and retry
  once. Keep `Accept-Encoding: identity`; size and hash checks assume raw bytes.
- Every command is `isobump <command> <directory> [flags] [source...]`; `version` is the only
  one without a directory. There is no `--dir` flag and no default command: print help instead.
- `store.Scan` walks the whole directory, so a flat `isos/` layout and per-OS subdirectories both
  work. Installed ISOs are replaced in place; an uninstalled source goes to
  `<root>/<source-id>/`. Do not reintroduce a fixed per-source directory lookup.
- `update` refreshes images that are already installed and never adds missing sources; `add`
  is the only way to bring new images in. Missing directories must not bulk-download.
- `check` and `update` scan locally first and resolve only installed sources. `list` and `add`
  resolve the full catalog. Do not put network calls for missing sources back into check/update
  (the picker path on an empty directory is the one exception).
- A directory with no ISOs and no `add` goes through the picker when interactive, and refuses
  when not. Non-interactive runs must name sources with `--only` or IDs.
- The picker is `survey.MultiSelect` from gorich (`internal/cli/pick.go`). Do not reintroduce
  a numbered prompt; keep the TTY check in the CLI so non-interactive runs fail with a hint.
- Variants are separate sources with stable IDs (`debian-dvd`, `manjaro-kde`, `manjaro-xfce`)
  because the ID is the on-disk directory name. Do not merge them behind a flag.
- Build metadata lives in `internal/version` and is injected with `-ldflags` by the Justfile and
  goreleaser; defaults are `unknown`. Do not hardcode a version string.
- Order versions with `source.CompareVersions`, never string comparison.
- Exit codes: `0` ok, `1` source/download error, `2` updates available (`check`) or usage.
  `--json` must print only JSON on stdout.

## Adding or changing a source

1. New file in `internal/source/`; hold a `*Client` and a base URL so tests can swap in
   `httptest`.
2. Implement `Source`. `ID()` is also the default directory; `Pattern()` must be anchored
   (`^...$`) with the version in capture group 1; `Resolve()` takes its checksum from the
   same project host as the ISO.
3. Register it in `source.All`.
4. Capture a trimmed real response into `internal/source/testdata/`, map it in
   `fixtureServer`, and add a case to `TestResolve`.
5. HTML endpoints that change layout must return an explicit
   "layout changed, update internal/source/<file>.go" error, never "no update".

Provider quirks (Ubuntu point-release dirs, Proxmox arm64 filtering, stale CloneZilla
`best_release.json`, Manjaro's HTML-only page, CachyOS dated dirs) are documented in the
respective source files. They are load-bearing; do not "simplify" them away.

## Out of scope

No GPG verification, torrent/zsync deltas, same-version-rebuild detection, Windows ISOs, or
config file. Do not add these unless asked.
