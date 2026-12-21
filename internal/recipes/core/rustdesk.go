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

// RustDesk updates RustDesk RPM from rustdesk/rustdesk GitHub releases using SwapRPMApp.
func RustDesk() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "rustdesk",
		Title:        "RustDesk Remote Desktop",
		RunningCheck: func() bool { return proc.IsRunning(proc.RustDeskSessionPIDs) },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			_, hasBin := execx.LookPath("rustdesk")
			_, rpmErr := rc.Exec.Output(ctx, "rpm", "-q", "rustdesk")
			if !hasBin && rpmErr != nil {
				rc.Log.SkipStep("RustDesk", "not installed")
				return nil
			}
			rc.Log.Step("Core: RustDesk Remote Desktop")
			rc.Log.Action("Checking RustDesk version...")

			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would check RustDesk latest GitHub release and update RPM if newer.")
				return nil
			}

			curBytes, _ := rc.Exec.Output(ctx, "rpm", "-q", "--qf", "%{VERSION}", "rustdesk")
			currentVer := strings.TrimSpace(string(curBytes))
			if currentVer == "" && hasBin {
				vo, _ := rc.Exec.Output(ctx, "rustdesk", "--version")
				currentVer = reSemver.FindString(string(vo))
			}

			rel, err := netx.LatestGitHubRelease(ctx, "rustdesk/rustdesk")
			if err != nil || rel.Tag() == "" {
				rc.Log.Warn("Unable to query latest RustDesk release from GitHub; continuing...")
				return nil
			}
			latestTag := rel.Tag()
			latestVer := strings.TrimPrefix(latestTag, "v")
			if currentVer != "" && currentVer == latestVer {
				rc.Log.Ok("RustDesk up to date (" + currentVer + ").")
				return nil
			}

			if proc.IsRunning(proc.RustDeskSessionPIDs) && !rc.Force {
				rc.Log.Skip("RustDesk has an active window or session; update (" + currentVer + " -> " + latestVer + ") is available (use --force to update).")
				return nil
			}

			var rpmArch string
			switch rc.Arch {
			case "amd64", "x86_64":
				rpmArch = "x86_64"
			case "arm64", "aarch64":
				rpmArch = "aarch64"
			default:
				rc.Log.Warn("Unsupported architecture for RustDesk RPM: " + rc.Arch)
				return nil
			}

			reAsset := regexp.MustCompile(`^rustdesk-.*\.` + regexp.QuoteMeta(rpmArch) + `\.rpm$`)
			rpmURL := ""
			for _, a := range rel.Assets {
				if reAsset.MatchString(a.Name) && a.DownloadURL() != "" {
					rpmURL = a.DownloadURL()
					break
				}
			}
			if rpmURL == "" {
				rpmURL = "https://github.com/rustdesk/rustdesk/releases/download/" + latestTag + "/rustdesk-" + latestVer + "-0." + rpmArch + ".rpm"
			}

			curDisp := currentVer
			if curDisp == "" {
				curDisp = "none"
			}
			rc.Log.Info("Updating RustDesk (" + curDisp + " -> " + latestVer + ")...")
			rc.Log.Action("Downloading RustDesk RPM (RustDesk keeps running)...")
			tmpDir, err := os.MkdirTemp("", "rustdesk-update-*")
			if err != nil {
				return err
			}
			defer func() { _ = os.RemoveAll(tmpDir) }()
			rpmFile := filepath.Join(tmpDir, "rustdesk-"+latestVer+"."+rpmArch+".rpm")
			if err := netx.FastDownload(ctx, rc.LogFilePath, rpmURL, rpmFile); err != nil {
				rc.Log.Warn("Failed to download RustDesk RPM from " + rpmURL + "; continuing...")
				return err
			}

			if appswap.SwapRPMApp(ctx, appswap.RPMParams{
				AppName:     "RustDesk",
				RPMFile:     rpmFile,
				Matcher:     proc.RustDeskSessionPIDs,
				DesktopID:   "rustdesk",
				FallbackCmd: "rustdesk",
				Force:       rc.Force,
				DryRun:      rc.Opts.DryRun,
				LogFilePath: rc.LogFilePath,
				Log:         rc.Log,
				Exec:        rc.Exec,
				Locks:       rc.Locks,
			}) {
				rc.Log.Ok("RustDesk updated to " + latestVer + ".")
			}
			return nil
		},
	}
}
