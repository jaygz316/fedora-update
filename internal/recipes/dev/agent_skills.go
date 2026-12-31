package dev

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/agentsync"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// AgentSkills updates npx/android skills concurrently and runs in-process agentsync with watcher install.
func AgentSkills() recipe.Recipe {
	return recipe.Recipe{
		Module: "dev",
		Slug:   "agent-skills",
		Title:  "Agent Skills & Configurations",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			agentsDir := filepath.Join(rc.HomeDir, ".agents")
			fi, err := os.Stat(agentsDir)
			if err != nil || !fi.IsDir() {
				rc.Log.SkipStep("Agent Skills directory", "not present")
				return nil
			}
			rc.Log.Step("Dev: Agent Skills & Configurations")
			rc.Log.Action("Updating Agent Skills & Configurations...")
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would run: npx -y skills update --yes --global && android skills update --all --agent=common && agy-sync pull && agy-sync secrets pull && update sync-agents --install-watcher")
				rc.Log.Ok("Agent skills updated.")
				return nil
			}

			var wg sync.WaitGroup
			var npxErr error

			if _, err := os.Stat(filepath.Join(agentsDir, ".skill-lock.json")); err == nil {
				if _, ok := execx.LookPath("npx"); ok {
					wg.Add(1)
					go func() {
						defer wg.Done()
						cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
						defer cancel()
						npxErr = rc.Exec.RunSilentLog(cctx, "npx", "-y", "skills", "update", "--yes", "--global")
					}()
				}
			}

			if _, ok := execx.LookPath("android"); ok {
				wg.Add(1)
				go func() {
					defer wg.Done()
					cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
					defer cancel()
					_ = rc.Exec.RunSilentLog(cctx, "android", "skills", "update", "--all", "--agent=common")
				}()
			}

			wg.Wait()
			if npxErr != nil {
				rc.Log.Warn("Agent skills update had issues, continuing...")
			}

			pullAgySync(ctx, rc)

			exePath := filepath.Join(rc.HomeDir, ".local", "bin", "update")
			if _, err := os.Stat(exePath); err != nil {
				if cur, eerr := os.Executable(); eerr == nil {
					exePath = cur
				}
			}
			if err := agentsync.Run(ctx, rc.HomeDir, exePath, true); err != nil {
				rc.Log.Warn("Agent config sync had issues, continuing...")
			}
			rc.Log.Ok("Agent skills & unified configurations synced.")
			return nil
		},
	}
}

func pullAgySync(ctx context.Context, rc *recipe.Context) {
	agySyncBin, ok := execx.LookPath("agy-sync")
	if !ok {
		return
	}
	agentConfigDir := filepath.Join(rc.HomeDir, "projects", "agent-config")
	if fi, err := os.Stat(agentConfigDir); err != nil || !fi.IsDir() {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := rc.Exec.RunSilentLog(pctx, agySyncBin, "pull"); err != nil {
		rc.Log.Warn("agy-sync pull skipped or had issues, continuing...")
	}
	if hasAgySecretsKey(rc.HomeDir) {
		sctx, scancel := context.WithTimeout(ctx, 60*time.Second)
		defer scancel()
		if err := rc.Exec.RunSilentLog(sctx, agySyncBin, "secrets", "pull"); err != nil {
			rc.Log.Warn("agy-sync secrets pull skipped or had issues, continuing...")
		}
	}
}

func hasAgySecretsKey(homeDir string) bool {
	if env := os.Getenv("AGY_SECRETS_KEY_FILE"); env != "" {
		if _, err := os.Stat(env); err == nil {
			return true
		}
	}
	for _, rel := range []string{
		filepath.Join(".config", "agent-config", "secrets.key"),
		filepath.Join(".config", "glitchtip-triage", "backup.key"),
	} {
		if _, err := os.Stat(filepath.Join(homeDir, rel)); err == nil {
			return true
		}
	}
	return false
}
