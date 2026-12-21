package core

import (
	"context"
	"regexp"

	"github.com/jaygz316/fedora-update/internal/appswap"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// RustDesk updates RustDesk RPM from rustdesk/rustdesk GitHub releases using appswap.SyncGitHubRPM.
func RustDesk() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "rustdesk",
		Title:        "RustDesk Remote Desktop",
		RunningCheck: func(s proc.Snapshot) bool { return len(proc.RustDeskSessionPIDsFrom(s)) > 0 },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			return appswap.SyncGitHubRPM(ctx, appswap.GitHubRPMConfig{
				AppName:         "RustDesk",
				StepTitle:       "Core: RustDesk Remote Desktop",
				BinName:         "rustdesk",
				RPMName:         "rustdesk",
				Repo:            "rustdesk/rustdesk",
				RunningSkipVerb: "has an active window or session",
				Matcher:         proc.RustDeskSessionPIDs,
				DesktopID:       "rustdesk",
				FallbackCmd:     "rustdesk",
				ArchMap: func(goArch string) (string, bool) {
					switch goArch {
					case "amd64", "x86_64":
						return "x86_64", true
					case "arm64", "aarch64":
						return "aarch64", true
					default:
						return "", false
					}
				},
				AssetPattern: func(arch string) *regexp.Regexp {
					return regexp.MustCompile(`^rustdesk-.*\.` + regexp.QuoteMeta(arch) + `\.rpm$`)
				},
				FallbackURL: func(tag, ver, arch string) string {
					return "https://github.com/rustdesk/rustdesk/releases/download/" + tag + "/rustdesk-" + ver + "-0." + arch + ".rpm"
				},
				FileName:    func(ver, arch string) string { return "rustdesk-" + ver + "." + arch + ".rpm" },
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
