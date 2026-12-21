package core

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// GitHubCLI installs gh if missing and upgrades installed gh extensions.
func GitHubCLI() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "github-cli",
		Title:  "GitHub CLI (gh)",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: GitHub CLI (gh)")
			if _, ok := execx.LookPath("gh"); !ok {
				rc.Log.Bootstrap("Installing GitHub CLI...")
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "install", "-y", "gh")
			}
			if _, ok := execx.LookPath("gh"); ok {
				if _, err := rc.Exec.Output(ctx, "gh", "auth", "status"); err == nil {
					_ = rc.Exec.RunSilentLog(ctx, "gh", "extension", "upgrade", "--all")
				}
				rc.Log.Ok("GitHub CLI ready.")
			} else {
				rc.Log.Warn("GitHub CLI installation could not be completed.")
			}
			return nil
		},
	}
}
