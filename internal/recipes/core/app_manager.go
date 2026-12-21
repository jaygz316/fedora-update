package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

func isTransientNetworkOutput(out string) bool {
	low := strings.ToLower(out)
	for _, needle := range []string{
		"temporary failure in name resolution",
		"could not resolve",
		"connection timed out",
		"connection reset",
		"tls handshake timeout",
		"network is unreachable",
	} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return false
}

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
				rc.Log.Ok("AppImages synchronized.")
				return nil
			}
			rc.Log.Action("Checking and updating AppImages in ~/Applications...")
			var out []byte
			var runErr error
			for attempt := 0; attempt < 2; attempt++ {
				cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
				out, runErr = rc.Exec.CombinedOutput(cctx, appMgr, "--update-all")
				cancel()
				if runErr == nil || attempt == 1 || !isTransientNetworkOutput(string(out)) {
					break
				}
				rc.Log.Info("Transient DNS/network error in AppManager; retrying once...")
				timer := time.NewTimer(1500 * time.Millisecond)
				select {
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
					runErr = ctx.Err()
				}
				if ctx.Err() != nil {
					break
				}
			}
			if len(out) > 0 {
				_, _ = rc.Log.LogWriter().Write(out)
				if out[len(out)-1] != '\n' {
					_, _ = rc.Log.LogWriter().Write([]byte("\n"))
				}
			}
			if runErr != nil {
				rc.Log.Warn("AppManager update check finished with warnings, continuing...")
				return nil
			}
			rc.Log.Ok("AppImages synchronized.")
			return nil
		},
	}
}
