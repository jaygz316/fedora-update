package core

import (
	"context"
	"regexp"

	"github.com/jaygz316/fedora-update/internal/appswap"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// OpenLogi updates OpenLogi RPM from AprilNEA/OpenLogi and restarts openlogi-agent.service if active.
func OpenLogi() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "openlogi",
		Title:        "OpenLogi (Logitech HID++ Control)",
		RunningCheck: func(s proc.Snapshot) bool { return len(proc.OpenLogiPIDsFrom(s)) > 0 },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			return appswap.SyncGitHubRPM(ctx, appswap.GitHubRPMConfig{
				AppName:         "OpenLogi",
				StepTitle:       "Core: OpenLogi (Logitech HID++ Control)",
				BinName:         "openlogi",
				RPMName:         "openlogi",
				Repo:            "AprilNEA/OpenLogi",
				RunningSkipVerb: "desktop window is open",
				Matcher:         proc.OpenLogiPIDs,
				DesktopID:       "openlogi",
				FallbackCmd:     "openlogi-desktop",
				ArchMap: func(goArch string) (string, bool) {
					switch goArch {
					case "amd64", "x86_64":
						return "amd64", true
					case "arm64", "aarch64":
						return "arm64", true
					default:
						return "", false
					}
				},
				AssetPattern: func(arch string) *regexp.Regexp {
					return regexp.MustCompile(`^openlogi-.*-linux-` + regexp.QuoteMeta(arch) + `\.rpm$`)
				},
				FallbackURL: func(tag, _, arch string) string {
					return "https://github.com/AprilNEA/OpenLogi/releases/download/" + tag + "/openlogi-" + tag + "-linux-" + arch + ".rpm"
				},
				FileName: func(ver, arch string) string { return "openlogi-" + ver + "-linux-" + arch + ".rpm" },
				PostInstallFn: func() {
					if _, ok := execx.LookPath("systemctl"); !ok {
						return
					}
					_, _ = rc.Exec.Output(ctx, "systemctl", "--user", "daemon-reload")
					if _, err := rc.Exec.Output(ctx, "systemctl", "--user", "is-active", "--quiet", "openlogi-agent.service"); err == nil {
						rc.Log.Action("Restarting openlogi-agent user service...")
						_, _ = rc.Exec.Output(ctx, "systemctl", "--user", "restart", "openlogi-agent.service")
					}
				},
				Force:       rc.Force,
				DryRun:      rc.Opts.DryRun,
				Arch:        rc.Arch,
				LogFilePath: rc.LogFilePath,
				Log:         rc.Log,
				Exec:        rc.Exec,
				Locks:       rc.Locks,
			})
		},
	}
}
