// Package flatpak contains Flatpak runtime pruning and update recipes.
package flatpak

import (
	"context"
	"fmt"
	"strings"
	"sync"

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

type splitMigration struct {
	app      string
	rt       string
	rtOrigin string
}

func reconcileSplitRuntimes(ctx context.Context, rc *recipe.Context) {
	out, err := rc.Exec.Output(ctx, "flatpak", "list", "--user", "--app", "--columns=application,runtime,origin")
	if err != nil || len(out) == 0 {
		return
	}

	type userApp struct {
		app, rt, origin string
	}
	var apps []userApp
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
		apps = append(apps, userApp{app: app, rt: rt, origin: origin})
	}
	if len(apps) == 0 {
		return
	}

	// Fan out read-only checks across 8 workers.
	migrations := make([]*splitMigration, len(apps))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, ua := range apps {
		wg.Add(1)
		go func(idx int, ua userApp) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if _, err := rc.Exec.Output(ctx, "flatpak", "info", "--user", "runtime/"+ua.rt); err == nil {
				return
			}
			if _, err := rc.Exec.Output(ctx, "flatpak", "info", "--system", "runtime/"+ua.rt); err != nil {
				return
			}
			rtOriginB, _ := rc.Exec.Output(ctx, "flatpak", "info", "--system", "--show-origin", "runtime/"+ua.rt)
			rtOrigin := strings.TrimSpace(string(rtOriginB))
			if rtOrigin == "" {
				rtOrigin = ua.origin
			}
			if rtOrigin == "" {
				rtOrigin = "flathub"
			}
			migrations[idx] = &splitMigration{app: ua.app, rt: ua.rt, rtOrigin: rtOrigin}
		}(i, ua)
	}
	wg.Wait()

	// Apply migrations sequentially in deterministic order.
	for _, m := range migrations {
		if m == nil {
			continue
		}
		rc.Log.Info("User app " + m.app + " uses system-only runtime " + m.rt + "; migrating runtime to user installation...")
		_ = rc.Exec.RunOrDry(ctx, "flatpak", "install", "--user", "-y", m.rtOrigin, "runtime/"+m.rt)
	}
}
