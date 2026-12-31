package dev

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/gitsync"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
)

const agyPluginsRepoURL = "https://github.com/jaygz316/agy-plugins.git"

// CustomPlugins clones/syncs ~/projects/agy-plugins, rebuilds the agy-plugins CLI if HEAD changed,
// and syncs custom Antigravity plugin files and GitHub Release binaries into ~/.gemini/config/plugins.
func CustomPlugins() recipe.Recipe {
	return recipe.Recipe{
		Module: "dev",
		Slug:   "custom-plugins",
		Title:  "Custom Antigravity Plugins",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Dev: Custom Antigravity Plugins")
			repoDir := filepath.Join(rc.HomeDir, "projects", "agy-plugins")
			cliLink := filepath.Join(rc.HomeDir, ".local", "bin", "agy-plugins")
			cliBin := filepath.Join(repoDir, "bin", "agy-plugins")

			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would sync ~/projects/agy-plugins, rebuild agy-plugins CLI if needed, and run agy-plugins sync.")
				rc.Log.Ok("Custom Antigravity plugins checked.")
				return nil
			}

			if _, err := os.Stat(filepath.Join(repoDir, ".git")); err != nil {
				if _, hasGit := execx.LookPath("git"); !hasGit {
					rc.Log.Warn("git not found; skipping custom Antigravity plugins.")
					return nil
				}
				rc.Log.Action("Cloning jaygz316/agy-plugins into ~/projects/agy-plugins...")
				res := gitsync.CloneRepo(ctx, rc.Locks, rc.Log.LogWriter(), repoDir, agyPluginsRepoURL, "main", "origin", "", "")
				if res.Status == gitsync.StatusFailed {
					rc.Log.Warn("Failed to clone agy-plugins: " + res.Detail)
					return nil
				}
			} else {
				rc.Log.Action("Syncing ~/projects/agy-plugins...")
				res := gitsync.FastForwardSync(ctx, rc.Locks, rc.Log.LogWriter(), repoDir)
				if res.Status == gitsync.StatusFailed {
					rc.Log.Warn("agy-plugins pull had issues (" + res.Detail + "); continuing with local checkout.")
				}
			}

			if !ensureAgyPluginsCLI(ctx, rc, repoDir, cliBin, cliLink) {
				return nil
			}

			rc.Log.Action("Syncing custom plugins & release binaries...")
			out, err := rc.Exec.Output(ctx, cliLink, "sync", "--repo", repoDir)
			if err != nil {
				rc.Log.Warn("agy-plugins sync had issues; see " + rc.LogFilePath + " for details.")
				if trimmed := strings.TrimSpace(string(out)); trimmed != "" {
					rc.Log.Warn(trimmed)
				}
				return nil
			}
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				if strings.Contains(line, "warn=") {
					rc.Log.Warn(line)
				} else if strings.Contains(line, "bin=updated") || !strings.Contains(line, "files=0 ") {
					rc.Log.Info(line)
				}
			}
			rc.Log.Ok("Custom Antigravity plugins synced.")
			return nil
		},
	}
}

func ensureAgyPluginsCLI(ctx context.Context, rc *recipe.Context, repoDir, cliBin, cliLink string) bool {
	headSHA := strings.TrimSpace(gitsync.RepoHead(ctx, repoDir))
	stampPath := agyPluginsStampPath(rc.HomeDir)
	prevSHA := util.ReadTrimmed(stampPath)

	needsBuild := !util.FileExists(cliBin) || (headSHA != "" && prevSHA != headSHA)
	if needsBuild {
		if _, ok := execx.LookPath("go"); !ok {
			if util.IsExec(cliLink) {
				rc.Log.Warn("Go compiler not found; using existing agy-plugins CLI.")
				return true
			}
			rc.Log.Warn("Go compiler not found; cannot build agy-plugins CLI.")
			return false
		}
		rc.Log.Action("Building agy-plugins CLI (" + util.ShortSHA(headSHA) + ")...")
		if err := os.MkdirAll(filepath.Dir(cliBin), 0o755); err != nil {
			rc.Log.Warn("Failed to create agy-plugins bin dir: " + err.Error())
			return false
		}
		newBin := cliBin + ".new"
		if err := rc.Exec.RunInDir(ctx, repoDir, nil, "go", "build", "-ldflags=-s -w", "-o", newBin, "./cmd/agy-plugins"); err != nil {
			_ = os.Remove(newBin)
			rc.Log.Warn("Failed to build agy-plugins CLI; see " + rc.LogFilePath + " for details.")
			return false
		}
		if err := os.Rename(newBin, cliBin); err != nil {
			_ = os.Remove(newBin)
			rc.Log.Warn("Failed to install agy-plugins CLI: " + err.Error())
			return false
		}
		if headSHA != "" {
			_ = os.MkdirAll(filepath.Dir(stampPath), 0o755)
			_ = os.WriteFile(stampPath, []byte(headSHA+"\n"), 0o644)
		}
	}

	if target, err := os.Readlink(cliLink); err != nil || target != cliBin {
		_ = os.MkdirAll(filepath.Dir(cliLink), 0o755)
		_ = os.Remove(cliLink)
		if err := os.Symlink(cliBin, cliLink); err != nil {
			rc.Log.Warn("Failed to symlink ~/.local/bin/agy-plugins: " + err.Error())
			return false
		}
	}
	return true
}

func agyPluginsStampPath(homeDir string) string {
	cacheHome := os.Getenv("XDG_CACHE_HOME")
	if cacheHome == "" {
		cacheHome = filepath.Join(homeDir, ".cache")
	}
	return filepath.Join(cacheHome, "fedora-update", "agy-plugins.sha")
}
