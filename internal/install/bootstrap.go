// Package install bootstraps fedora-update symlinks, Syncthing, and agent config syncing on a Fedora node.
package install

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/agentsync"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// Run executes the idempotent installation bootstrap (port of install.sh).
func Run(ctx context.Context, home, exePath string, dryRun bool, log *ui.Logger) error {
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	log.Printf("\n%s%s========================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
	log.Printf("%s%s  fedora-update: Install & Bootstrap    %s\n", ui.Bold, ui.Cyan, ui.Reset)
	log.Printf("%s%s========================================%s\n\n", ui.Bold, ui.Cyan, ui.Reset)

	localBin := filepath.Join(home, ".local", "bin")
	if !dryRun {
		if err := os.MkdirAll(localBin, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", localBin, err)
		}
	}

	if filepath.Dir(exePath) != localBin {
		if err := EnsureSymlinks(localBin, exePath, dryRun); err != nil {
			return err
		}
		log.Ok("Symlinks created in ~/.local/bin.")
	}

	if !dryRun {
		if _, err := exec.LookPath("syncthing"); err != nil {
			log.Info("Installing Syncthing via DNF...")
			_ = exec.CommandContext(ctx, "sudo", "dnf", "install", "-y", "syncthing").Run()
		}
		for _, cfg := range SyncthingConfigPaths(home) {
			if changed := RewriteSyncthingAddr(cfg); changed {
				log.Ok("Syncthing GUI set to 0.0.0.0:8384.")
			}
		}
		if err := exec.CommandContext(ctx, "systemctl", "--user", "enable", "--now", "syncthing.service").Run(); err == nil {
			log.Ok("Syncthing installed and running (Web UI: http://0.0.0.0:8384)")
		} else {
			log.Warn("Could not auto-start Syncthing service. Start it manually.")
		}
	} else {
		log.DryRun("Would ensure Syncthing is installed, configured on 0.0.0.0:8384, and running.")
	}

	agentsDir := filepath.Join(home, ".agents")
	if fi, err := os.Stat(agentsDir); err == nil && fi.IsDir() {
		if !dryRun {
			targetExe := filepath.Join(localBin, "update")
			if _, err := os.Stat(targetExe); err != nil {
				targetExe = exePath
			}
			_ = agentsync.Run(ctx, home, targetExe, true)
			log.Ok("Agent skills, rules, MCPs, and systemd watcher synced.")
		} else {
			log.DryRun("Would sync ~/.agents configurations and enable systemd path watcher.")
		}
	}

	targetExe := filepath.Join(localBin, "update")
	if _, err := os.Stat(targetExe); err != nil {
		targetExe = exePath
	}
	if err := InstallPluginsSyncService(ctx, home, targetExe, dryRun); err != nil {
		log.Warn("Could not install agy-plugins-sync.service: " + err.Error())
	} else if dryRun {
		log.DryRun("Would install and enable agy-plugins-sync.service user unit.")
	} else {
		log.Ok("Custom plugin login auto-update service enabled (agy-plugins-sync.service).")
	}

	pathContains := false
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p == localBin {
			pathContains = true
			break
		}
	}
	if !pathContains {
		log.Printf("\n%s[!] NOTE: ~/.local/bin is not in your current PATH.%s\n", ui.Yellow, ui.Reset)
		log.Printf("    Add the following to your ~/.bashrc or ~/.zshrc and restart your shell:\n")
		log.Printf("    %sexport PATH=\"$HOME/.local/bin:$PATH\"%s\n\n", ui.Bold, ui.Reset)
	}

	log.Printf("\nYou can now run: %s%supdate%s or %s%supdate-all%s from any terminal.\n", ui.Bold, ui.Cyan, ui.Reset, ui.Bold, ui.Cyan, ui.Reset)
	return nil
}

// EnsureSymlinks points update and update-all inside localBin to exePath.
func EnsureSymlinks(localBin, exePath string, dryRun bool) error {
	for _, name := range []string{"update", "update-all"} {
		link := filepath.Join(localBin, name)
		if cur, err := filepath.EvalSymlinks(link); err == nil && cur == exePath {
			if target, rerr := os.Readlink(link); rerr == nil && target == exePath {
				continue
			}
		}
		if dryRun {
			continue
		}
		_ = os.Remove(link)
		if err := os.Symlink(exePath, link); err != nil {
			return fmt.Errorf("symlink %s -> %s: %w", link, exePath, err)
		}
	}
	return nil
}

// SyncthingConfigPaths returns standard Syncthing config.xml locations under home.
func SyncthingConfigPaths(home string) []string {
	return []string{
		filepath.Join(home, ".local", "state", "syncthing", "config.xml"),
		filepath.Join(home, ".config", "syncthing", "config.xml"),
	}
}

// RewriteSyncthingAddr replaces <address>127.0.0.1:8384</address> with 0.0.0.0:8384 if present.
func RewriteSyncthingAddr(cfgPath string) bool {
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return false
	}
	const oldAddr = "<address>127.0.0.1:8384</address>"
	const newAddr = "<address>0.0.0.0:8384</address>"
	s := string(b)
	if !strings.Contains(s, oldAddr) {
		return false
	}
	updated := strings.ReplaceAll(s, oldAddr, newAddr)
	return os.WriteFile(cfgPath, []byte(updated), 0o600) == nil
}

// PluginsSyncServiceUnit returns the systemd user unit content for auto-updating custom Antigravity plugins on login.
func PluginsSyncServiceUnit(exePath string) string {
	return fmt.Sprintf(`[Unit]
Description=Auto-update custom Antigravity plugins from GitHub
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=%s --app custom-plugins --plain

[Install]
WantedBy=default.target
`, exePath)
}

// InstallPluginsSyncService writes ~/.config/systemd/user/agy-plugins-sync.service and enables it.
func InstallPluginsSyncService(ctx context.Context, home, exePath string, dryRun bool) error {
	if dryRun {
		return nil
	}
	if exePath == "" {
		exePath = filepath.Join(home, ".local", "bin", "update")
	}
	systemdDir := filepath.Join(home, ".config", "systemd", "user")
	if err := os.MkdirAll(systemdDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", systemdDir, err)
	}
	unitPath := filepath.Join(systemdDir, "agy-plugins-sync.service")
	want := PluginsSyncServiceUnit(exePath)
	changed := true
	if cur, err := os.ReadFile(unitPath); err == nil && string(cur) == want {
		changed = false
	}
	if changed {
		if err := os.WriteFile(unitPath, []byte(want), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", unitPath, err)
		}
		_ = exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload").Run()
	} else if exec.CommandContext(ctx, "systemctl", "--user", "is-enabled", "--quiet", "agy-plugins-sync.service").Run() == nil {
		return nil
	}
	if err := exec.CommandContext(ctx, "systemctl", "--user", "enable", "agy-plugins-sync.service").Run(); err != nil {
		return fmt.Errorf("enable agy-plugins-sync.service: %w", err)
	}
	return nil
}
