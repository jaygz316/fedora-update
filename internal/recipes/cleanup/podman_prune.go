package cleanup

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// PodmanPrune removes unused Podman images/containers (and full system prune when --trim is set).
func PodmanPrune() recipe.Recipe {
	return recipe.Recipe{
		Module: "cleanup",
		Slug:   "podman-prune",
		Title:  "Podman storage & dangling images",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("podman"); !ok {
				rc.Log.SkipStep("Podman cleanup", "not installed")
				return nil
			}
			rc.Log.Step("Cleanup: Podman storage & dangling images")
			_ = rc.Exec.RunOrDry(ctx, "podman", "image", "prune", "-f")
			_ = rc.Exec.RunOrDry(ctx, "podman", "container", "prune", "-f")
			if rc.Opts.DoTrim {
				_ = rc.Exec.RunOrDry(ctx, "podman", "system", "prune", "-f")
			}
			rc.Log.Ok("Podman storage optimized.")
			return nil
		},
	}
}
