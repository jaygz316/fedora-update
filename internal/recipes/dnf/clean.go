package dnf

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// Clean clears cached DNF RPM packages.
func Clean() recipe.Recipe {
	return recipe.Recipe{
		Module: "dnf",
		Slug:   "clean",
		Title:  "Cleaning DNF package cache",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("dnf"); !ok {
				rc.Log.SkipStep("DNF Cache Clean", "dnf not found")
				return nil
			}
			rc.Log.Step("System: Cleaning DNF package cache")
			_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "clean", "packages", "-y")
			rc.Log.Ok("DNF complete.")
			return nil
		},
	}
}
