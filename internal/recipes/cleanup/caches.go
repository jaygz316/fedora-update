package cleanup

import (
	"context"
	"os"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// Caches clears PackageKit, uv, and pip caches.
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
			if fi, err := os.Stat("/var/cache/PackageKit"); err == nil && fi.IsDir() {
				_ = rc.Exec.RunBash(ctx, "sudo rm -rf /var/cache/PackageKit/*")
			}
			if _, ok := execx.LookPath("uv"); ok {
				cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				_, _ = rc.Exec.Output(cctx, "uv", "cache", "prune")
				cancel()
			}
			if _, err := rc.Exec.Output(ctx, "python3", "-c", "import pip"); err == nil {
				_, _ = rc.Exec.Output(ctx, "python3", "-m", "pip", "cache", "purge")
			}
			rc.Log.Ok("Caches pruned.")
			return nil
		},
	}
}
