// Package self contains the fedora-update self-update recipe.
package self

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jaygz316/fedora-update/internal/gitsync"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// SelfUpdate checks the fedora-update repository when pre-flight did not already sync it,
// surfaces any pre-flight warnings, and rebuilds the installed binary if HEAD moved or drifted.
func SelfUpdate() recipe.Recipe {
	return recipe.Recipe{
		Module: "self",
		Slug:   "self-update",
		Title:  "Checking fedora-update suite",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Self-Update: Checking fedora-update suite")
			for _, w := range rc.State.PreflightWarnings {
				rc.Log.Warn(w)
			}
			if rc.State.PreflightDone || os.Getenv("FEDORA_UPDATE_PREFLIGHT_DONE") == "1" || os.Getenv("FEDORA_UPDATE_REEXEC") == "1" {
				if rc.State.PreflightSummary != "" {
					rc.Log.Ok(rc.State.PreflightSummary + ".")
				} else {
					rc.Log.Ok("fedora-update suite already synced in pre-flight.")
				}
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

			var beforeHead string
			if !rc.Opts.DryRun {
				beforeHead = gitsync.RepoHead(ctx, repoPath)
			}
			gitsync.SafeRepoUpdate(ctx, rc.Log, repoPath, rc.Opts.DryRun)
			if !rc.Opts.DryRun {
				afterHead := gitsync.RepoHead(ctx, repoPath)
				dirty := gitsync.RepoDirty(ctx, repoPath)
				headMoved := beforeHead != "" && afterHead != "" && beforeHead != afterHead
				staleBin, _ := gitsync.NeedsBinaryRebuild(afterHead, dirty)
				if headMoved || staleBin {
					if exe, ok := gitsync.ResolveInstalledBinary(); ok {
						rc.Log.Action("Rebuilding fedora-update binary for next run...")
						if rerr := gitsync.RebuildBinary(ctx, repoPath, exe, rc.Log.LogWriter()); rerr != nil {
							rc.Log.Warn(fmt.Sprintf("Could not rebuild fedora-update binary: %v", rerr))
						} else {
							rc.Log.Ok("Rebuilt fedora-update binary to match latest commit.")
							return nil
						}
					}
				}
			}
			rc.Log.Ok("fedora-update suite is up to date.")
			return nil
		},
	}
}
