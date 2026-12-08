# fedora-update

A modular, recipe-based 1-click maintenance and toolchain sync suite for a fleet of Fedora machines.

## How it works

* **Core Entrypoint (`update`)**: Thin CLI dispatcher (~230 lines) sourcing modular helpers in `lib/*.sh`.
* **Shared Libraries (`lib/`)**: Single-purpose Bash modules for logging/locks (`logging.sh`), process lifecycle (`process.sh`), app swaps (`apps.sh`, `rpm-app.sh`), recipe selection (`selector.sh`), parallel wave execution (`runner.sh`), and auto-restart (`restart.sh`).
* **Isolated Tool Recipes (`recipes.d/`)**: Every toolchain, runtime, and cleanup task lives in its own small recipe file.
* **Fault Isolation**: Each recipe is verified with `bash -n` before execution.
* **Verification Gate (`./test`)**: Automated syntax, helper compilation, CLI flag, and dry-run step-order verification, also run in `.github/workflows/ci.yml`.

## Quickstart

```bash
git clone https://github.com/jaygz316/fedora-update ~/projects/update
bash ~/projects/update/install.sh
update
```

## Usage

```bash
update              # Full run: core bootstrap -> parallel module wave -> cleanup
update-all          # Same + SSD TRIM (fstrim -av)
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

| Key | What it does | Recipe directory |
| :--- | :--- | :--- |
| `core` | Baseline tools on every node (C/C++, Python/uv, Node/npm, Rust, Bun, Go, Docker, Android SDK/Studio, Antigravity Desktop, Agy, Herdr, Syncthing, RustDesk, OpenLogi) | `recipes.d/core/` |
| `dnf` | DNF system upgrade, autoremove, cache clean, InputActions KWin ABI rebuild | `recipes.d/dnf/` |
| `flatpak` | Flatpak app and runtime updates, prune unused | `recipes.d/flatpak/` |
| `snap` | Snap package refresh | `recipes.d/snap/` |
| `firmware` | LVFS firmware checks and `--firmware` / `-r` installs (`fwupdmgr`) | `recipes.d/firmware/` |
| `ai` | Claude Code, LM Studio, Ollama models, NV Broadcast | `recipes.d/ai/` |
| `dev` | SDKMAN, gcloud, VS Code extensions, Agent Skills, Distrobox | `recipes.d/dev/` |
| `git` | Git pull on Hermes agent framework | `recipes.d/git/` |
| `self` | Git pull on this `fedora-update` repo | `recipes.d/self/` |
| `cleanup` | Docker/Podman prune, caches, journal vacuum, reboot check | `recipes.d/cleanup/` |

## Project structure

```
fedora-update/
├── update                 # Thin CLI entrypoint (~230 lines)
├── update-all             # Wrapper: exec update --trim "$@"
├── install.sh             # Bootstrap symlinks, permissions, Syncthing & watcher
├── test                   # Automated verification gate
├── .github/workflows/     # GitHub Actions CI running ./test
├── lib/                   # Modular Bash libraries (logging, process, apps, selector, runner, restart, rpm-app)
├── helpers/               # Python helpers (android_canary.py, asar_icon.py, sync_agent_configs.py)
├── recipes.d/             # Isolated tool recipes by category
├── AGENTS.md              # Agent operating manual
└── README.md
```

## Logs

Every run is saved to `~/.local/state/update/last-update.log` and archived as `update_YYYYMMDD_HHMMSS.log` (last 10 kept).
