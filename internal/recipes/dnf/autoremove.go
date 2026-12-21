package dnf

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
)

// Autoremove removes unused DNF dependencies.
func Autoremove() recipe.Recipe {
	return recipe.Recipe{
		Module: "dnf",
		Slug:   "autoremove",
		Title:  "Removing unused DNF dependencies",
		After:  "upgrade",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("dnf"); !ok {
				rc.Log.SkipStep("DNF Autoremove", "dnf not found")
				return nil
			}
			rc.Log.Step("System: Removing unused DNF dependencies")
			if rc.Opts.DryRun {
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "autoremove", "-y")
				return nil
			}
			matched := false
			_, err := rc.Exec.StreamLines(ctx, "sudo", []string{"dnf", "autoremove", "-y"}, nil, func(line string) {
				if util.ContainsAny(line, "Removing:", "Freed space", "Nothing to do", "Complete") {
					matched = true
					rc.Log.Print("  " + line + "\n")
				}
			})
			if err != nil && !matched {
				rc.Log.Warn("DNF autoremove had issues, continuing...")
			}
			return nil
		},
	}
}
