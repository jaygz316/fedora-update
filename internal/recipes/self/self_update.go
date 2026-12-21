// Package self contains the fedora-update self-update recipe.
package self

import (
	"context"
	"os"
	"path/filepath"

	"github.com/jaygz316/fedora-update/internal/gitsync"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// SelfUpdate checks the fedora-update repository when pre-flight did not already sync it.
func SelfUpdate() recipe.Recipe {
	return recipe.Recipe{
		Module: "self",
		Slug:   "self-update",
		Title:  "Checking fedora-update suite",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Self-Update: Checking fedora-update suite")
			if rc.State.PreflightDone || os.Getenv("FEDORA_UPDATE_PREFLIGHT_DONE") == "1" || os.Getenv("FEDORA_UPDATE_REEXEC") == "1" {
				rc.Log.Ok("fedora-update suite already synced in pre-flight.")
				return nil
			}
			repoPath := rc.RepoDir
			if repoPath == "" {
				repoPath = filepath.Join(rc.HomeDir, "projects", "update")
			}
			if _, err := os.Stat(filepath.Join(repoPath, ".git")); err != nil {
				fallback := filepath.Join(rc.HomeDir, "projects", "update")
				if _, ferr := os.Stat(fallback); ferr != nil {
					rc.Log.Warn("Repo not found at " + repoPath + "; skipping.")
					return nil
				}
				repoPath = fallback
			}
			gitsync.SafeRepoUpdate(ctx, rc.Log, repoPath, rc.Opts.DryRun)
			rc.Log.Ok("fedora-update suite is up to date.")
			return nil
		},
	}
}
