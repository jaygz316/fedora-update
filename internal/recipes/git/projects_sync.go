package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/jaygz316/fedora-update/internal/gitsync"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// ProjectsSync fetches and fast-forwards clean git repos in ~/projects (max 12 concurrent).
func ProjectsSync() recipe.Recipe {
	return recipe.Recipe{
		Module: "git",
		Slug:   "projects-sync",
		Title:  "Pulling latest changes in ~/projects",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Git Projects: Pulling latest changes in ~/projects")
			projectsRoot := filepath.Join(rc.HomeDir, "projects")
			selfRepo := rc.RepoDir
			if r, err := filepath.EvalSymlinks(selfRepo); err == nil {
				selfRepo = r
			}
			defaultSelf := filepath.Join(rc.HomeDir, "projects", "update")

			entries, err := os.ReadDir(projectsRoot)
			if err != nil {
				rc.Log.Ok("No git repositories found in ~/projects.")
				return nil
			}
			var repos []string
			for _, e := range entries {
				repoDir := filepath.Join(projectsRoot, e.Name())
				if _, gerr := os.Stat(filepath.Join(repoDir, ".git")); gerr != nil {
					continue
				}
				realDir := repoDir
				if r, rerr := filepath.EvalSymlinks(repoDir); rerr == nil {
					realDir = r
				}
				if realDir == selfRepo || realDir == defaultSelf {
					continue
				}
				repos = append(repos, repoDir)
			}
			sort.Strings(repos)

			if len(repos) == 0 {
				rc.Log.Ok("No git repositories found in ~/projects.")
				return nil
			}
			if rc.Opts.DryRun {
				rc.Log.Info(fmt.Sprintf("[DRY-RUN] Would fetch & pull %d git repositories in ~/projects (skipping dirty or untracked repos).", len(repos)))
				return nil
			}

			rc.Log.Action(fmt.Sprintf("Syncing %d repositories in ~/projects (max 12 concurrent)...", len(repos)))
			results := make([]gitsync.SyncResult, len(repos))
			sem := make(chan struct{}, 12)
			var done atomic.Int32
			var wg sync.WaitGroup
			for i, r := range repos {
				wg.Add(1)
				go func(idx int, repoPath string) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					res := gitsync.FastForwardSync(ctx, rc.Locks, rc.Log.LogWriter(), repoPath)
					results[idx] = res
					rc.Log.Progress(fmt.Sprintf("Synced %d/%d: %s", done.Add(1), len(repos), res.Name))
				}(i, r)
			}
			wg.Wait()

			var updatedCnt, upToDateCnt, dirtyCnt, noUpstreamCnt, aheadCnt, divergedCnt, failedCnt int
			var updatedList, divergedList, failedList []string
			for _, res := range results {
				switch res.Status {
				case gitsync.StatusUpdated:
					updatedCnt++
					updatedList = append(updatedList, res.Name+" ("+res.Detail+")")
				case gitsync.StatusUpToDate:
					upToDateCnt++
				case gitsync.StatusSkipDirty:
					dirtyCnt++
				case gitsync.StatusSkipNoUpstream:
					noUpstreamCnt++
				case gitsync.StatusSkipAhead:
					aheadCnt++
				case gitsync.StatusSkipDiverged:
					divergedCnt++
					divergedList = append(divergedList, res.Name+" ("+res.Detail+")")
				case gitsync.StatusFailed:
					failedCnt++
					failedList = append(failedList, res.Name+" ("+res.Detail+")")
				}
			}

			for _, item := range updatedList {
				rc.Log.Info("Updated: " + item)
			}
			for _, item := range divergedList {
				rc.Log.Info("Skipped (diverged): " + item)
			}
			for _, item := range failedList {
				rc.Log.Warn("Failed: " + item)
			}

			summary := fmt.Sprintf("%d updated, %d up to date, %d skipped (dirty), %d skipped (no upstream)",
				updatedCnt, upToDateCnt, dirtyCnt, noUpstreamCnt)
			if aheadCnt > 0 {
				summary += fmt.Sprintf(", %d skipped (ahead)", aheadCnt)
			}
			if divergedCnt > 0 {
				summary += fmt.Sprintf(", %d skipped (diverged)", divergedCnt)
			}
			summary += fmt.Sprintf(", %d failed", failedCnt)
			rc.Log.Ok(fmt.Sprintf("Synced %d repos: %s.", len(repos), summary))
			return nil
		},
	}
}
