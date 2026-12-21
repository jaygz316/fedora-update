package dev

import (
	"context"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// Distrobox upgrades packages inside all configured Distrobox containers.
func Distrobox() recipe.Recipe {
	return recipe.Recipe{
		Module: "dev",
		Slug:   "distrobox",
		Title:  "Distrobox Containers",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("distrobox"); !ok {
				rc.Log.SkipStep("Distrobox", "not installed")
				return nil
			}
			out, _ := rc.Exec.Output(ctx, "distrobox", "list", "--no-color")
			lines := strings.Split(strings.TrimSpace(string(out)), "\n")
			hasBoxes := false
			for i := 1; i < len(lines); i++ {
				if strings.TrimSpace(lines[i]) != "" {
					hasBoxes = true
					break
				}
			}
			if !hasBoxes {
				rc.Log.SkipStep("Distrobox", "no containers configured")
				return nil
			}
			rc.Log.Step("Dev: Distrobox Containers")
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would upgrade packages inside distrobox containers...")
			} else {
				rc.Log.Action("Upgrading packages inside distrobox containers...")
				if err := rc.Exec.RunSilentLog(ctx, "distrobox", "upgrade", "--all"); err != nil {
					rc.Log.Warn("Distrobox upgrade had issues, continuing...")
				}
			}
			rc.Log.Ok("Distrobox containers updated.")
			return nil
		},
	}
}
