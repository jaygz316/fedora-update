// Package git contains Git documentation and ~/projects repository sync recipes.
package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/gitsync"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// Docs synchronizes ~/.hermes/hermes-agent and updates its editable venv when HEAD changes.
func Docs() recipe.Recipe {
	return recipe.Recipe{
		Module: "git",
		Slug:   "git-docs",
		Title:  "Synchronizing documentation repos and agent frameworks",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Git Docs: Synchronizing documentation repos and agent frameworks")
			hermes := filepath.Join(rc.HomeDir, ".hermes", "hermes-agent")
			fi, err := os.Stat(hermes)
			if err != nil || !fi.IsDir() {
				rc.Log.Ok("No Git documentation repos configured; skipping.")
				return nil
			}

			rc.Log.Action("Synchronizing 1 repositories in parallel...")
			rc.Log.Substep(1, 1, "Checking hermes-agent...")
			prevB, _ := rc.Exec.Output(ctx, "git", "-C", hermes, "rev-parse", "HEAD")
			prevHead := strings.TrimSpace(string(prevB))
			gitsync.SafeRepoUpdate(ctx, rc.Log, hermes, rc.Opts.DryRun)
			newB, _ := rc.Exec.Output(ctx, "git", "-C", hermes, "rev-parse", "HEAD")
			newHead := strings.TrimSpace(string(newB))

			venvDir := filepath.Join(hermes, "venv")
			if !rc.Opts.DryRun && newHead != "" && prevHead != newHead {
				if vfi, verr := os.Stat(venvDir); verr == nil && vfi.IsDir() {
					rc.Log.Action("Updating Hermes editable Python env...")
					vpy := filepath.Join(venvDir, "bin", "python")
					vpip := filepath.Join(venvDir, "bin", "pip")
					cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
					defer cancel()
					if _, hasUV := execx.LookPath("uv"); hasUV && isExec(vpy) {
						_, _ = rc.Exec.Output(cctx, "uv", "pip", "install", "--python", vpy, "--upgrade", "-e", hermes)
					} else if isExec(vpip) {
						_, _ = rc.Exec.Output(cctx, vpip, "install", "--upgrade", "-e", hermes)
					}
				}
			}
			rc.Log.Ok("All Git repos checked.")
			return nil
		},
	}
}

func isExec(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}
