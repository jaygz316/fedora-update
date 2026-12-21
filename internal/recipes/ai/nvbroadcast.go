package ai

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

var reNoarchRPM = regexp.MustCompile(`.*\.noarch\.rpm$`)

// NVBroadcast updates NV Broadcast noarch RPM and cleans legacy local overrides.
func NVBroadcast() recipe.Recipe {
	return recipe.Recipe{
		Module:       "ai",
		Slug:         "nvbroadcast",
		Title:        "NV Broadcast (NVIDIA Broadcast for Linux)",
		RunningCheck: func() bool { return proc.IsRunning(proc.NVBroadcastPIDs) },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			_, hasBin := execx.LookPath("nvbroadcast")
			_, rpmErr := rc.Exec.Output(ctx, "rpm", "-q", "nvbroadcast")
			if !hasBin && rpmErr != nil {
				rc.Log.SkipStep("NV Broadcast", "not installed")
				return nil
			}
			rc.Log.Step("AI: NV Broadcast (NVIDIA Broadcast for Linux)")
			rc.Log.Action("Checking NV Broadcast version...")

			cleanOverrides := func() {
				if rc.Opts.DryRun {
					return
				}
				_ = os.Remove(filepath.Join(rc.HomeDir, ".local", "bin", "nvbroadcast"))
				appsDir := filepath.Join(rc.HomeDir, ".local", "share", "applications")
				desk := filepath.Join(appsDir, "com.doczeus.NVBroadcast.desktop")
				if err := os.Remove(desk); err == nil {
					if _, ok := execx.LookPath("update-desktop-database"); ok {
						_, _ = rc.Exec.Output(ctx, "update-desktop-database", appsDir)
					}
				}
			}

			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would check NV Broadcast latest GitHub release and update RPM if newer.")
				return nil
			}

			curBytes, _ := rc.Exec.Output(ctx, "rpm", "-q", "--qf", "%{VERSION}", "nvbroadcast")
			currentVer := strings.TrimSpace(string(curBytes))

			rel, err := netx.LatestGitHubRelease(ctx, "Hkshoonya/nvidia-broadcast-linux")
			if err != nil || rel.Tag() == "" {
				rc.Log.Warn("Unable to query latest NV Broadcast release from GitHub; continuing...")
				cleanOverrides()
				return nil
			}
			latestTag := rel.Tag()
			latestVer := strings.TrimPrefix(latestTag, "v")
			if currentVer != "" && currentVer == latestVer {
				rc.Log.Ok("NV Broadcast up to date (" + currentVer + ").")
				cleanOverrides()
				return nil
			}

			if proc.IsRunning(proc.NVBroadcastPIDs) && !rc.Force {
				rc.Log.Skip("NV Broadcast is running; update (" + currentVer + " -> " + latestVer + ") is available (use --force to update).")
				return nil
			}

			rpmURL := ""
			for _, a := range rel.Assets {
				if reNoarchRPM.MatchString(a.Name) && a.DownloadURL() != "" {
					rpmURL = a.DownloadURL()
					break
				}
			}
			if rpmURL == "" {
				rpmURL = "https://github.com/Hkshoonya/nvidia-broadcast-linux/releases/download/" + latestTag + "/nvbroadcast-" + latestVer + "-1.noarch.rpm"
			}

			curDisp := currentVer
			if curDisp == "" {
				curDisp = "none"
			}
			rc.Log.Info("Updating NV Broadcast (" + curDisp + " -> " + latestVer + ")...")
			rc.Log.Action("Downloading NV Broadcast RPM (NV Broadcast keeps running)...")
			tmpDir, err := os.MkdirTemp("", "nvbroadcast-update-*")
			if err != nil {
				return err
			}
			defer func() { _ = os.RemoveAll(tmpDir) }()
			rpmFile := filepath.Join(tmpDir, "nvbroadcast-"+latestVer+".rpm")
			if err := netx.FastDownload(ctx, rc.LogFilePath, rpmURL, rpmFile); err != nil {
				rc.Log.Warn("Failed to download NV Broadcast RPM from " + rpmURL + "; continuing...")
				return err
			}

			if appswap.SwapRPMApp(ctx, appswap.RPMParams{
				AppName:       "NV Broadcast",
				RPMFile:       rpmFile,
				Matcher:       proc.NVBroadcastPIDs,
				DesktopID:     "com.doczeus.NVBroadcast",
				FallbackCmd:   "nvbroadcast",
				PostInstallFn: cleanOverrides,
				Force:         rc.Force,
				DryRun:        rc.Opts.DryRun,
				LogFilePath:   rc.LogFilePath,
				Log:           rc.Log,
				Exec:          rc.Exec,
				Locks:         rc.Locks,
			}) {
				rc.Log.Ok("NV Broadcast updated to " + latestVer + ".")
			}
			return nil
		},
	}
}
