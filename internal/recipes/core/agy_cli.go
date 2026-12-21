package core

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// AgyCLI installs or updates the @google/agy CLI while respecting active sessions.
func AgyCLI() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "agy-cli",
		Title:        "Agy CLI",
		RunningCheck: func() bool { return proc.IsRunning(func() []int { return proc.CLIPIDs("agy") }) },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Agy CLI")
			if _, ok := execx.LookPath("agy"); !ok {
				rc.Log.Bootstrap("Installing Agy CLI...")
				_ = rc.Exec.RunSilentLog(ctx, "npm", "install", "-g", "@google/agy")
				if _, ok := execx.LookPath("agy"); ok {
					rc.Log.Ok("Agy CLI installed.")
				} else {
					rc.Log.Warn("Agy CLI installation could not be completed.")
				}
				return nil
			}
			if proc.IsRunning(func() []int { return proc.CLIPIDs("agy") }) {
				if !rc.Force {
					rc.Log.Skip("Agy is active; skipping update (use --force to update).")
					return nil
				}
				rc.Log.Info("Updating Agy CLI (--force)...")
				if err := rc.Exec.RunSilentLog(ctx, "agy", "update"); err != nil {
					_ = rc.Exec.RunSilentLog(ctx, "npm", "install", "-g", "@google/agy")
				}
				rc.Log.Ok("Agy CLI up to date.")
				return nil
			}
			_ = rc.Exec.RunSilentLog(ctx, "agy", "update")
			rc.Log.Ok("Agy CLI up to date.")
			return nil
		},
	}
}
