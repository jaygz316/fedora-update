package cli

import (
	"fmt"
	"io"
	"path/filepath"
)

// PrintUsage writes CLI help text to w.
func PrintUsage(w io.Writer, argv0 string) {
	prog := filepath.Base(argv0)
	if prog == "" || prog == "." {
		prog = "update"
	}
	_, _ = fmt.Fprintf(w, `Usage: %s [COMMAND] [OPTIONS]

Fedora Fleet Maintenance & Toolchain Sync Suite.

Commands:
  (default)          Run routine maintenance (skips active GUI/session apps)
  install            Create ~/.local/bin symlinks, bootstrap Syncthing & agent watcher
  sync-agents        Synchronize ~/.agents skills, rules, subagents, and MCP configs
                     (pass --install-watcher to enable the systemd path watcher)

Options:
  --app, -a [APP]    Interactive menu to force-update specific app(s), or pass
                     app name(s) directly (e.g. update --app rustdesk)
  --force, -f        Close all running apps to apply updates, then restart them
  --force=APPS       Run full suite, but only force-restart specified app(s)
                     e.g. update --force=rustdesk,vscode
  --trim             Also perform SSD TRIM (fstrim -av)
  --restart, -r      Reboot automatically after updates if a reboot is required
                     (30s countdown; press any key to cancel). Implies --force
                     and --firmware. Without --restart, interactive runs prompt
                     to reboot when required
  --firmware         Install LVFS firmware updates (BIOS, UEFI dbx, ...) instead
                     of only checking; staged firmware applies on next reboot
  --only=MODULE      Run only one section: core|dnf|flatpak|snap|firmware|ai|dev|git|self|cleanup
  --skip=MODULES     Skip sections; comma-separated or repeated
                     e.g. --skip=dnf,flatpak  or  --skip=dnf --skip=flatpak
  --plain, --no-tui  Disable the live TUI dashboard and stream plain ANSI logs
  --dry-run, -n      Preview without making system changes
  -v, --version      Show version information
  -h, --help         Show this help

Examples:
  update             Routine maintenance (skips active GUI/session apps)
  update --app       Interactive menu to force-update specific app(s)
  update --app NAME  Immediately force-update only NAME (e.g. update -a rustdesk)
  update-all         Routine maintenance + SSD TRIM
`, prog)
}
