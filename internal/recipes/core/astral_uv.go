package core

import (
	"context"
	"os"
	"path/filepath"

	"github.com/jaygz316/fedora-update/internal/env"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// AstralUV installs or self-updates uv and upgrades uv-managed Python runtimes.
func AstralUV() recipe.Recipe {
	return recipe.Recipe{
		Module:    "core",
		Slug:      "astral-uv",
		Title:     "Astral uv package manager",
		Bootstrap: true,
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Astral uv package manager")
			if _, ok := execx.LookPath("uv"); !ok {
				rc.Log.Bootstrap("Installing Astral uv...")
				if rc.Opts.DryRun {
					rc.Log.DryRun("Would install Astral uv from https://astral.sh/uv/install.sh")
					return nil
				}
				_ = rc.Exec.RunBash(ctx, "curl -LsSf https://astral.sh/uv/install.sh | sh")
				env.PrependPATH(filepath.Join(rc.HomeDir, ".cargo", "bin"))
				env.PrependPATH(filepath.Join(rc.HomeDir, ".local", "bin"))
				return nil
			}
			_ = rc.Exec.RunSilentLog(ctx, "uv", "self", "update")
			uvPyDir := filepath.Join(rc.HomeDir, ".local", "share", "uv", "python")
			if entries, err := os.ReadDir(uvPyDir); err == nil && len(entries) > 0 {
				rc.Log.Action("Upgrading installed uv Python runtimes...")
				_ = rc.Exec.RunSilentLog(ctx, "uv", "python", "upgrade")
			}
			rc.Log.Ok("uv up to date.")
			return nil
		},
	}
}
