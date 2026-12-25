// Package dnf contains DNF system update, cleanup, and KWin InputActions ABI rebuild recipes.
package dnf

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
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

			progress := newDNFProgress(rc.Log)
			rc.Log.Action("Refreshing metadata & resolving updates in a single pass...")
			code, _ := rc.Exec.StreamLines(ctx, "sudo", []string{"dnf", "upgrade", "--refresh", "-y"}, nil, progress.Feed)
			if progress.Changed() || code != 0 {
				rc.State.DNFChanged.Store(true)
			}
			if code != 0 {
				rc.Log.Warn(fmt.Sprintf("DNF upgrade had issues (exit %d), continuing...", code))
				return nil
			}
			rc.Log.Ok(progress.Summary())
			return nil
		},
	}
}
