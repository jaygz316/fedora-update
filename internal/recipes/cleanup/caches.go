package cleanup

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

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
			if fi, err := os.Stat("/var/cache/PackageKit"); err == nil && fi.IsDir() {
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
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = rc.Exec.Output(ctx, "python3", "-m", "pip", "cache", "purge")
			}()
			wg.Wait()
			rc.Log.Ok("Caches pruned.")
			return nil
		},
	}
}
