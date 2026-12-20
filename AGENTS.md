# AGENTS.md — Fedora Multi-Node Update & Maintenance Suite (`fedora-update`)

- Repository: [fedora-update](file:///home/jay/projects/update)
- Target OS: Fedora Linux (workstation, development, VM, personal)
- Sync layer: GitHub-first self-update on start (`~/projects/*` synced via Git; Syncthing kept for `~/.gemini`, `~/.agents`, `~/.claude`, `~/Documents`, `~/keystores` — not `~/projects`)
- Entry points: [`update`](file:///home/jay/projects/update/update), [`update-all`](file:///home/jay/projects/update/update-all)
- Verification gate: [`./test`](file:///home/jay/projects/update/test) and [`.github/workflows/ci.yml`](file:///home/jay/projects/update/.github/workflows/ci.yml)

## Architecture and file catalog

`fedora-update` keeps 3 to 5 Fedora machines synchronized with one command (`update` or `update-all`). Each tool lives in an isolated file under `recipes.d/` so edits have zero blast radius across other tools.

```
fedora-update/
├── update                 # Thin CLI entrypoint (~230 lines) sourcing lib/*.sh
├── update-all             # 4-line wrapper: exec update --trim "$@"
├── install.sh             # Bootstrap symlinks, permissions, Syncthing, and ~/.agents watcher
├── test                   # Automated verification gate (bash -n, py_compile, dry-run, wave order)
├── .github/workflows/
│   └── ci.yml             # Runs ./test on push to main and pull requests
├── lib/                   # Modular Bash libraries sourced by update (bash -n checked first)
│   ├── logging.sh         # Colors, step counters, RPM lock, log init, TTY guard, passwordless sudo
│   ├── process.sh         # Process detection, ancestor guard, safe_stop_app, restart_app
│   ├── apps.sh            # fast_download, sync_tar_app, safe_git_repo_update, _update_or_install_go_tool
│   ├── selector.sh        # Recipe discovery, --app query matching, interactive fzf/numbered selector
│   ├── runner.sh          # _run_single_recipe, output streaming, core bootstrap, parallel wave runner
│   ├── restart.sh         # firmware_reboot_pending, maybe_auto_restart
│   └── rpm-app.sh         # swap_rpm_app: minimal-downtime RPM install for running GUI apps
├── helpers/               # Standalone helpers
│   ├── android_canary.py  # Android Studio Canary metadata resolver
│   ├── asar_icon.py       # Electron asar icon extractor
│   └── sync_agent_configs.py # Canonical ~/.agents skill, rule, subagent & MCP syncer
└── recipes.d/             # Isolated tool recipes by category (49 total)
    ├── core/              # Baseline fleet tools (23 recipes)
    ├── dnf/               # DNF upgrades, cleanups & KWin ABI rebuilds (4 recipes)
    ├── flatpak/           # Flatpak applications & runtimes (2 recipes)
    ├── snap/              # Snap packages & runtimes (1 recipe)
    ├── firmware/          # Hardware firmware checks (1 recipe)
    ├── ai/                # AI agents & LLM runtimes (4 recipes)
    ├── dev/               # Developer SDKs & extensions (5 recipes)
    ├── git/               # Parallel git framework & ~/projects sync (2 recipes)
    ├── self/              # Self-update logic (1 recipe)
    └── cleanup/           # Docker, Podman, caches & journal vacuum (6 recipes)
```

### Design rules for agents

1. Keep `update` thin. Put new shared orchestration helpers into focused modules under `lib/` rather than growing `update`.
2. Every recipe in `recipes.d/` is validated with `bash -n` before sourcing, so a syntax error in one recipe is isolated.
3. `TOTAL_STEPS` is computed dynamically by `_module_active_recipes`. Adding or removing a recipe requires no step-count arithmetic.
4. `sync_tar_app` (in `lib/apps.sh`) stages builds in `.<name>.staging` and swaps only after download completes.

## Fleet tiering

### Core fleet baseline (`recipes.d/core/`, 23 recipes)

| Component | Recipe file | Install / update method |
|---|---|---|
| C/C++ Build Tools & Downloaders | `01-c-build-tools.sh` | `gcc, gcc-c++, make, ccache, pkgconf-pkg-config, aria2, zstd` via DNF |
| Python 3 & pip | `02-python-pip.sh` | `python3-pip` via DNF then `pip install --upgrade pip` |
| Astral uv | `03-astral-uv.sh` | Astral installer then `uv self update` |
| Node.js LTS | `04-node-lts.sh` | `nvm install --lts` (or DNF fallback) |
| NPM Global Prefix | `05-npm-global.sh` | Prefix `$HOME/.npm-global` then `npm update -g` |
| Python CLI Suite | `06-python-cli-suite.sh` | `uv tool install --force` then `uv tool upgrade --all` |
| Micro Editor | `07-micro-editor.sh` | DNF or binary then `micro -plugin update` |
| GitHub CLI (gh) | `08-github-cli.sh` | DNF then `gh extension upgrade --all` |
| Rust (rustup) | `09-rust-toolchain.sh` | `rustup update` plus `cargo-tauri` check & build |
| Bun Runtime | `10-bun-runtime.sh` | Bun installer then `bun upgrade` |
| Go & Tooling | `11-golang-tooling.sh` | `golang` plus `gopls`, `dlv`, `goplay` (`GOTOOLCHAIN=auto`) |
| Docker Engine & Compose | `12-docker-engine.sh` | Docker CE repo and systemd service |
| Android CLI & SDK | `13-android-sdk.sh` | Google commandlinetools then `android update` |
| Android Studio Preview | `14-android-studio-canary.sh` | Google Canary XML & CDN via `sync_tar_app` |
| Antigravity Desktop | `15-antigravity-desktop.sh` | Cloud Run Manifest via `sync_tar_app` |
| Agy CLI | `17-agy-cli.sh` | `npm install -g @google/agy` then `agy update` |
| Herdr CLI | `18-herdr-cli.sh` | Herdr installer then `herdr update --handoff` |
| Syncthing | `19-syncthing.sh` | DNF + systemd user service + GUI on `0.0.0.0:8384` |
| AppImage Manager | `20-app-manager.sh` | `app-manager --update-all` |
| RustDesk | `21-rustdesk.sh` | GitHub Releases RPM (`rustdesk/rustdesk`) via `swap_rpm_app` |
| OpenLogi | `22-openlogi.sh` | GitHub Releases RPM (`AprilNEA/OpenLogi`) via `swap_rpm_app` |
| Bambu Studio | `23-bambu-studio.sh` | GitHub Releases AppImage (`bambulab/BambuStudio`, tracks betas & stable, prefers Fedora/Ubuntu 24.04) via AppManager |
| Hostlink | `24-hostlink.sh` | Local repo (`~/projects/hostlink`): rebuilds `hostlink-linux` desktop client and/or `hostlink.service` server daemon when installed |

### Dynamic installed-only modules

- **OS Packages (`recipes.d/dnf/`):** `01-upgrade.sh`, `02-autoremove.sh`, `03-clean.sh`, `04-inputactions.sh`.
- **Flatpaks (`recipes.d/flatpak/`):** `01-prune-unused.sh`, `02-update.sh`.
- **Snap (`recipes.d/snap/`):** `01-snap-refresh.sh`.
- **Firmware (`recipes.d/firmware/`):** `01-firmware.sh` (check-only unless `--firmware` or `--restart`).
- **AI Runtimes (`recipes.d/ai/`):** `01-claude-code.sh`, `02-lm-studio.sh`, `03-ollama-models.sh`, `04-nvbroadcast.sh`.
- **Dev Toolchains (`recipes.d/dev/`):** `01-sdkman.sh`, `02-gcloud-sdk.sh`, `03-vscode-extensions.sh`, `04-agent-skills.sh`, `05-distrobox.sh`.
- **Git Repositories (`recipes.d/git/`):** `01-git-docs.sh` (syncs `~/.hermes/hermes-agent`), `02-projects-sync.sh` (fetches & pulls clean git repos in `~/projects` with upstream tracking, up to 6 concurrent).
- **Self-Update (`recipes.d/self/`):** `01-self-update.sh`.
- **System Cleanup (`recipes.d/cleanup/`):** `01-docker-prune.sh`, `02-caches.sh`, `03-journal-vacuum.sh`, `04-ssd-trim.sh`, `05-podman-prune.sh`, `06-reboot-check.sh`.

## Key operating rules

1. **Active app protection.** By default, running apps (`Antigravity Desktop`, `Android Studio`, `Agy`, `Claude Code`, `Herdr`, `RustDesk`, `OpenLogi`, `Bambu Studio`, `Hostlink`, `NV Broadcast`) are skipped so active sessions are not interrupted. `--force` downloads and stages updates first, closes only for the swap (checking `_is_ancestor_process` so the script never kills its own parent IDE/terminal), and relaunches.
2. **Targeted updates.** `update --app` opens an interactive menu; `update --app <name>` force-updates one recipe; `update --force=<name>` runs the suite while only restarting `<name>`.
3. **Auto-restart (`--restart` / `-r`).** Implies `--force` and `--firmware`; reuses `REBOOT_CHECK_RC` or runs `dnf needs-restarting -r` and `firmware_reboot_pending`.
4. **Syncthing non-interference.** Never modify Syncthing config or `.stignore` from update recipes. Skip `git pull --rebase` if `git status --porcelain` is non-empty.
5. **Mandatory verification.** Always run `./test` after modifying `update`, `lib/*.sh`, `helpers/*.py`, or `recipes.d/*/*.sh`.

## Standard operating procedures

- **Add or edit a recipe:** Create or edit `recipes.d/<category>/<nn>-<name>.sh`, call `step "<Category>: <Name>"`, then run `./test`.
- **Provision a fresh node:** Clone `jaygz316/fedora-update` to `~/projects/update`, run `bash install.sh`, then run `update`.
- **Run order:** `self_update_preflight` (fetches/pulls `fedora-update` on clean tree and re-`exec`s once with `FEDORA_UPDATE_REEXEC=1` before logging/running) then `run_core_bootstrap` (core `01` to `05` sequential) then `run_parallel_modules` (`core | dnf | flatpak | snap | firmware | ai | dev | git | self` in parallel, with RPM operations serialized by `with_rpm_lock` / `rpm_lock_acquire`) then `cleanup`.
