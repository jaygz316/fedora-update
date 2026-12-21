package core

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/appswap"
	"github.com/jaygz316/fedora-update/internal/asar"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
)

var (
	reAGVersion = regexp.MustCompile(`(?m)^version:\s*(\S+)`)
	reAGBaseURL = regexp.MustCompile(`https://storage\.googleapis\.com/antigravity-public/antigravity-hub/[^/\s]+`)
)

// AntigravityDesktop keeps Google Antigravity Desktop updated from the Cloud Run manifest.
func AntigravityDesktop() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "antigravity-desktop",
		Title:        "Google Antigravity Desktop",
		RunningCheck: func(s proc.Snapshot) bool { return len(proc.AntigravityDesktopPIDsFrom(s)) > 0 },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Google Antigravity Desktop")
			agDir := filepath.Join(rc.HomeDir, ".local", "opt", "antigravity")

			desktopBin := func() string {
				cand := filepath.Join(agDir, "antigravity-app")
				if fi, err := os.Stat(cand); err == nil && fi.Mode()&0o111 != 0 {
					return cand
				}
				return filepath.Join(agDir, "antigravity")
			}

			ensureLaunchers := func() {
				if rc.Opts.DryRun {
					return
				}
				appsDir := filepath.Join(rc.HomeDir, ".local", "share", "applications")
				desktopDir := filepath.Join(rc.HomeDir, "Desktop")
				binDir := filepath.Join(rc.HomeDir, ".local", "bin")
				_ = os.MkdirAll(appsDir, 0o755)
				_ = os.MkdirAll(desktopDir, 0o755)
				_ = os.MkdirAll(binDir, 0o755)

				binPath := desktopBin()
				iconPath := filepath.Join(agDir, "icon.png")
				asarPath := filepath.Join(agDir, "resources", "app.asar")
				if util.FileExists(asarPath) && !util.FileExists(iconPath) {
					_ = asar.ExtractIcon(asarPath, iconPath)
				}
				if util.FileExists(iconPath) {
					hicolorDir := filepath.Join(rc.HomeDir, ".local", "share", "icons", "hicolor", "512x512", "apps")
					_ = os.MkdirAll(hicolorDir, 0o755)
					if b, err := os.ReadFile(iconPath); err == nil {
						_ = os.WriteFile(filepath.Join(hicolorDir, "antigravity.png"), b, 0o644)
					}
				}

				entry := "[Desktop Entry]\nName=Antigravity\nExec=" + binPath + " --no-sandbox\nIcon=" + iconPath + "\nType=Application\nTerminal=false\nCategories=Development;IDE;\nStartupWMClass=Antigravity\n"
				desktopFile := filepath.Join(appsDir, "antigravity.desktop")
				if b, err := os.ReadFile(desktopFile); err != nil || !strings.Contains(string(b), "StartupWMClass=Antigravity") || !strings.Contains(string(b), "Exec="+binPath+" --no-sandbox") {
					_ = os.WriteFile(desktopFile, []byte(entry), 0o644)
					_ = os.WriteFile(filepath.Join(desktopDir, "antigravity.desktop"), []byte(entry), 0o755)
				}

				autostartFile := filepath.Join(rc.HomeDir, ".config", "autostart", "antigravity.desktop")
				if b, err := os.ReadFile(autostartFile); err == nil && !strings.Contains(string(b), "Exec="+binPath+" --no-sandbox") {
					_ = os.WriteFile(autostartFile, []byte(entry), 0o644)
					_, _ = rc.Exec.Output(ctx, "systemctl", "--user", "daemon-reload")
				}

				wrapperPath := filepath.Join(binDir, "antigravity")
				wantExec := `exec "` + binPath + `"`
				if b, err := os.ReadFile(wrapperPath); err != nil || !strings.Contains(string(b), wantExec) {
					wrapper := "#!/bin/bash\n" + wantExec + " --no-sandbox \"$@\"\n"
					_ = os.WriteFile(wrapperPath, []byte(wrapper), 0o755)
				}
			}

			var archDir string
			switch rc.Arch {
			case "amd64", "x86_64":
				archDir = "linux-x64"
			case "arm64", "aarch64":
				archDir = "linux-arm64"
			default:
				rc.Log.Warn("Unsupported arch for Antigravity Desktop: " + rc.Arch)
				return nil
			}

			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would check Antigravity Desktop manifest and update " + agDir + " if newer.")
				return nil
			}

			const manifestURL = "https://antigravity-hub-auto-updater-974169037036.us-central1.run.app/manifest/latest-x64-linux.yml"
			body, err := netx.HTTPGetBytes(ctx, manifestURL, 5*time.Second, map[string]string{
				"x-user-staging-id": "00000000-0000-0000-0000-000000000000",
			})
			if err != nil {
				return nil
			}
			manifest := string(body)
			currentVer := util.ReadTrimmed(filepath.Join(agDir, ".version"))
			vm := reAGVersion.FindStringSubmatch(manifest)
			if vm == nil {
				return nil
			}
			latestVer := vm[1]
			if currentVer != "" && currentVer == latestVer {
				rc.Log.Ok("Antigravity Desktop up to date (" + currentVer + ").")
				ensureLaunchers()
				return nil
			}
			baseURL := reAGBaseURL.FindString(manifest)
			if baseURL == "" {
				return nil
			}
			dlURL := baseURL + "/" + archDir + "/Antigravity.tar.gz"
			return appswap.SyncTarApp(ctx, appswap.TarParams{
				AppName:     "Antigravity Desktop",
				TargetDir:   agDir,
				DownloadURL: dlURL,
				LatestVer:   latestVer,
				CurrentVer:  currentVer,
				Matcher:     proc.AntigravityDesktopPIDs,
				DesktopID:   "antigravity",
				FallbackCmd: filepath.Join(rc.HomeDir, ".local", "bin", "antigravity"),
				LauncherFn:  ensureLaunchers,
				UseSudo:     false,
				Force:       rc.Force,
				DryRun:      rc.Opts.DryRun,
				LogFilePath: rc.LogFilePath,
				Log:         rc.Log,
				Exec:        rc.Exec,
			})
		},
	}
}
