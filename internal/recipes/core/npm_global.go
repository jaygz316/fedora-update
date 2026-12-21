package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/env"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// NpmGlobal ensures user-scoped npm prefix, baseline global packages, and updates npm/pnpm globals.
func NpmGlobal() recipe.Recipe {
	return recipe.Recipe{
		Module:    "core",
		Slug:      "npm-global",
		Title:     "NPM Global Configuration & Tools",
		Bootstrap: true,
		After:     "node-lts",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("npm"); !ok {
				rc.Log.SkipStep("NPM Global", "npm not found")
				return nil
			}
			rc.Log.Step("Core: NPM Global Configuration & Tools")

			prefixOut, _ := rc.Exec.Output(ctx, "npm", "config", "get", "prefix")
			npmPrefix := strings.TrimSpace(string(prefixOut))
			npmGlobal := filepath.Join(rc.HomeDir, ".npm-global")
			if npmPrefix == "/usr" || npmPrefix == "/usr/local" || npmPrefix == "" {
				rc.Log.Bootstrap("Configuring user npm prefix → " + npmGlobal)
				if !rc.Opts.DryRun {
					_ = os.MkdirAll(filepath.Join(npmGlobal, "bin"), 0o755)
					_ = os.MkdirAll(filepath.Join(npmGlobal, "lib"), 0o755)
					_ = rc.Exec.RunSilentLog(ctx, "npm", "config", "set", "prefix", npmGlobal)
					env.PrependPATH(filepath.Join(npmGlobal, "bin"))
				}
			}

			// Clean up stale staging artifacts from interrupted npm updates
			if !rc.Opts.DryRun {
				for _, pat := range []string{
					filepath.Join(npmGlobal, "lib", "node_modules", ".*-*"),
					filepath.Join(npmGlobal, "lib", "node_modules", "@google", ".*-*"),
					filepath.Join(npmGlobal, "bin", ".*-*"),
				} {
					if matches, err := filepath.Glob(pat); err == nil {
						for _, m := range matches {
							_ = os.RemoveAll(m)
						}
					}
				}
			}

			for _, pkg := range []string{"pnpm", "@google/gemini-cli"} {
				pkgDir := filepath.Join(npmGlobal, "lib", "node_modules", pkg)
				if _, err := os.Stat(pkgDir); err != nil {
					rc.Log.Bootstrap("Installing missing global NPM package " + pkg + "...")
					_ = rc.Exec.RunSilentLog(ctx, "npm", "install", "-g", pkg)
				}
			}

			if rc.Opts.DryRun {
				rc.Log.DryRun("Would check outdated global NPM packages and run npm/pnpm update -g")
			} else {
				outdatedBytes, _ := rc.Exec.Output(ctx, "npm", "outdated", "-g", "--json")
				outdated := strings.TrimSpace(string(outdatedBytes))
				if outdated != "" && outdated != "{}" {
					rc.Log.Action("Updating outdated global NPM packages...")
					_ = rc.Exec.RunSilentLog(ctx, "npm", "update", "-g")
					rc.Log.Ok("NPM global packages updated.")
				} else {
					rc.Log.Ok("NPM global config synced (all packages current).")
				}

				pnpmCmd := filepath.Join(npmGlobal, "bin", "pnpm")
				if _, err := os.Stat(pnpmCmd); err != nil {
					if p, ok := execx.LookPath("pnpm"); ok {
						pnpmCmd = p
					} else {
						pnpmCmd = ""
					}
				}
				if pnpmCmd != "" {
					pnpmHome := os.Getenv("PNPM_HOME")
					if pnpmHome == "" {
						pnpmHome = filepath.Join(rc.HomeDir, ".local", "share", "pnpm")
						_ = os.Setenv("PNPM_HOME", pnpmHome)
					}
					_ = os.MkdirAll(filepath.Join(pnpmHome, "bin"), 0o755)
					env.PrependPATH(pnpmHome)
					env.PrependPATH(filepath.Join(pnpmHome, "bin"))
					_ = rc.Exec.RunSilentLog(ctx, pnpmCmd, "update", "-g")
				}
			}

			rc.State.NpmGlobalSynced.Store(true)
			return nil
		},
	}
}
