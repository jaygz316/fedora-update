# fedora-update

A modular, single-binary Go maintenance and toolchain sync suite for a fleet of Fedora machines.

## How it works

* **Single Go Binary (`bin/update`)**: Built from [`cmd/update/main.go`](cmd/update/main.go), symlinked to `~/.local/bin/update` and `~/.local/bin/update-all` (`argv[0] == "update-all"` implies `--trim`).
* **Modular Internal Packages (`internal/`)**: Separate single-purpose packages for CLI flags, PATH/sudo environment, ANSI logging & TTY termios guarding, in-process + `flock(2)` locking, command execution, native `/proc` lifecycle management, downloads & GitHub API, atomic tar/RPM app swaps, git sync & Go self-update, Android Studio Canary metadata, ASAR icon extraction, `~/.agents` config syncing, reboot detection, and node bootstrap.
* **Isolated Recipes (`internal/recipes/`)**: All 49 recipes live in isolated files organized by module category.
* **Ordered Parallel Execution**: Core bootstrap runs sequentially, modules execute concurrently with deterministic `1..N` step ordering via `OrderedStream`, and RPM operations serialize cleanly via `flock(2)`.
* **Verification Gate (`make verify`)**: Runs `gofmt`, `go vet ./...`, `golangci-lint run`, `go test -race ./...`, `make build`, and CLI dry-run smoke checks (also enforced in `.github/workflows/ci.yml`).

## Quickstart

```bash
git clone https://github.com/jaygz316/fedora-update ~/projects/update
cd ~/projects/update
make install
update
```

## Usage

```bash
update              # Full run: core bootstrap -> parallel module wave -> cleanup
update-all          # Same + SSD TRIM (fstrim -av)
update install      # Bootstrap ~/.local/bin symlinks, Syncthing, and agent watcher
update sync-agents  # Sync ~/.agents skills, rules, subagents, and MCP configs
```

### Options

```bash
update --app, -a                   # Interactive terminal menu to force-update specific app(s)
update --app rustdesk              # Immediately force-update only RustDesk (or comma-separated list)
update --force, -f                 # Download while apps stay open, stop only for swap, then restart
update --force=rustdesk,vscode     # Full run, only force-restarting specified app(s)
update --dry-run, -n               # Preview all steps, no system changes
update --restart, -r               # Reboot automatically if required (implies --force --firmware)
update --firmware                  # Install LVFS firmware updates instead of only checking
update --only=core                 # Run only one section
update --skip=dnf,flatpak          # Skip sections (comma-separated or repeated)
update --trim                      # Include SSD TRIM step
```

### Section keys (for `--only=` and `--skip=`)

| Key | What it does | Package |
| :--- | :--- | :--- |
| `core` | Baseline tools (C/C++, Python/uv, Node/npm, Rust, Bun, Go, Docker, Android SDK/Studio, Antigravity Desktop, Agy, Herdr, Syncthing, AppManager, RustDesk, OpenLogi, Bambu Studio, Hostlink) | `internal/recipes/core/` |
| `dnf` | DNF system upgrade, autoremove, cache clean, InputActions KWin ABI rebuild | `internal/recipes/dnf/` |
| `flatpak` | Flatpak runtime pruning & split-runtime migration, rollback-safe updates | `internal/recipes/flatpak/` |
| `snap` | Snap package refresh | `internal/recipes/snap/` |
| `firmware` | LVFS firmware checks and `--firmware` / `-r` installs (`fwupdmgr`) | `internal/recipes/firmware/` |
| `ai` | Claude Code, LM Studio, Ollama models, NV Broadcast | `internal/recipes/ai/` |
| `dev` | SDKMAN, gcloud, VS Code extensions, Agent Skills, Distrobox | `internal/recipes/dev/` |
| `git` | Git pull on Hermes agent framework & `~/projects` repos | `internal/recipes/git/` |
| `self` | Git pull + atomic Go rebuild & re-exec of `fedora-update` | `internal/recipes/self/` |
| `cleanup` | Docker/Podman prune, caches, journal vacuum, SSD TRIM, reboot & Plasmashell check | `internal/recipes/cleanup/` |

## Logs

Every non-dry run is saved to `~/.local/state/update/last-update.log` and archived as `update_YYYYMMDD_HHMMSS.log` (last 10 kept).
