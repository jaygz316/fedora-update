package core

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
)

type herdrLatest struct {
	Version string `json:"version"`
}

// HerdrCLI installs or updates Herdr CLI (with --handoff when forced while active).
func HerdrCLI() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "herdr-cli",
		Title:        "Herdr CLI",
		RunningCheck: func(s proc.Snapshot) bool { return len(proc.CLIPIDsFrom(s, "herdr")) > 0 },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Herdr CLI")
			if _, ok := execx.LookPath("herdr"); !ok {
				rc.Log.Bootstrap("Installing Herdr CLI...")
				if rc.Opts.DryRun {
					rc.Log.DryRun("Would install Herdr CLI from https://herdr.dev/install.sh")
					return nil
				}
				_ = rc.Exec.RunBash(ctx, "curl -fsSL https://herdr.dev/install.sh | bash")
				if _, ok := execx.LookPath("herdr"); ok {
					rc.Log.Ok("Herdr CLI installed.")
				} else {
					rc.Log.Warn("Herdr CLI install could not be verified.")
				}
				return nil
			}

			cvOut, _ := rc.Exec.CombinedOutput(ctx, "herdr", "--version")
			cv := util.SemverRe.FindString(string(cvOut))
			lv := ""
			if !rc.Opts.DryRun {
				if body, err := netx.HTTPGetBytes(ctx, "https://herdr.dev/latest.json", 3*time.Second, nil); err == nil {
					var hl herdrLatest
					if json.Unmarshal(body, &hl) == nil {
						lv = util.SemverRe.FindString(hl.Version)
					}
				}
			}
			if cv != "" && lv != "" && cv == lv {
				rc.Log.Ok("Herdr up to date (" + cv + ").")
				return nil
			}
			dispLV := lv
			if dispLV == "" {
				dispLV = "latest"
			}
			if proc.IsRunning(func() []int { return proc.CLIPIDs("herdr") }) {
				if !rc.Force {
					rc.Log.Skip("Herdr is active; skipping update (use --force to update).")
					return nil
				}
				rc.Log.Info("Updating Herdr CLI with session handoff (--force)...")
				if err := rc.Exec.RunSilentLog(ctx, "herdr", "update", "--handoff"); err != nil {
					_ = rc.Exec.RunSilentLog(ctx, "herdr", "update")
				}
				rc.Log.Ok("Herdr updated to " + dispLV + ".")
				return nil
			}
			rc.Log.Info("Updating Herdr CLI...")
			_ = rc.Exec.RunSilentLog(ctx, "herdr", "update")
			rc.Log.Ok("Herdr updated to " + dispLV + ".")
			return nil
		},
	}
}
