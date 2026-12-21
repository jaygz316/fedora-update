// Package cleanup contains post-update pruning, vacuum, TRIM, and reboot-check recipes.
package cleanup

import (
	"context"
	"sync"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// DockerPrune prunes dangling Docker images and BuildKit cache when Docker is active.
func DockerPrune() recipe.Recipe {
	return recipe.Recipe{
		Module: "cleanup",
		Slug:   "docker-prune",
		Title:  "Docker images & BuildKit caches",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("docker"); !ok {
				rc.Log.SkipStep("Docker cleanup", "inactive or not installed")
				return nil
			}
			if _, err := rc.Exec.Output(ctx, "systemctl", "is-active", "--quiet", "docker"); err != nil {
				rc.Log.SkipStep("Docker cleanup", "inactive or not installed")
				return nil
			}
			rc.Log.Step("Cleanup: Docker images & BuildKit caches")
			if rc.Opts.DryRun {
				_ = rc.Exec.RunOrDry(ctx, "docker", "image", "prune", "-f")
				if rc.Opts.DoTrim {
					_ = rc.Exec.RunOrDry(ctx, "docker", "builder", "prune", "-f", "--reserved-space", "5GB")
					_ = rc.Exec.RunOrDry(ctx, "docker", "image", "prune", "-a", "-f", "--filter", "until=168h")
				} else {
					_ = rc.Exec.RunOrDry(ctx, "docker", "builder", "prune", "-f", "--reserved-space", "15GB")
				}
				rc.Log.Ok("Docker cache optimized.")
				return nil
			}

			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				_ = rc.Exec.RunOrDry(ctx, "docker", "image", "prune", "-f")
				if rc.Opts.DoTrim {
					_ = rc.Exec.RunOrDry(ctx, "docker", "image", "prune", "-a", "-f", "--filter", "until=168h")
				}
			}()
			go func() {
				defer wg.Done()
				keep := "15GB"
				if rc.Opts.DoTrim {
					keep = "5GB"
				}
				if err := rc.Exec.RunOrDry(ctx, "docker", "builder", "prune", "-f", "--reserved-space", keep); err != nil {
					_ = rc.Exec.RunOrDry(ctx, "docker", "builder", "prune", "-f", "--keep-storage", keep)
				}
			}()
			wg.Wait()
			rc.Log.Ok("Docker cache optimized.")
			return nil
		},
	}
}
