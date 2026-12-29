# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

**TakeSort** — Go service that organizes media from DJI drones/360 cameras, GoPro, Sony cards and Zoom recorders. Files dropped into an inbox (`/media/temp`) are moved into `/media/{YYYY}/{YYYY-MM-DD}/` with an adaptive per-day folder layout. Runs as one Docker image on TrueNAS with two modes:

- **web** (default, `cmd/takesort-web`): review queue with a browser UI on `:8080`. Files are scanned, metadata/previews are read in the background, and imports happen after user confirmation (or automatically after 30 days).
- **no-web** (`cmd/takesort`): fsnotify watcher that imports each stable file automatically.

`docker-entrypoint.sh` selects the mode (`-mode web|no-web`).

## Build & Dev Commands

```bash
make build          # Compile the no-web binary to bin/takesort
make test           # Run all tests (go test ./... -v)
make lint           # Run golangci-lint (config in .golangci.yml)
make run            # Build and run the no-web binary locally
make clean          # Remove bin/
make docker-build   # Build Docker image (both binaries)
make docker-up      # Start container (docker compose up -d)
make docker-down    # Stop container
make docker-logs    # Tail container logs
make release VERSION=v1.0.0  # Tag and push a release

go run ./cmd/takesort-web                      # Run the web mode locally
go test ./internal/mover/ -v                   # One package
go test ./internal/orchestrator/ -v -run TestIntegration_FullMP4Flow
```

Tests that need `exiftool`/`ffmpeg` skip when the tools are missing. To run them, use the runtime toolchain, e.g. `docker run --rm -v "$PWD":/src -w /src golang:1.25-alpine sh -c 'apk add exiftool ffmpeg && go test ./internal/capturedate/'`.

## Architecture

Module: `github.com/pinn/takesort`. Both binaries share config, layout catalog, date resolution and error codes; the import pipelines are separate.

| Package | Responsibility |
|---------|---------------|
| `config` | Env var parsing; derives conflicts/errors/state dirs |
| `appdata` | Reserved `{inbox}/app` area (state, previews), path containment, legacy state migration |
| `logger` / `logmsg` | slog JSON handler setup / log message constants (no-web mode) |
| `classifier` | Extension (and Sony card path) based file type detection |
| `capturedate` | Capture date resolution (ExifTool metadata, DJI/CAM filename, ModTime) and date writing |
| `sonymeta` | Sony XML sidecar parsing and verification |
| `layout` | Adaptive day-folder catalog (`layout.json`): profiles, folder moves, import journal and crash recovery |
| `importerr` | Typed import error codes and details shown in the UI |
| `orchestrator` | no-web pipeline: debounce, classify, resolve date, layout, move |
| `watcher` | fsnotify monitoring, ignores conflicts and `app/` |
| `debounce` | Poll size + ctime until stable (handles SMB pre-allocation) |
| `mover` | Exclusive publish (hard link, or verified copy+delete across devices) |
| `trash` / `conflict` / `errsink` | Thin wrappers around `mover`/`os.Remove` used by the orchestrator |
| `cleanup` | Remove empty inbox subdirectories |
| `safepath` | Symlink detection |
| `fsutil` | Shared primitives: `SyncDir`, `HashFile`, `Within`/`WithinAny`, `Identity`, `RenameNoReplace` — use these instead of new copies |
| `web` | Review queue service: state (`state.json`), scan, metadata/preview workers, plan/import/rollback, progress SSE, HTTP API and embedded assets |

**no-web wiring**: `cmd/takesort/main.go` is the composition root. It defines adapter structs that bridge package-level functions to the orchestrator's interfaces.

**web wiring**: `web.Open(…, web.Settings)` resolves roots, loads state and the layout catalog; `Service.Run` runs the scan/import loop plus two preview workers and one metadata worker; `Service.Handler` maps routes to `handle*` methods behind `secureHeaders`.

**web state**: file and date-edit lifecycles are `web.Status` / `web.EditStatus` constants (`status.go`); never compare against bare strings. `history.go` forgets imported files after `TAKESORT_DONE_RETENTION`, except during an import or while `CleanupArmed` (inbox cleanup reads imported originals). `layout.Store` caches the parsed catalog in memory, keyed by the file's inode/size/mtime; always go through its methods.

**web deletion**: `POST /api/delete` (`delete.go`) removes only reviewable inbox files and their companions, never imported ones. Without `expected` it returns the list to review; with it, the list must still match before anything is removed.

## no-web Pipeline (`orchestrator.ProcessFile`)

1. Skip anything inside `{inbox}/app`
2. **Reject symlinks** → `{inbox}/conflicts/errors/`
3. **Validate** — zero-size or no-extension → errors dir
4. **Classify** — Unknown, Proxy and Trash → deleted
5. **Resolve date** — `capturedate.Resolve` (DJI/360 files use ModTime; others metadata, then filename, then ModTime)
6. **Layout** — recover journal, preview/apply the day profile, compute destination
7. **Conflict** — destination exists → `{inbox}/conflicts/`
8. **Import** — journal (`BeginImport`), move, `RegisterVerified`

`orchestrator/queue.go` debounces every detected path concurrently and imports stable files one at a time. Orphans already in the inbox are processed on startup before new events. Empty inbox subdirectories are removed whenever the queue drains.

## Configuration

| Env Var | Default | Description |
|---------|---------|-------------|
| `TAKESORT_WATCH_DIR` | `/media/temp` | Inbox to watch/scan |
| `TAKESORT_MEDIA_DIR` | `/media` | Root for organized output |
| `TAKESORT_STATE_DIR` | `{inbox}/app/state` | State and layout catalog |
| `TAKESORT_DEBOUNCE_INTERVAL` | `2s` | Interval between stability checks (also the web scan interval) |
| `TAKESORT_DEBOUNCE_CHECKS` | `5` | Consecutive stable checks before a file is processed |
| `TAKESORT_LOG_LEVEL` | `info` | debug, info, warn, error |
| `TAKESORT_HTTP_ADDR` | `:8080` | web mode listen address |
| `TAKESORT_PREVIEW_CACHE_BYTES` | `536870912` | web preview cache limit |
| `TAKESORT_DONE_RETENTION` | `168h` | How long imported files stay in the web state (`0` = forever); never pruned during an import or armed cleanup |
| `TZ` | — | Zone for capture dates (falls back to local, then America/Sao_Paulo) |

Derived: conflicts `{inbox}/conflicts`, errors `{inbox}/conflicts/errors`, previews `{inbox}/app/previews`. Mount inbox and media on the same filesystem so publishing uses hard links instead of copies.

## File Classification

| Extension | Type | Default folder (adaptive per day) |
|-----------|------|-------------|
| `.mp4`, `.osv`, `.mov`, `.m4v`, `.avi`, `.mkv`, `.mts`, `.m2ts`, `.mxf`, `.3gp`, `.insv`, `.360` | Video | `{date}/` |
| `.lrf`, `.lrv`, Sony `M4ROOT/SUB/*.mp4` | Proxy | Deleted, never imported (`layout` still reorganizes the ones older versions imported) |
| `.jpg`, `.jpeg`, `.heic`, `.heif`, `.png`, `.tif`, `.tiff`, `.webp`, `.insp` | PhotoJPEG | `{date}/` |
| `.dng`, `.arw`, `.cr2`, `.cr3`, `.nef`, `.raf`, `.orf`, `.rw2`, `.pef`, `.srw`, `.gpr` | PhotoRAW | `{date}/raw/` |
| `.wav` | Audio | `{date}/` |
| `.thm`, `.srt`, Sony `M4ROOT/THMBNL/*` | Trash | Deleted |
| other | Unknown | Deleted (no-web) / listed, never auto-imported, removed by the web inbox cleanup |

In web mode, proxy, trash and unknown files are auxiliary (`auxiliary` in `web/sony.go`): listed in one collapsed section, not selectable, and removed by the final inbox cleanup; until then proxies feed the video previews. Classification is case-insensitive. Unknown files are deleted, so every photo/video format must be in `classifier.extMap`. Dates are read from metadata for all media (`capturedate.Eligible`); manual dates are written only to `capturedate.Writable` formats. Both modes classify with `classifier.ClassifyInput`, which also recognizes Sony card paths. When a day mixes types, `layout` may move existing files into subfolders; see `layout.Profile.Folder`.

## Key Patterns

- **Exclusive publish**: never overwrite a destination (hard link / `O_EXCL` / `RENAME_NOREPLACE`); sources are removed only after the destination is verified by digest.
- **Journaled recovery**: `layout.json` (`Incoming`, `Pending`) and `state.json` (`MoveAttempt`, `MetadataEdit`) let a restart finish or roll back interrupted work.
- **Graceful shutdown**: SIGINT/SIGTERM cancel the context in both binaries.
- **Version injection**: `main.version` via `-ldflags` (Dockerfile `ARG VERSION=dev`).
- **Language**: UI text and user-facing errors are Portuguese; code, logs and commit messages are English.

## Testing

Tests use `testify` and plain `testing`. Orchestrator tests wire real package adapters against `t.TempDir()`; `internal/orchestrator/integration_test.go` covers end-to-end flows. Web tests build a `Service` on temp dirs (`service(t)` helper). Avoid asserting dates built in UTC: date resolution uses `capturedate.Location()`.

## Branching & CI/CD

- `main` — production: CI auto-increments the semver tag, builds the multi-arch image (amd64/arm64) and pushes `latest`, `vX.Y.Z`, `vX.Y` to Docker Hub
- `develop` — dev builds: pushes `dev-latest` and `dev-{sha}`
- CI runs tests and `golangci-lint` v2.11.3 on both branches and PRs
- Commit conventions are in `AGENTS.md`
