package core

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// MicroEditor installs or updates Micro editor and its plugins.
func MicroEditor() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "micro-editor",
		Title:  "Micro Editor",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Micro Editor")
			if _, ok := execx.LookPath("micro"); !ok {
				rc.Log.Bootstrap("Installing Micro editor...")
				if err := rc.Exec.RunOrDry(ctx, "sudo", "dnf", "install", "-y", "micro"); err != nil {
					_ = rc.Exec.RunBash(ctx, `curl -s https://getmic.ro | bash && mv micro "$HOME/.local/bin/"`)
				}
			}
			if _, ok := execx.LookPath("micro"); ok {
				_ = rc.Exec.RunSilentLog(ctx, "micro", "-plugin", "update")
				rc.Log.Ok("Micro editor + plugins up to date.")
			} else {
				rc.Log.Warn("Micro editor installation could not be completed.")
			}
			return nil
		},
	}
}
