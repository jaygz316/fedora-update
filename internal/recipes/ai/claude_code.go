// Package ai contains AI CLI and runtime maintenance recipes.
package ai

import (
	"context"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// ClaudeCode updates Claude Code CLI when not already synced via npm global.
func ClaudeCode() recipe.Recipe {
	return recipe.Recipe{
		Module:       "ai",
		Slug:         "claude-code",
		Title:        "Claude Code CLI",
		RunningCheck: func() bool { return proc.IsRunning(func() []int { return proc.CLIPIDs("claude") }) },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			binPath, ok := execx.LookPath("claude")
			if !ok {
				rc.Log.SkipStep("Claude Code CLI", "not installed")
				return nil
			}
			rc.Log.Step("AI: Claude Code CLI")
			if rc.State.NpmGlobalSynced.Load() && strings.Contains(binPath, ".npm-global") {
				rc.Log.Ok("Claude Code verified (synced via NPM global).")
				return nil
			}
			if proc.IsRunning(func() []int { return proc.CLIPIDs("claude") }) {
				if !rc.Force {
					rc.Log.Skip("Claude Code is active; skipping update (use --force to update).")
					return nil
				}
				rc.Log.Info("Updating Claude Code CLI (--force)...")
				if err := rc.Exec.RunSilentLog(ctx, "claude", "update"); err != nil {
					rc.Log.Warn("Claude update had issues, continuing...")
				}
				rc.Log.Ok("Claude Code updated.")
				return nil
			}
			rc.Log.Action("Checking Claude Code version...")
			if err := rc.Exec.RunSilentLog(ctx, "claude", "update"); err != nil {
				rc.Log.Warn("Claude update had issues, continuing...")
			}
			return nil
		},
	}
}
