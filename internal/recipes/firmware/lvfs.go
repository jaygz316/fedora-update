// Package firmware contains the LVFS / fwupd check and install recipe.
package firmware

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/restart"
)

// LVFS checks LVFS firmware updates by default, or installs them when --firmware / -r is set.
func LVFS() recipe.Recipe {
	return recipe.Recipe{
		Module: "firmware",
		Slug:   "firmware",
		Title:  "Checking LVFS hardware updates",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("fwupdmgr"); !ok {
				rc.Log.SkipStep("Firmware (LVFS)", "fwupdmgr not found")
				return nil
			}

			if !rc.Opts.FirmwareUpdate {
				rc.Log.Step("Firmware: Checking LVFS hardware updates")
				if rc.Opts.DryRun {
					rc.Log.DryRun("Would run: fwupdmgr refresh --no-unreported-check && fwupdmgr get-updates --no-unreported-check")
					return nil
				}
				rc.Log.Action("Checking LVFS metadata for device firmware updates...")
				rctx, rcancel := context.WithTimeout(ctx, 30*time.Second)
				_, _ = rc.Exec.Output(rctx, "fwupdmgr", "refresh", "--no-unreported-check")
				rcancel()

				uctx, ucancel := context.WithTimeout(ctx, 30*time.Second)
				out, err := rc.Exec.Output(uctx, "fwupdmgr", "get-updates", "--no-unreported-check")
				ucancel()
				if err == nil {
					if len(out) > 0 {
						rc.Log.Print(string(out))
					}
					rc.Log.Info("Firmware updates available — run 'update --firmware' (or -r) to install.")
				} else if execx.ExitCode(err) == 2 {
					rc.Log.Ok("All firmware up to date.")
				} else {
					rc.Log.Ok("Firmware check complete.")
				}
				return nil
			}

			rc.Log.Step("Firmware: Installing LVFS hardware updates")
			if rc.Opts.DryRun {
				_ = rc.Exec.RunOrDry(ctx, "sudo", "fwupdmgr", "update", "-y", "--no-reboot-check", "--no-unreported-check")
				return nil
			}

			rc.Log.Action("Refreshing LVFS metadata...")
			rctx, rcancel := context.WithTimeout(ctx, 60*time.Second)
			_ = rc.Exec.RunSilentLog(rctx, "sudo", "fwupdmgr", "refresh", "--force", "--no-unreported-check")
			rcancel()

			rc.Log.Action("Applying firmware updates (BIOS/UEFI updates are staged for next boot)...")
			uctx, ucancel := context.WithTimeout(ctx, 15*time.Minute)
			defer ucancel()
			fwRC, _ := rc.Exec.StreamLines(uctx, "sudo", []string{"fwupdmgr", "update", "-y", "--no-reboot-check", "--no-unreported-check"}, nil, func(line string) {
				rc.Log.LogOnly(line + "\n")
				for _, kw := range []string{"Downloading", "Writing", "Decompressing", "Scheduling", "Successfully", "reboot", "No updates", "up to date", "rror", "failed", "battery", "AC power"} {
					if strings.Contains(line, kw) {
						rc.Log.Progress(strings.TrimSpace(line))
						rc.Log.Print("  " + line + "\n")
						break
					}
				}
			})

			switch fwRC {
			case 0:
				if restart.FirmwareRebootPending(ctx) {
					rc.Log.Warn("Firmware staged — reboot to apply (or use --restart).")
				} else {
					rc.Log.Ok("Firmware updated.")
				}
			case 2:
				rc.Log.Ok("All firmware up to date.")
			default:
				rc.Log.Warn(fmt.Sprintf("fwupdmgr update exited %d (see log), continuing...", fwRC))
			}
			return nil
		},
	}
}
