package core

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/env"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// BunRuntime installs or upgrades the Bun JavaScript/TypeScript runtime.
func BunRuntime() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "bun-runtime",
		Title:  "Bun JavaScript/TypeScript Runtime",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Bun JavaScript/TypeScript Runtime")
			if _, ok := execx.LookPath("bun"); !ok {
				rc.Log.Bootstrap("Installing Bun...")
				if rc.Opts.DryRun {
					rc.Log.DryRun("Would install Bun from https://bun.sh/install")
					return nil
				}
				_ = rc.Exec.RunBash(ctx, "curl -fsSL https://bun.sh/install | bash")
				env.PrependPATH(filepath.Join(rc.HomeDir, ".bun", "bin"))
				if _, ok := execx.LookPath("bun"); ok {
					v, _ := rc.Exec.Output(ctx, "bun", "--version")
					rc.Log.Ok("Bun installed (" + strings.TrimSpace(string(v)) + ").")
				} else {
					rc.Log.Warn("Bun install could not be verified.")
				}
				return nil
			}
			_ = rc.Exec.RunSilentLog(ctx, "bun", "upgrade")
			v, _ := rc.Exec.Output(ctx, "bun", "--version")
			ver := strings.TrimSpace(string(v))
			if ver == "" {
				ver = "current"
			}
			rc.Log.Ok("Bun up to date (" + ver + ").")
			return nil
		},
	}
}
