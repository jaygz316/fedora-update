// Package snap contains the Snap package refresh recipe.
package snap

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// Refresh runs sudo snap refresh when snapd is installed and active.
func Refresh() recipe.Recipe {
	return recipe.Recipe{
		Module: "snap",
		Slug:   "snap-refresh",
		Title:  "Refresh Installed Packages & Runtimes",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("snap"); !ok {
				rc.Log.SkipStep("Snap Packages", "snapd not active or not installed")
				return nil
			}
			_, sockErr := rc.Exec.Output(ctx, "systemctl", "is-active", "--quiet", "snapd.socket")
			_, svcErr := rc.Exec.Output(ctx, "systemctl", "is-active", "--quiet", "snapd")
			if sockErr != nil && svcErr != nil {
				rc.Log.SkipStep("Snap Packages", "snapd not active or not installed")
				return nil
			}
			rc.Log.Step("Snap: Refresh Installed Packages & Runtimes")
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would refresh snap packages...")
			} else {
				rc.Log.Action("Checking for snap updates...")
				if err := rc.Exec.RunSilentLog(ctx, "sudo", "snap", "refresh"); err != nil {
					rc.Log.Warn("Snap refresh had issues, continuing...")
				}
			}
			rc.Log.Ok("Snap packages up to date.")
			return nil
		},
	}
}
