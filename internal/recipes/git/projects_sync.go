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

// ProjectsSync clones missing canonical repos (max 6 concurrent) and fetches/fast-forwards clean git repos in ~/projects (max 12 concurrent).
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

			var toClone []ProjectSpec
			var nonGitExisting []string
			for _, spec := range CanonicalProjects() {
				dest := filepath.Join(projectsRoot, spec.Dir)
				if _, serr := os.Stat(dest); os.IsNotExist(serr) {
					toClone = append(toClone, spec)
				} else if _, gerr := os.Stat(filepath.Join(dest, ".git")); gerr != nil {
					nonGitExisting = append(nonGitExisting, spec.Dir)
				}
			}

			if len(repos) == 0 && len(toClone) == 0 {
				for _, dir := range nonGitExisting {
					rc.Log.Warn(dir + " exists without .git; skipping auto-clone.")
				}
				rc.Log.Ok("No git repositories found in ~/projects.")
				return nil
			}
			if rc.Opts.DryRun {
				for _, dir := range nonGitExisting {
					rc.Log.Warn(dir + " exists without .git; skipping auto-clone.")
				}
				if len(toClone) > 0 {
					rc.Log.Info(fmt.Sprintf("[DRY-RUN] Would clone %d missing canonical repo(s) and fetch & pull %d existing git repo(s) in ~/projects.", len(toClone), len(repos)))
				} else {
					rc.Log.Info(fmt.Sprintf("[DRY-RUN] Would fetch & pull %d git repositories in ~/projects (skipping dirty or untracked repos).", len(repos)))
				}
				return nil
			}

			for _, dir := range nonGitExisting {
				rc.Log.Warn(dir + " exists without .git; skipping auto-clone.")
			}

			total := len(toClone) + len(repos)
			if len(toClone) > 0 {
				rc.Log.Action(fmt.Sprintf("Cloning %d missing repo(s) (max 6 concurrent) and syncing %d existing repo(s) in ~/projects (max 12 concurrent)...", len(toClone), len(repos)))
			} else {
				rc.Log.Action(fmt.Sprintf("Syncing %d repositories in ~/projects (max 12 concurrent)...", len(repos)))
			}

			results := make([]gitsync.SyncResult, total)
			cloneSem := make(chan struct{}, 6)
			pullSem := make(chan struct{}, 12)
			var done atomic.Int32
			var wg sync.WaitGroup

			for i, spec := range toClone {
				wg.Add(1)
				go func(idx int, s ProjectSpec) {
					defer wg.Done()
					cloneSem <- struct{}{}
					defer func() { <-cloneSem }()
					dest := filepath.Join(projectsRoot, s.Dir)
					res := gitsync.CloneRepo(ctx, rc.Locks, rc.Log.LogWriter(), dest, s.URL, s.Branch, s.PrimaryRemote(), s.UpstreamName, s.UpstreamURL)
					results[idx] = res
					rc.Log.Progress(fmt.Sprintf("Synced %d/%d: %s", done.Add(1), total, res.Name))
				}(i, spec)
			}

			offset := len(toClone)
			for i, r := range repos {
				wg.Add(1)
				go func(idx int, repoPath string) {
					defer wg.Done()
					pullSem <- struct{}{}
					defer func() { <-pullSem }()
					res := gitsync.FastForwardSync(ctx, rc.Locks, rc.Log.LogWriter(), repoPath)
					results[idx] = res
					rc.Log.Progress(fmt.Sprintf("Synced %d/%d: %s", done.Add(1), total, res.Name))
				}(offset+i, r)
			}
			wg.Wait()

			var clonedCnt, updatedCnt, upToDateCnt, dirtyCnt, noUpstreamCnt, aheadCnt, divergedCnt, failedCnt int
			var clonedList, updatedList, divergedList, failedList []string
			for _, res := range results {
				switch res.Status {
				case gitsync.StatusCloned:
					clonedCnt++
					clonedList = append(clonedList, res.Name+" ("+res.Detail+")")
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

			for _, item := range clonedList {
				rc.Log.Info("Cloned: " + item)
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

			summary := ""
			if clonedCnt > 0 {
				summary += fmt.Sprintf("%d cloned, ", clonedCnt)
			}
			summary += fmt.Sprintf("%d updated, %d up to date, %d skipped (dirty), %d skipped (no upstream)",
				updatedCnt, upToDateCnt, dirtyCnt, noUpstreamCnt)
			if aheadCnt > 0 {
				summary += fmt.Sprintf(", %d skipped (ahead)", aheadCnt)
			}
			if divergedCnt > 0 {
				summary += fmt.Sprintf(", %d skipped (diverged)", divergedCnt)
			}
			summary += fmt.Sprintf(", %d failed", failedCnt)
			rc.Log.Ok(fmt.Sprintf("Synced %d repos: %s.", total, summary))
			return nil
		},
	}
}
