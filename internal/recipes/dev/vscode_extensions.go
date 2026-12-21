package dev

import (
	"context"
	"os"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// VSCodeExtensions updates VS Code extensions in place (never killing the open editor).
func VSCodeExtensions() recipe.Recipe {
	return recipe.Recipe{
		Module:       "dev",
		Slug:         "vscode-extensions",
		Title:        "Visual Studio Code extensions",
		RunningCheck: func(s proc.Snapshot) bool { return len(proc.VSCodePIDsFrom(s)) > 0 },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("code"); !ok {
				rc.Log.SkipStep("Visual Studio Code", "not installed")
				return nil
			}
			rc.Log.Step("Dev: Visual Studio Code extensions")
			rc.Log.Action("Checking Visual Studio Code extensions...")
			running := proc.IsRunning(proc.VSCodePIDs)
			if running && !rc.Force {
				rc.Log.Skip("VS Code is running; skipping extension updates (use --force to update in place).")
				return nil
			}
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would update Visual Studio Code extensions (VS Code stays open)...")
				return nil
			}
			if err := rc.Exec.RunSilentLogInDir(ctx, "", append(os.Environ(), "NODE_NO_WARNINGS=1"), "code", "--update-extensions", "--force"); err != nil {
				rc.Log.Warn("VS Code extension update had issues, continuing...")
			}
			rc.Log.Ok("VS Code extensions updated.")
			if running {
				rc.Log.Info("VS Code stayed open; reload the window if it prompts for updated extensions.")
			}
			return nil
		},
	}
}
