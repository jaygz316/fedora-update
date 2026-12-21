// Package dnf contains DNF system update, cleanup, and KWin InputActions ABI rebuild recipes.
package dnf

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// Upgrade refreshes metadata and runs dnf upgrade -y with filtered progress output.
func Upgrade() recipe.Recipe {
	return recipe.Recipe{
		Module: "dnf",
		Slug:   "upgrade",
		Title:  "Refreshing and upgrading DNF packages",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("dnf"); !ok {
				rc.Log.SkipStep("DNF Upgrade", "dnf not found")
				return nil
			}

			if !rc.Opts.DryRun {
				if b, err := os.ReadFile("/etc/dnf/dnf.conf"); err == nil && !strings.Contains(string(b), "\nmax_parallel_downloads") && !strings.HasPrefix(string(b), "max_parallel_downloads") {
					_ = rc.Exec.RunSilentLog(ctx, "sudo", "sed", "-i", `/^\[main\]/a max_parallel_downloads=10`, "/etc/dnf/dnf.conf")
				}
			}

			rc.Log.Step("System: Refreshing and upgrading DNF packages")
			if rc.Opts.DryRun {
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "upgrade", "--refresh", "-y")
				return nil
			}

			changed := false
			rc.Log.Action("Refreshing metadata & resolving updates in a single pass...")
			code, _ := rc.Exec.StreamLines(ctx, "sudo", []string{"dnf", "upgrade", "--refresh", "-y"}, nil, func(line string) {
				switch {
				case util.ContainsAny(line, "Upgrading:", "Installing:", "Removing:", "Replacing:", "Replaced:"):
					changed = true
					rc.Log.Printf("  %s%s%s\n", ui.Cyan, line, ui.Reset)
				case util.ContainsAny(line, "Total download size", "Downloading Packages"):
					rc.Log.Printf("  %s%s%s\n", ui.Bold, line, ui.Reset)
				case strings.Contains(line, "Running transaction"):
					changed = true
					rc.Log.Action("Applying package updates (this may take several minutes if kernel/drivers update)...")
				case strings.Contains(line, "Preparing"):
					rc.Log.Printf("  %s... %s%s\n", ui.Cyan, line, ui.Reset)
				case util.ContainsAny(line, "Upgrading ", "Installing ", "Cleanup ", "Reinstalling "):
					rc.Log.Printf("  %s-->%s %s\n", ui.Cyan, ui.Reset, line)
				case util.ContainsAny(line, "Running scriptlet", "akmods", "dracut"):
					rc.Log.Printf("  %s--> [system hook] %s%s\n", ui.Yellow, line, ui.Reset)
				case util.ContainsAny(line, "Nothing to do", "Dependencies resolved", "Complete!"):
					rc.Log.Printf("  %s%s%s\n", ui.Green, line, ui.Reset)
				case util.ContainsAny(line, "Transaction failed", "check for package", "Error", "Problem", "wrong key", "conflicts with"):
					rc.Log.Printf("  %s%s%s\n", ui.Red, line, ui.Reset)
				}
			})
			if changed || code != 0 {
				rc.State.DNFChanged.Store(true)
			}
			if code != 0 {
				rc.Log.Warn(fmt.Sprintf("DNF upgrade had issues (exit %d), continuing...", code))
			}
			return nil
		},
	}
}
