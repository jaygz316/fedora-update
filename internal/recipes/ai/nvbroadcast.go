package ai

import (
	"context"
	"os"
	"path/filepath"
	"regexp"

	"github.com/jaygz316/fedora-update/internal/appswap"
	"github.com/jaygz316/fedora-update/internal/execx"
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
		RunningCheck: func(s proc.Snapshot) bool { return len(proc.NVBroadcastPIDsFrom(s)) > 0 },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			return appswap.SyncGitHubRPM(ctx, appswap.GitHubRPMConfig{
				AppName:      "NV Broadcast",
				StepTitle:    "AI: NV Broadcast (NVIDIA Broadcast for Linux)",
				BinName:      "nvbroadcast",
				RPMName:      "nvbroadcast",
				Repo:         "Hkshoonya/nvidia-broadcast-linux",
				Matcher:      proc.NVBroadcastPIDs,
				DesktopID:    "com.doczeus.NVBroadcast",
				FallbackCmd:  "nvbroadcast",
				AssetPattern: func(string) *regexp.Regexp { return reNoarchRPM },
				FallbackURL: func(tag, ver, _ string) string {
					return "https://github.com/Hkshoonya/nvidia-broadcast-linux/releases/download/" + tag + "/nvbroadcast-" + ver + "-1.noarch.rpm"
				},
				PostInstallFn: func() {
					if rc.Opts.DryRun {
						return
					}
					_ = os.Remove(filepath.Join(rc.HomeDir, ".local", "bin", "nvbroadcast"))
					appsDir := filepath.Join(rc.HomeDir, ".local", "share", "applications")
					if err := os.Remove(filepath.Join(appsDir, "com.doczeus.NVBroadcast.desktop")); err == nil {
						if _, ok := execx.LookPath("update-desktop-database"); ok {
							_, _ = rc.Exec.Output(ctx, "update-desktop-database", appsDir)
						}
					}
				},
				AlwaysRunPostFn: true,
				Force:           rc.Force,
				DryRun:          rc.Opts.DryRun,
				Arch:            rc.Arch,
				LogFilePath:     rc.LogFilePath,
				Log:             rc.Log,
				Exec:            rc.Exec,
				Locks:           rc.Locks,
			})
		},
	}
}
