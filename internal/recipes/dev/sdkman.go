// Package dev contains developer toolchain and agent-skill maintenance recipes.
package dev

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jaygz316/fedora-update/internal/recipe"
)

// SDKMAN updates the SDKMAN framework and all installed candidates.
func SDKMAN() recipe.Recipe {
	return recipe.Recipe{
		Module: "dev",
		Slug:   "sdkman",
		Title:  "SDKMAN! candidates & framework",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			initScript := filepath.Join(rc.HomeDir, ".sdkman", "bin", "sdkman-init.sh")
			fi, err := os.Stat(initScript)
			if err != nil || fi.Size() == 0 {
				rc.Log.SkipStep("SDKMAN!", "not installed")
				return nil
			}
			rc.Log.Step("Dev: SDKMAN! candidates & framework")
			rc.Log.Action("Checking SDKMAN! candidates & framework...")
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would update SDKMAN framework and upgrade candidates...")
			} else {
				script := fmt.Sprintf(`set +u; source %q; sdk selfupdate force >/dev/null 2>&1 || true; sdk update >/dev/null 2>&1 || true; echo "Y" | sdk upgrade`, initScript)
				if err := rc.Exec.RunBash(ctx, script); err != nil {
					rc.Log.Warn("SDKMAN! update had issues, continuing...")
				}
			}
			rc.Log.Ok("SDKMAN! updated.")
			return nil
		},
	}
}
