package core

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

func findAppManager(home string) string {
	if p, ok := execx.LookPath("app-manager"); ok {
		return p
	}
	for _, cand := range []string{
		filepath.Join(home, ".local", "bin", "app-manager"),
		filepath.Join(home, "Applications", "AppManager"),
	} {
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return cand
		}
	}
	return ""
}

// AppManager triggers AppManager --update-all when installed.
func AppManager() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "app-manager",
		Title:  "AppImage Manager (AppManager)",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			appMgr := findAppManager(rc.HomeDir)
			if appMgr == "" {
				rc.Log.SkipStep("AppManager", "not installed")
				return nil
			}
			rc.Log.Step("Core: AppImage Manager (AppManager)")
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would check and update installed AppImages...")
			} else {
				rc.Log.Action("Checking and updating AppImages in ~/Applications...")
				cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
				defer cancel()
				if err := rc.Exec.Run(cctx, appMgr, "--update-all"); err != nil {
					rc.Log.Warn("AppManager update check finished with warnings, continuing...")
				}
			}
			rc.Log.Ok("AppImages synchronized.")
			return nil
		},
	}
}
