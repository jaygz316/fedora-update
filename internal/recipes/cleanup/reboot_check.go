package cleanup

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/restart"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// RebootCheck runs dnf needs-restarting (-r and -s) plus fwupd check concurrently, and monitors Plasmashell RSS.
func RebootCheck() recipe.Recipe {
	return recipe.Recipe{
		Module:  "cleanup",
		Slug:    "reboot-check",
		Title:   "Checking for required reboots & service restarts",
		RunLast: true,
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("System: Checking for required reboots & service restarts")
			if _, ok := execx.LookPath("dnf"); ok {
				if rc.Opts.DryRun {
					_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "needs-restarting", "-q", "-r")
					_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "needs-restarting", "-q", "-s")
				} else {
					var (
						wg        sync.WaitGroup
						svcOut    []byte
						rebootRC  int
						fwPending bool
					)
					wg.Add(3)
					go func() {
						defer wg.Done()
						svcOut, _ = rc.Exec.Output(ctx, "sudo", "dnf", "needs-restarting", "-q", "-s")
					}()
					go func() {
						defer wg.Done()
						_, err := rc.Exec.Output(ctx, "sudo", "dnf", "needs-restarting", "-q", "-r")
						rebootRC = execx.ExitCode(err)
					}()
					go func() {
						defer wg.Done()
						fwPending = restart.FirmwareRebootPending(ctx)
					}()
					wg.Wait()

					rc.State.RebootCheckRC.Store(int32(rebootRC))
					rc.State.FirmwareReboot.Store(fwPending)
					if rebootRC == 0 && !fwPending {
						rc.Log.Ok("No reboot required.")
					} else {
						rc.Log.Printf("\n%s%s╔══════════════════════════════════════════════════════════╗%s\n", ui.Bold, ui.Red, ui.Reset)
						if rebootRC != 0 && fwPending {
							rc.Log.Printf("%s%s║  ⚠  REBOOT REQUIRED — kernel/core libs & firmware        ║%s\n", ui.Bold, ui.Red, ui.Reset)
						} else if fwPending {
							rc.Log.Printf("%s%s║  ⚠  REBOOT REQUIRED — staged firmware update pending     ║%s\n", ui.Bold, ui.Red, ui.Reset)
						} else {
							rc.Log.Printf("%s%s║  ⚠  REBOOT REQUIRED — kernel or core libs updated        ║%s\n", ui.Bold, ui.Red, ui.Reset)
						}
						rc.Log.Printf("%s%s╚══════════════════════════════════════════════════════════╝%s\n", ui.Bold, ui.Red, ui.Reset)
						if rc.Opts.AutoRestart {
							rc.Log.Printf("  %s--restart set: system will reboot after the summary.%s\n", ui.Bold, ui.Reset)
						} else {
							rc.Log.Printf("  Run: %ssystemctl reboot%s  (or re-run with %s--restart%s)\n", ui.Bold, ui.Reset, ui.Bold, ui.Reset)
						}
					}

					services := strings.TrimSpace(string(svcOut))
					if services != "" {
						rc.Log.Info("Services requiring restart:")
						for _, line := range strings.Split(services, "\n") {
							rc.Log.Print("      " + line + "\n")
						}
					} else {
						rc.Log.Ok("No services require restart.")
					}
				}
			}

			if !rc.Opts.DryRun {
				if rssKB, running := proc.PlasmashellRSSKB(); running && rssKB > 1572864 {
					rc.Log.Warn(fmt.Sprintf("Plasmashell RSS elevated after updates (%d MB); reloading desktop shell...", rssKB/1024))
					_, _ = rc.Exec.Output(ctx, "systemctl", "--user", "restart", "plasma-plasmashell.service")
					rc.Log.Ok("Desktop shell refreshed.")
				}
			}
			return nil
		},
	}
}
