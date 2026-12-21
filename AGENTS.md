# AGENTS.md — Fedora Multi-Node Update & Maintenance Suite (`fedora-update`)

- Repository: [fedora-update](file:///home/jay/projects/update) (`github.com/jaygz316/fedora-update`)
- Language: Go (Go 1.26, `golang.org/x/sys`, `golang.org/x/term`)
- Target OS: Fedora Linux (workstation, development, VM, personal)
- Sync layer: GitHub-first self-update on start with atomic Go rebuild + `syscall.Exec` re-exec (`~/projects/*` synced via Git; Syncthing kept for `~/.gemini`, `~/.agents`, `~/.claude`, `~/Documents`, `~/keystores` — not `~/projects`)
- Entry point: [`cmd/update/main.go`](file:///home/jay/projects/update/cmd/update/main.go) (built to `bin/update`, symlinked as `~/.local/bin/update` and `~/.local/bin/update-all`)
- Verification gate: `make verify` (`gofmt`, `go vet ./...`, `golangci-lint run`, `go test -race ./...`, `make build`, CLI dry-run smoke checks & exact `1..N` step numbering) and [`.github/workflows/ci.yml`](file:///home/jay/projects/update/.github/workflows/ci.yml)

## Architecture and package map

Every subsystem and every recipe lives in its own focused, single-purpose Go file with zero blast radius across unrelated tools.

```
fedora-update/
├── cmd/update/main.go          # Thin CLI entrypoint (~210 lines)
├── go.mod / go.sum             # Go module (golang.org/x/sys, golang.org/x/term)
├── Makefile                    # build, install, test, vet, lint, verify, clean
├── .github/workflows/ci.yml    # Go CI: gofmt, vet, test -race, build, dry-run smoke checks
└── internal/
    ├── cli/                    # Flag parsing (including update-all argv0, install, sync-agents) & usage
    ├── env/                    # PATH enrichment, pure-Go nvm.go resolver, CleanColorEnv, sudo/polkit keepalive
    ├── ui/                     # Thread-safe Logger, ANSI codes, log rotation (keep 10), TTYGuard (termios)
    ├── lock/                   # In-process + flock(2) Manager (RPM lock & per-repo git locks)
    ├── execx/                  # Command runner with dry-run, RPM auto-locking, line streaming, ExitCode
    ├── proc/                   # Native /proc Snapshot + *From matchers, ancestor guard, SafeStop, Restart
    ├── netx/                   # Shared pooled HTTP client, FastDownload (LogWriter), cached-gh GitHub API
    ├── appswap/                # SyncTarApp, SwapRPMApp, and declarative SyncGitHubRPM
    ├── gitsync/                # SafeRepoUpdate, locked FastForwardSync (LogWriter), Go SelfUpdatePreflight
    ├── androidcanary/          # Pure Go Android Studio Canary HTML + updates.xml resolver (pooled client)
    ├── asar/                   # Pure Go Electron app.asar icon.png extractor
    ├── agentsync/              # Pure Go ~/.agents conflict cleanup, skills/rules/MCP sync, systemd watcher
    ├── restart/                # fwupdmgr JSON pending-reboot check & cancellable --restart countdown
    ├── install/                # Idempotent bootstrap (~/.local/bin symlinks, Syncthing 0.0.0.0:8384, watcher)
    ├── recipe/                 # ModuleOrder, Recipe (After gating, Snapshot check), Selector, double-buffered OrderedStream Runner
    └── recipes/                # All 49 isolated recipes + all.go canonical registry + util/ shared helpers
        ├── all.go
        ├── util/               # SemverRe, FileExists, IsExec, ReadTrimmed, ShortSHA, ContainsAny
        ├── core/               # 23 baseline fleet recipes
        ├── dnf/                # 4 DNF & KWin InputActions ABI rebuild recipes
        ├── flatpak/            # 2 Flatpak prune & rollback-safe update recipes
        ├── snap/               # 1 Snap refresh recipe
        ├── firmware/           # 1 LVFS / fwupdmgr check & install recipe
        ├── ai/                 # 4 AI CLI & runtime recipes
        ├── dev/                # 5 developer toolchain & agent-skills recipes
        ├── git/                # 2 git docs (hermes-agent) & ~/projects sync recipes
        ├── self/               # 1 self-update recipe
        └── cleanup/            # 6 cleanup, TRIM, and reboot/plasmashell health recipes
```

### Design rules for agents

1. Keep `cmd/update/main.go` thin. Shared orchestration helpers belong in focused `internal/*` packages.
2. Each recipe lives in its own single-responsibility file under `internal/recipes/<category>/<name>.go` and is registered in `internal/recipes/all.go`.
3. `TOTAL_STEPS` is computed dynamically by `recipe.ComputeTotalSteps`. Adding or removing a recipe requires no manual step arithmetic.
4. Always honor `rc.Opts.DryRun` so `--dry-run` makes zero filesystem or system modifications.
5. Pass `context.Context` to blocking calls, wrap errors with `%w`, avoid unjustified `_` discards, and keep `gofmt`, `go vet ./...`, `golangci-lint run`, and `go test -race ./...` green.

## Fleet tiering

### Core fleet baseline (`internal/recipes/core/`, 23 recipes)

| Component | File | Install / update method |
|---|---|---|
| C/C++ Build Tools & Downloaders | `c_build_tools.go` | `gcc, gcc-c++, make, ccache, pkgconf-pkg-config, aria2, zstd` via DNF |
| Python 3 & pip | `python_pip.go` | `python3-pip` via DNF then `pip install --user --upgrade pip` |
| Astral uv | `astral_uv.go` | Astral installer then `uv self update` + `uv python upgrade` |
| Node.js LTS | `node_lts.go` | `nvm install --lts` + `env.RefreshNVMPath()` (or DNF fallback) |
| NPM Global Prefix | `npm_global.go` | Prefix `$HOME/.npm-global`, baseline packages, `npm update -g` & `pnpm update -g` |
| Python CLI Suite | `python_cli_suite.go` | `uv tool upgrade --all`, `uv tool install --force`, user libs via `pip` |
| Micro Editor | `micro_editor.go` | DNF or installer then `micro -plugin update` |
| GitHub CLI (gh) | `github_cli.go` | DNF then `gh extension upgrade --all` |
| Rust (rustup) | `rust_toolchain.go` | `rustup update` + `tauri-cli` check via crates.io API |
| Bun Runtime | `bun_runtime.go` | Bun installer then `bun upgrade` |
| Go & Tooling | `golang_tooling.go` | `golang` + concurrent `gopls`, `dlv`, `goplay` via `debug/buildinfo` & `proxy.golang.org` |
| Docker Engine & Compose | `docker_engine.go` | Docker CE repo and systemd service |
| Android CLI & SDK | `android_sdk.go` | Google commandlinetools then `android update` |
| Android Studio Preview | `android_studio_canary.go` | `internal/androidcanary` + `appswap.SyncTarApp` |
| Antigravity Desktop | `antigravity_desktop.go` | Cloud Run manifest + `internal/asar` + `appswap.SyncTarApp` |
| Agy CLI | `agy_cli.go` | `npm install -g @google/agy` then `agy update` |
| Herdr CLI | `herdr_cli.go` | Herdr installer then `herdr update --handoff` (when forced while active) |
| Syncthing | `syncthing.go` | DNF + `0.0.0.0:8384` + firewalld + systemd user service |
| AppImage Manager | `app_manager.go` | `app-manager --update-all` |
| RustDesk | `rustdesk.go` | GitHub Releases RPM (`rustdesk/rustdesk`) via `appswap.SwapRPMApp` |
| OpenLogi | `openlogi.go` | GitHub Releases RPM (`AprilNEA/OpenLogi`) via `appswap.SwapRPMApp` + `openlogi-agent.service` |
| Bambu Studio | `bambu_studio.go` | GitHub Releases AppImage (`bambulab/BambuStudio`, beta & stable, fedora/ubu24) via AppManager |
| Hostlink | `hostlink.go` | Shared git flock, `~/projects/hostlink` SHA stamps, GTK4 client & `hostlink.service` daemon |

### Dynamic installed-only modules

- **OS Packages (`internal/recipes/dnf/`):** `upgrade.go`, `autoremove.go`, `clean.go`, `inputactions.go`.
- **Flatpaks (`internal/recipes/flatpak/`):** `prune_unused.go`, `update.go`.
- **Snap (`internal/recipes/snap/`):** `refresh.go`.
- **Firmware (`internal/recipes/firmware/`):** `lvfs.go` (check-only unless `--firmware` or `--restart`).
- **AI Runtimes (`internal/recipes/ai/`):** `claude_code.go`, `lm_studio.go`, `ollama_models.go`, `nvbroadcast.go`.
- **Dev Toolchains (`internal/recipes/dev/`):** `sdkman.go`, `gcloud_sdk.go`, `vscode_extensions.go`, `agent_skills.go`, `distrobox.go`.
- **Git Repositories (`internal/recipes/git/`):** `docs.go` (`~/.hermes/hermes-agent`), `projects_sync.go` (max 6 concurrent).
- **Self-Update (`internal/recipes/self/`):** `self_update.go`.
- **System Cleanup (`internal/recipes/cleanup/`):** `docker_prune.go`, `caches.go`, `journal_vacuum.go`, `ssd_trim.go`, `podman_prune.go`, `reboot_check.go`.

## Key operating rules

1. **Active app protection.** Running apps (`Antigravity Desktop`, `Android Studio`, `Agy`, `Claude Code`, `Herdr`, `RustDesk`, `OpenLogi`, `Bambu Studio`, `Hostlink`, `NV Broadcast`, `VS Code`) are skipped by default. `--force` stages downloads first, checks `proc.IsAncestor` before shutting down, swaps, and relaunches.
2. **Targeted updates.** `update --app` opens an interactive menu (`fzf` or numbered prompt); `update --app <name>` force-updates matching recipe(s); `update --force=<name>` runs the full suite while only force-restarting `<name>`.
3. **Auto-restart (`--restart` / `-r`).** Implies `--force` and `--firmware`; reuses `State.RebootCheckRC` or runs `dnf needs-restarting -q -r` plus `restart.FirmwareRebootPending`, with a cancellable raw-TTY countdown (`UPDATE_RESTART_DELAY`, default 30s).
4. **Syncthing non-interference.** Never modify Syncthing `.stignore` or pull dirty git trees.
5. **CLI subcommands.** `update install` bootstraps symlinks, Syncthing, and the systemd watcher; `update sync-agents [--install-watcher]` runs in-process agent config syncing.
6. **Mandatory verification.** Run `make verify` after every code change.

## Standard operating procedures

- **Build & install:** `make install` (builds `bin/update` and runs `./bin/update install`).
- **Verify:** `make verify`.
- **Provision a fresh node:** Clone `jaygz316/fedora-update` to `~/projects/update`, run `make install`, then run `update`.
- **Run order:** `gitsync.SelfUpdatePreflight` (rebuilds & re-execs once with `FEDORA_UPDATE_REEXEC=1` if HEAD moves) -> core bootstrap (concurrent with `After` dependency gating: `npm-global` after `node-lts`) -> parallel module wave (`core | dnf | flatpak | snap | firmware | ai | dev | git | self`, RPM ops serialized by `lock.Manager`) -> `cleanup` (parallel except `reboot-check` last).
