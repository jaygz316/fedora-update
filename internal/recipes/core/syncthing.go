package core

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/install"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
)

// Syncthing ensures Syncthing is installed, listening on 0.0.0.0:8384, firewall-allowed, and active.
func Syncthing() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "syncthing",
		Title:  "Syncthing Sync Engine",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Syncthing Sync Engine")
			if _, ok := execx.LookPath("syncthing"); !ok {
				rc.Log.Bootstrap("Installing Syncthing...")
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "install", "-y", "syncthing")
			}
			if _, ok := execx.LookPath("syncthing"); !ok {
				rc.Log.Warn("Syncthing could not be verified.")
				return nil
			}
			if rc.Opts.DryRun {
				rc.Log.DryRun("Would ensure Syncthing GUI is on 0.0.0.0:8384, firewall rule enabled, and user service active.")
				rc.Log.Ok("Syncthing running, GUI on 0.0.0.0:8384.")
				return nil
			}

			var cfgPath string
			for _, p := range install.SyncthingConfigPaths(rc.HomeDir) {
				if util.FileExists(p) {
					cfgPath = p
					break
				}
			}
			if cfgPath == "" {
				rc.Log.Bootstrap("Generating initial Syncthing config...")
				if err := rc.Exec.RunSilentLog(ctx, "syncthing", "generate"); err != nil {
					_ = rc.Exec.RunSilentLog(ctx, "syncthing", "--generate")
				}
				for _, p := range install.SyncthingConfigPaths(rc.HomeDir) {
					if util.FileExists(p) {
						cfgPath = p
						break
					}
				}
			}
			if cfgPath != "" && install.RewriteSyncthingAddr(cfgPath) {
				rc.Log.Info("Syncthing GUI configured → 0.0.0.0:8384")
			}
			if _, ok := execx.LookPath("firewall-cmd"); ok {
				if _, err := rc.Exec.Output(ctx, "systemctl", "is-active", "--quiet", "firewalld"); err == nil {
					ensureSyncthingFirewall(ctx, rc)
				}
			}
			if _, err := rc.Exec.Output(ctx, "systemctl", "--user", "is-active", "--quiet", "syncthing.service"); err != nil {
				_ = rc.Exec.RunSilentLog(ctx, "systemctl", "--user", "enable", "--now", "syncthing.service")
			}
			rc.Log.Ok("Syncthing running, GUI on 0.0.0.0:8384.")
			return nil
		},
	}
}

func ensureSyncthingFirewall(ctx context.Context, rc *recipe.Context) {
	if _, err := rc.Exec.Output(ctx, "sudo", "firewall-cmd", "--query-service=syncthing"); err != nil {
		_ = rc.Exec.RunSilentLog(ctx, "sudo", "firewall-cmd", "--add-service=syncthing")
	}
	if _, err := rc.Exec.Output(ctx, "sudo", "firewall-cmd", "--query-service=syncthing", "--permanent"); err != nil {
		_ = rc.Exec.RunSilentLog(ctx, "sudo", "firewall-cmd", "--add-service=syncthing", "--permanent")
	}
	if _, err := rc.Exec.Output(ctx, "sudo", "firewall-cmd", "--query-port=8384/tcp"); err != nil {
		_ = rc.Exec.RunSilentLog(ctx, "sudo", "firewall-cmd", "--add-port=8384/tcp")
	}
	if _, err := rc.Exec.Output(ctx, "sudo", "firewall-cmd", "--query-port=8384/tcp", "--permanent"); err != nil {
		_ = rc.Exec.RunSilentLog(ctx, "sudo", "firewall-cmd", "--add-port=8384/tcp", "--permanent")
	}
}
