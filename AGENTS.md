# AGENTS.md — Fedora Multi-Node Update & Maintenance Suite (`fedora-update`)

- Repository: [fedora-update](file:///home/jay/projects/update) (`github.com/jaygz316/fedora-update`)
- Language: Go (Go 1.26, `golang.org/x/sys`, `golang.org/x/term`, `github.com/charmbracelet/bubbletea`, `github.com/charmbracelet/lipgloss`)
- Target OS: Fedora Linux (workstation, development, VM, personal)
- Sync layer: GitHub-first self-update on start with atomic Go rebuild + `syscall.Exec` re-exec (`~/projects/*` synced via Git; Syncthing kept for `~/.gemini`, `~/.agents`, `~/.claude`, `~/Documents`, `~/keystores` — not `~/projects`)
- Entry point: [`cmd/update/main.go`](file:///home/jay/projects/update/cmd/update/main.go) (built to `bin/update`, symlinked as `~/.local/bin/update` and `~/.local/bin/update-all`)
- Verification gate: `make verify` (`gofmt`, `go vet ./...`, `golangci-lint run`, `go test -race ./...`, `make build`, CLI dry-run smoke checks & exact `1..N` step numbering) and [`.github/workflows/ci.yml`](file:///home/jay/projects/update/.github/workflows/ci.yml)

## Architecture and package map

Every subsystem and every recipe lives in its own focused, single-purpose Go file with zero blast radius across unrelated tools.

```
fedora-update/
├── cmd/update/main.go          # Thin CLI entrypoint (TUI vs plain mode, summary, post-update reboot)
├── go.mod / go.sum             # Go module (x/sys, x/term, bubbletea, lipgloss)
├── Makefile                    # build, install, test, vet, lint, verify, clean
├── .github/workflows/ci.yml    # Go CI: gofmt, vet, test -race, build, dry-run smoke checks
└── internal/
    ├── cli/                    # Flag parsing (including update-all argv0, --version/-v, --plain/--no-tui, install, sync-agents) & usage
    ├── version/                # Monotonic v2.<commit-count> (short-sha) version info via ldflags + runtime/debug.ReadBuildInfo
    ├── env/                    # PATH enrichment, pure-Go nvm.go resolver, CleanColorEnv, sudo/polkit keepalive
    ├── ui/                     # Thread-safe Logger (+ LogHook / LogProgress events), ANSI codes, log rotation (keep 10), TTYGuard (termios)
    ├── tui/                    # Live Bubble Tea dashboard (styles, events/ProgramObserver, model, Live Activity feed, quiet-step timer, final summary card)
    ├── lock/                   # In-process + flock(2) Manager (RPM lock & per-repo git locks)
    ├── execx/                  # Command runner with dry-run, RPM auto-locking (exempting dnf needs-restarting), CR/LF line streaming, ExitCode
    ├── proc/                   # Native /proc Snapshot + *From matchers, ancestor guard, SafeStop, Restart
    ├── netx/                   # Shared pooled HTTP client, FastDownload (LogWriter), cached-gh GitHub API
    ├── appswap/                # SyncTarApp, SwapRPMApp, and declarative SyncGitHubRPM
    ├── gitsync/                # SafeRepoUpdate, locked FastForwardSync (tracked-remote --no-tags fetch + merge/rebase), CloneRepo (custom primary + optional upstream remote), Go SelfUpdatePreflight
    ├── androidcanary/          # Pure Go Android Studio Canary HTML + updates.xml resolver (pooled client)
    ├── asar/                   # Pure Go Electron app.asar icon.png extractor
    ├── agentsync/              # Pure Go ~/.agents conflict cleanup (prunes heavy/ignored dirs), skills/rules/MCP sync, idempotent systemd watcher
    ├── restart/                # fwupdmgr JSON pending-reboot check, interactive [y/N] reboot prompt, --restart countdown, press-Enter close prompt
    ├── install/                # Idempotent bootstrap (~/.local/bin symlinks, Syncthing 0.0.0.0:8384, watcher, agy-plugins-sync.service)
    ├── recipe/                 # ModuleOrder, Recipe (After gating, Snapshot check), Selector, Observer, overlapping OrderedStream Runner
    └── recipes/                # All 50 isolated recipes + all.go canonical registry + util/ shared helpers
        ├── all.go
        ├── util/               # SemverRe, FileExists, IsExec, ReadTrimmed, ShortSHA, ContainsAny
        ├── core/               # 23 baseline fleet recipes
        ├── dnf/                # 4 DNF & KWin InputActions ABI rebuild recipes + progress.go DNF5/DNF4 progress parser
        ├── flatpak/            # 2 Flatpak prune & rollback-safe update recipes
        ├── snap/               # 1 Snap refresh recipe
        ├── firmware/           # 1 LVFS / fwupdmgr check & install recipe
        ├── ai/                 # 4 AI CLI & runtime recipes
        ├── dev/                # 6 developer toolchain, agent-skills, & custom-plugins recipes
        ├── git/                # 2 git docs (hermes-agent) & ~/projects sync recipes + manifest.go canonical 39-repo list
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
| Python 3 & pip | `python_pip.go` + `pypi.go` | `python3-pip` via DNF; PyPI JSON version pre-check before `pip install --user --upgrade pip` |
| Astral uv | `astral_uv.go` | Astral installer then `uv self update` + `uv python upgrade` |
| Node.js LTS | `node_lts.go` | `nvm install --lts` + `env.RefreshNVMPath()` (or DNF fallback) |
| NPM Global Prefix | `npm_global.go` | Fast `~/.npmrc` prefix check, `$HOME/.npm-global`, concurrent `npm outdated`/`update -g` & `pnpm update -g` (only when `$PNPM_HOME/global` exists) |
| Python CLI Suite | `python_cli_suite.go` + `pypi.go` | `uv tool upgrade --all`, `uv tool install --force`, user libs via `pip` (skipped when matching PyPI) |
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
| Syncthing | `syncthing.go` | DNF + `0.0.0.0:8384` + idempotent `firewalld` queries (runtime + permanent, no `--reload`) + systemd user service |
| AppImage Manager | `app_manager.go` | `app-manager --update-all` with 1x transient DNS/network retry and warning-only status on failure |
| RustDesk | `rustdesk.go` | GitHub Releases RPM (`rustdesk/rustdesk`) via `appswap.SwapRPMApp` |
| OpenLogi | `openlogi.go` | GitHub Releases RPM (`AprilNEA/OpenLogi`) via `appswap.SwapRPMApp` + `openlogi-agent.service` |
| Bambu Studio | `bambu_studio.go` | GitHub Releases AppImage (`bambulab/BambuStudio`, beta & stable, fedora/ubu24) via AppManager |
| Hostlink | `hostlink.go` | Shared git flock, `~/projects/hostlink` SHA stamps, auto-installs missing GTK4/FFmpeg devel headers, GTK4 client & `hostlink.service` daemon |

### Dynamic installed-only modules

- **OS Packages (`internal/recipes/dnf/`):** `upgrade.go`, `autoremove.go` (`After: "upgrade"`), `clean.go` (`After: "autoremove"`, skipped when unchanged & no cached RPMs), `inputactions.go` (`After: "upgrade"`, overlaps `autoremove`+`clean`, skips redundant `kwriteconfig6`, auto-installs missing Fedora build deps before rebuilding).
- **Flatpaks (`internal/recipes/flatpak/`):** `prune_unused.go`, `update.go` (12 parallel info/remote-info workers, 15s remote timeout).
- **Snap (`internal/recipes/snap/`):** `refresh.go`.
- **Firmware (`internal/recipes/firmware/`):** `lvfs.go` (check-only unless `--firmware` or `--restart`).
- **AI Runtimes (`internal/recipes/ai/`):** `claude_code.go`, `lm_studio.go`, `ollama_models.go` (6 parallel pulls), `nvbroadcast.go`.
- **Dev Toolchains (`internal/recipes/dev/`):** `sdkman.go`, `gcloud_sdk.go`, `vscode_extensions.go`, `agent_skills.go`, `custom_plugins.go` (syncs `~/projects/agy-plugins`, rebuilds `~/.local/bin/agy-plugins` via SHA stamp, syncs text files & GitHub Release binaries into `~/.gemini/config/plugins`), `distrobox.go`.
- **Git Repositories (`internal/recipes/git/`):** `docs.go` (`~/.hermes/hermes-agent`), `projects_sync.go` + `manifest.go` (auto-clones missing canonical repos from `manifest.go`, max 6 concurrent; fast-forward syncs existing repos, max 12 concurrent; runs concurrently with `git-docs`).
- **Self-Update (`internal/recipes/self/`):** `self_update.go`.
- **System Cleanup (`internal/recipes/cleanup/`):** `docker_prune.go` (parallel image+builder prune), `caches.go` (parallel PackageKit/uv/pip), `journal_vacuum.go`, `ssd_trim.go`, `podman_prune.go`, `reboot_check.go` (concurrent `dnf needs-restarting -r/-s` + `fwupdmgr` check).

## Key operating rules

1. **Active app protection.** Running apps (`Antigravity Desktop`, `Android Studio`, `Agy`, `Claude Code`, `Herdr`, `RustDesk`, `OpenLogi`, `Bambu Studio`, `Hostlink`, `NV Broadcast`, `VS Code`) are skipped by default. `--force` stages downloads first, checks `proc.IsAncestor` before shutting down, swaps, and relaunches.
2. **Targeted updates.** `update --app` opens an interactive menu (`fzf` or numbered prompt); `update --app <name>` force-updates matching recipe(s); `update --force=<name>` runs the full suite while only force-restarting `<name>`.
3. **Live TUI & output mode.** Interactive TTY runs launch the Bubble Tea dashboard (`internal/tui/`, alt-screen, live progress bars, expandable modules, Live Activity panel toggled with `l`, quiet-step elapsed timers after 5s, warnings drawer, final summary card). Pass `--plain` / `--no-tui` (or set `UPDATE_PLAIN=1` / `CI=1`, or pipe stdout) for plain ANSI streaming.
4. **Reboot & exit handling.** `--restart` / `-r` implies `--force` and `--firmware`, reuses `State.RebootCheckRC` and `State.FirmwareReboot` (or runs `dnf needs-restarting -q -r` plus `restart.FirmwareRebootPending`), and reboots after a cancellable raw-TTY countdown (`UPDATE_RESTART_DELAY`, default 30s). Without `--restart`, interactive runs prompt `Reboot now? [y/N]:` whenever a kernel/core-lib or firmware reboot is required; non-interactive runs only print the notice. When no reboot is required on a non-dry-run interactive terminal (unless `CI` is set or `UPDATE_NO_PAUSE=1`), `restart.WaitToCloseWindow` prompts to press Enter to close — signaling a parent interactive shell session with `SIGHUP` (`(or Esc/q to stay in shell)...`), signaling a sole-child `--noclose`/`--hold` terminal emulator with `SIGTERM` (`(or Esc/q to keep window open)...`), or simply exiting for non-held direct `-e` terminals (`Press Enter to close this window...`).
5. **Syncthing non-interference.** Never modify Syncthing `.stignore` or pull dirty git trees.
6. **CLI subcommands & version.** `update --version` / `-v` prints `fedora-update v2.<commit-count> (<short-sha>, <date>)` (also shown in the TUI header, TUI summary card, plain banner, and log header; injected automatically by both `Makefile` and `gitsync.RebuildBinary`); `update install` bootstraps symlinks, Syncthing, and the systemd watcher; `update sync-agents [--install-watcher]` runs in-process agent config syncing.
7. **Mandatory verification.** Run `make verify` after every code change.

## Standard operating procedures

- **Build & install:** `make install` (builds `bin/update` and runs `./bin/update install`).
- **Verify:** `make verify`.
- **Provision a fresh node:** Clone `jaygz316/fedora-update` to `~/projects/update`, run `make install`, then run `update`.
- **Run order:** `gitsync.SelfUpdatePreflight` (fetches tracked branch `--no-tags` with retry, syncs when behind, checks `debug/buildinfo` VCS revision against `HEAD` so even already-pulled repos rebuild stale binaries, atomically swaps and re-execs once with `FEDORA_UPDATE_REEXEC=1`, and forwards any warnings/logs to the log file & `self-update` recipe) -> parallel start of `core-bootstrap` (with `After` dependency gating: `npm-global` after `node-lts`) AND independent wave modules (`dnf | flatpak | snap | firmware | ai | git | self`, RPM mutations serialized by `lock.Manager`) while `core` (non-bootstrap) and `dev` wait for bootstrap -> `cleanup` (all recipes parallel, `RunLast` ordered last in plain-mode output).
