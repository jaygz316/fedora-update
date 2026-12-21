package cleanup

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

func hasPipPurgeableCache(home string) bool {
	cacheHome := os.Getenv("XDG_CACHE_HOME")
	if cacheHome == "" {
		cacheHome = filepath.Join(home, ".cache")
	}
	entries, err := os.ReadDir(filepath.Join(cacheHome, "pip"))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Name() != "selfcheck" {
			return true
		}
	}
	return false
}

// Caches clears PackageKit, uv, and pip caches concurrently.
func Caches() recipe.Recipe {
	return recipe.Recipe{
		Module: "cleanup",
		Slug:   "caches",
		Title:  "PackageKit & development caches",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Cleanup: PackageKit & development caches")
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would prune PackageKit, uv, and pip caches.")
				rc.Log.Ok("Caches pruned.")
				return nil
			}
			var wg sync.WaitGroup
			if entries, err := os.ReadDir("/var/cache/PackageKit"); err == nil && len(entries) > 0 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_ = rc.Exec.RunBash(ctx, "sudo rm -rf /var/cache/PackageKit/*")
				}()
			}
			if _, ok := execx.LookPath("uv"); ok {
				wg.Add(1)
				go func() {
					defer wg.Done()
					cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
					defer cancel()
					_, _ = rc.Exec.Output(cctx, "uv", "cache", "prune")
				}()
			}
			if hasPipPurgeableCache(rc.HomeDir) {
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, _ = rc.Exec.Output(ctx, "python3", "-m", "pip", "cache", "purge")
				}()
			}
			wg.Wait()
			rc.Log.Ok("Caches pruned.")
			return nil
		},
	}
}
