package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/androidcanary"
	"github.com/jaygz316/fedora-update/internal/appswap"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// AndroidStudioCanary keeps Android Studio Preview (Canary) updated via atomic tarball swap.
func AndroidStudioCanary() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "android-studio-canary",
		Title:        "Android Studio Latest Preview (Canary)",
		RunningCheck: func() bool { return proc.IsRunning(proc.AndroidStudioPIDs) },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Android Studio Latest Preview (Canary)")
			const studioDir = "/opt/android-studio-preview"

			// Clean up empty legacy directory if present
			legacyDir := filepath.Join(rc.HomeDir, ".local", "opt", "android-studio-preview")
			if entries, err := os.ReadDir(legacyDir); err == nil && len(entries) == 0 {
				_ = os.Remove(legacyDir)
			}

			if rc.Arch != "amd64" && rc.Arch != "x86_64" {
				rc.Log.Warn("Android Studio Preview Linux builds are only available for x86_64 (detected: " + rc.Arch + ").")
				return nil
			}

			ensureLaunchers := func() {
				if rc.Opts.DryRun {
					return
				}
				appsDir := filepath.Join(rc.HomeDir, ".local", "share", "applications")
				binDir := filepath.Join(rc.HomeDir, ".local", "bin")
				_ = os.MkdirAll(appsDir, 0o755)
				_ = os.MkdirAll(binDir, 0o755)

				iconPath := filepath.Join(studioDir, "bin", "studio.svg")
				if !fileExists(iconPath) && fileExists(filepath.Join(studioDir, "bin", "studio.png")) {
					iconPath = filepath.Join(studioDir, "bin", "studio.png")
				}
				studioBin := filepath.Join(studioDir, "bin", "studio.sh")
				desktopFile := filepath.Join(appsDir, "android-studio-preview.desktop")
				if b, err := os.ReadFile(desktopFile); err != nil || !strings.Contains(string(b), "Exec="+studioBin) {
					entry := "[Desktop Entry]\nName=Android Studio Preview\nExec=" + studioBin + "\nIcon=" + iconPath + "\nType=Application\nTerminal=false\nCategories=Development;IDE;\n"
					_ = os.WriteFile(desktopFile, []byte(entry), 0o644)
					desktopDir := filepath.Join(rc.HomeDir, "Desktop")
					if info, err := os.Stat(desktopDir); err == nil && info.IsDir() {
						dst := filepath.Join(desktopDir, "android-studio-preview.desktop")
						_ = os.WriteFile(dst, []byte(entry), 0o755)
					}
				}

				wrapperPath := filepath.Join(binDir, "android-studio-preview")
				wantExec := `exec "` + studioBin + `"`
				if b, err := os.ReadFile(wrapperPath); err != nil || !strings.Contains(string(b), wantExec) {
					wrapper := "#!/usr/bin/env bash\n" + wantExec + " \"$@\"\n"
					_ = os.WriteFile(wrapperPath, []byte(wrapper), 0o755)
				}
			}

			currentBuild := readTrimmed(filepath.Join(studioDir, "build.txt"))
			currentVer := readTrimmed(filepath.Join(studioDir, ".version"))

			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would check Android Studio Canary metadata and update " + studioDir + " if newer.")
				return nil
			}

			meta, err := androidcanary.Resolve(ctx, androidcanary.DefaultConfig())
			if err == nil {
				if meta.Build != "" && meta.Build != "none" && currentBuild != "" && currentBuild == meta.Build {
					disp := meta.Version
					if disp == "" {
						disp = currentBuild
					}
					rc.Log.Ok("Android Studio Preview up to date (" + disp + ").")
					ensureLaunchers()
					return nil
				}
				if meta.Version != "" && currentVer != "" && currentVer == meta.Version {
					rc.Log.Ok("Android Studio Preview up to date (" + meta.Version + ").")
					ensureLaunchers()
					return nil
				}
				curDisp := currentVer
				if curDisp == "" {
					curDisp = currentBuild
				}
				return appswap.SyncTarApp(ctx, appswap.TarParams{
					AppName:     "Android Studio",
					TargetDir:   studioDir,
					DownloadURL: meta.DownloadURL,
					LatestVer:   meta.Version,
					CurrentVer:  curDisp,
					Matcher:     proc.AndroidStudioPIDs,
					DesktopID:   "android-studio-preview",
					FallbackCmd: filepath.Join(studioDir, "bin", "studio.sh"),
					LauncherFn:  ensureLaunchers,
					UseSudo:     true,
					Force:       rc.Force,
					DryRun:      rc.Opts.DryRun,
					LogFilePath: rc.LogFilePath,
					Log:         rc.Log,
					Exec:        rc.Exec,
				})
			}

			if info, serr := os.Stat(studioDir); serr == nil && info.IsDir() {
				disp := currentVer
				if disp == "" {
					disp = currentBuild
				}
				if disp == "" {
					disp = "installed"
				}
				rc.Log.Ok("Android Studio Preview verified (" + disp + ").")
				ensureLaunchers()
			} else {
				rc.Log.Warn("Android Studio Canary metadata unavailable; skipping install.")
			}
			return nil
		},
	}
}

func readTrimmed(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
