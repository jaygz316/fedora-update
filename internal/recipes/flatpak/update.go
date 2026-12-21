package flatpak

import (
	"context"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// Update masks downgraded Flatpaks, updates all applications and runtimes, and sweeps orphans.
func Update() recipe.Recipe {
	return recipe.Recipe{
		Module: "flatpak",
		Slug:   "update",
		Title:  "Updating applications and runtimes",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("flatpak"); !ok {
				rc.Log.SkipStep("Flatpak Update", "flatpak not found")
				return nil
			}
			rc.Log.Step("Flatpaks: Updating applications and runtimes")
			if !rc.Opts.DryRun {
				maskDowngradedFlatpaks(ctx, rc)
			}
			rc.Log.Action("Checking remotes for application and runtime updates...")
			if err := rc.Exec.RunOrDry(ctx, "flatpak", "update", "-y"); err != nil {
				rc.Log.Warn("Flatpak update had issues; trying --no-static-deltas...")
				_ = rc.Exec.RunOrDry(ctx, "flatpak", "update", "--no-static-deltas", "-y")
			}
			if !rc.Opts.DryRun {
				_, _ = rc.Exec.Output(ctx, "flatpak", "uninstall", "--unused", "-y")
			}
			rc.Log.Ok("Flatpaks updated.")
			return nil
		},
	}
}

func maskDowngradedFlatpaks(ctx context.Context, rc *recipe.Context) {
	out, err := rc.Exec.Output(ctx, "flatpak", "list", "--app", "--columns=application,origin,installation")
	if err != nil {
		return
	}
	arch := rc.Arch
	switch arch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	}

	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		app, origin := fields[0], fields[1]
		inst := ""
		if len(fields) >= 3 {
			inst = fields[2]
		}
		if app == "" || origin == "" {
			continue
		}
		maskArgs := []string{"mask"}
		infoArgs := []string{"info"}
		if inst == "user" {
			maskArgs = append(maskArgs, "--user")
			infoArgs = append(infoArgs, "--user")
		} else if inst != "" {
			infoArgs = append(infoArgs, "--"+inst)
		}
		maskedB, _ := rc.Exec.Output(ctx, "flatpak", maskArgs...)
		masked := string(maskedB)

		localB, _ := rc.Exec.Output(ctx, "flatpak", append(infoArgs, app)...)
		remoteB, _ := rc.Exec.Output(ctx, "flatpak", "remote-info", origin, "app/"+app+"/"+arch+"/master")
		lts := parseFlatpakDate(string(localB))
		rts := parseFlatpakDate(string(remoteB))
		if lts.IsZero() || rts.IsZero() {
			continue
		}
		if strings.Contains(masked, app) {
			if rts.After(lts) {
				rc.Log.Info("Newer " + app + " upstream; unmasking...")
				rmArgs := append(append([]string(nil), maskArgs...), "--remove", app)
				_, _ = rc.Exec.Output(ctx, "flatpak", rmArgs...)
			}
			continue
		}
		if lts.After(rts) {
			rc.Log.Info("Remote rollback for " + app + " detected; masking...")
			addArgs := append(append([]string(nil), maskArgs...), app)
			_, _ = rc.Exec.Output(ctx, "flatpak", addArgs...)
		}
	}
}

func parseFlatpakDate(info string) time.Time {
	for _, line := range strings.Split(info, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "Date:") {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(trimmed, "Date:"))
		fields := strings.Fields(val)
		if len(fields) >= 2 {
			val = fields[0] + " " + fields[1]
		}
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05 -0700"} {
			if t, err := time.Parse(layout, val); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}
