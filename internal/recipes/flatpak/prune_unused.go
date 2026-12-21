// Package flatpak contains Flatpak runtime pruning and update recipes.
package flatpak

import (
	"context"
	"fmt"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// PruneUnused reconciles split user/system runtimes and removes unused Flatpak runtimes.
func PruneUnused() recipe.Recipe {
	return recipe.Recipe{
		Module: "flatpak",
		Slug:   "prune-unused",
		Title:  "Pruning unused runtimes (pre-update cleanup)",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("flatpak"); !ok {
				rc.Log.SkipStep("Flatpak Prune", "flatpak not found")
				return nil
			}
			rc.Log.Step("Flatpaks: Pruning unused runtimes (pre-update cleanup)")
			rc.Log.Action("Checking for obsolete or unused Flatpak runtimes...")
			reconcileSplitRuntimes(ctx, rc)
			if rc.Opts.DryRun {
				_ = rc.Exec.RunOrDry(ctx, "flatpak", "uninstall", "--unused", "-y")
				return nil
			}
			outBytes, _ := rc.Exec.CombinedOutput(ctx, "flatpak", "uninstall", "--unused", "-y")
			out := string(outBytes)
			if strings.Contains(out, "Uninstall complete") {
				count := 0
				for _, line := range strings.Split(out, "\n") {
					if strings.Contains(line, "Uninstalling") || strings.Contains(line, "Pruning") {
						count++
					}
				}
				rc.Log.Ok(fmt.Sprintf("Pruned %d unused runtime(s) before download.", count))
			} else {
				rc.Log.Ok("No unused Flatpak runtimes found.")
			}
			return nil
		},
	}
}

func reconcileSplitRuntimes(ctx context.Context, rc *recipe.Context) {
	out, err := rc.Exec.Output(ctx, "flatpak", "list", "--user", "--app", "--columns=application,runtime,origin")
	if err != nil || len(out) == 0 {
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		app := strings.TrimSpace(cols[0])
		rt := strings.TrimSpace(cols[1])
		origin := ""
		if len(cols) >= 3 {
			origin = strings.TrimSpace(cols[2])
		}
		if app == "" || rt == "" {
			continue
		}
		if _, err := rc.Exec.Output(ctx, "flatpak", "info", "--user", "runtime/"+rt); err == nil {
			continue
		}
		if _, err := rc.Exec.Output(ctx, "flatpak", "info", "--system", "runtime/"+rt); err != nil {
			continue
		}
		rtOriginB, _ := rc.Exec.Output(ctx, "flatpak", "info", "--system", "--show-origin", "runtime/"+rt)
		rtOrigin := strings.TrimSpace(string(rtOriginB))
		if rtOrigin == "" {
			rtOrigin = origin
		}
		if rtOrigin == "" {
			rtOrigin = "flathub"
		}
		rc.Log.Info("User app " + app + " uses system-only runtime " + rt + "; migrating runtime to user installation...")
		_ = rc.Exec.RunOrDry(ctx, "flatpak", "install", "--user", "-y", rtOrigin, "runtime/"+rt)
	}
}
