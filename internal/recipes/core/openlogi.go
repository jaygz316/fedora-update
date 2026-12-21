package core

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jaygz316/fedora-update/internal/appswap"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// OpenLogi updates OpenLogi RPM from AprilNEA/OpenLogi and restarts openlogi-agent.service if active.
func OpenLogi() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "openlogi",
		Title:        "OpenLogi (Logitech HID++ Control)",
		RunningCheck: func() bool { return proc.IsRunning(proc.OpenLogiPIDs) },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			_, hasBin := execx.LookPath("openlogi")
			_, rpmErr := rc.Exec.Output(ctx, "rpm", "-q", "openlogi")
			if !hasBin && rpmErr != nil {
				rc.Log.SkipStep("OpenLogi", "not installed")
				return nil
			}
			rc.Log.Step("Core: OpenLogi (Logitech HID++ Control)")
			rc.Log.Action("Checking OpenLogi version...")

			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would check OpenLogi latest GitHub release and update RPM if newer.")
				return nil
			}

			curBytes, _ := rc.Exec.Output(ctx, "rpm", "-q", "--qf", "%{VERSION}", "openlogi")
			currentVer := strings.TrimSpace(string(curBytes))
			if currentVer == "" && hasBin {
				vo, _ := rc.Exec.Output(ctx, "openlogi", "--version")
				currentVer = reSemver.FindString(string(vo))
			}

			rel, err := netx.LatestGitHubRelease(ctx, "AprilNEA/OpenLogi")
			if err != nil || rel.Tag() == "" {
				rc.Log.Warn("Unable to query latest OpenLogi release from GitHub; continuing...")
				return nil
			}
			latestTag := rel.Tag()
			latestVer := strings.TrimPrefix(latestTag, "v")
			if currentVer != "" && currentVer == latestVer {
				rc.Log.Ok("OpenLogi up to date (" + currentVer + ").")
				return nil
			}

			if proc.IsRunning(proc.OpenLogiPIDs) && !rc.Force {
				rc.Log.Skip("OpenLogi desktop window is open; update (" + currentVer + " -> " + latestVer + ") is available (use --force to update).")
				return nil
			}

			var pkgArch string
			switch rc.Arch {
			case "amd64", "x86_64":
				pkgArch = "amd64"
			case "arm64", "aarch64":
				pkgArch = "arm64"
			default:
				rc.Log.Warn("Unsupported architecture for OpenLogi RPM: " + rc.Arch)
				return nil
			}

			reAsset := regexp.MustCompile(`^openlogi-.*-linux-` + regexp.QuoteMeta(pkgArch) + `\.rpm$`)
			rpmURL := ""
			for _, a := range rel.Assets {
				if reAsset.MatchString(a.Name) && a.DownloadURL() != "" {
					rpmURL = a.DownloadURL()
					break
				}
			}
			if rpmURL == "" {
				rpmURL = "https://github.com/AprilNEA/OpenLogi/releases/download/" + latestTag + "/openlogi-" + latestTag + "-linux-" + pkgArch + ".rpm"
			}

			curDisp := currentVer
			if curDisp == "" {
				curDisp = "none"
			}
			rc.Log.Info("Updating OpenLogi (" + curDisp + " -> " + latestVer + ")...")
			rc.Log.Action("Downloading OpenLogi RPM (OpenLogi keeps running)...")
			tmpDir, err := os.MkdirTemp("", "openlogi-update-*")
			if err != nil {
				return err
			}
			defer func() { _ = os.RemoveAll(tmpDir) }()
			rpmFile := filepath.Join(tmpDir, "openlogi-"+latestVer+"-linux-"+pkgArch+".rpm")
			if err := netx.FastDownload(ctx, rc.LogFilePath, rpmURL, rpmFile); err != nil {
				rc.Log.Warn("Failed to download OpenLogi RPM from " + rpmURL + "; continuing...")
				return err
			}

			restartAgent := func() {
				if _, ok := execx.LookPath("systemctl"); !ok {
					return
				}
				_, _ = rc.Exec.Output(ctx, "systemctl", "--user", "daemon-reload")
				if _, err := rc.Exec.Output(ctx, "systemctl", "--user", "is-active", "--quiet", "openlogi-agent.service"); err == nil {
					rc.Log.Action("Restarting openlogi-agent user service...")
					_, _ = rc.Exec.Output(ctx, "systemctl", "--user", "restart", "openlogi-agent.service")
				}
			}

			if appswap.SwapRPMApp(ctx, appswap.RPMParams{
				AppName:       "OpenLogi",
				RPMFile:       rpmFile,
				Matcher:       proc.OpenLogiPIDs,
				DesktopID:     "openlogi",
				FallbackCmd:   "openlogi-desktop",
				PostInstallFn: restartAgent,
				Force:         rc.Force,
				DryRun:        rc.Opts.DryRun,
				LogFilePath:   rc.LogFilePath,
				Log:           rc.Log,
				Exec:          rc.Exec,
				Locks:         rc.Locks,
			}) {
				rc.Log.Ok("OpenLogi updated to " + latestVer + ".")
			}
			return nil
		},
	}
}
