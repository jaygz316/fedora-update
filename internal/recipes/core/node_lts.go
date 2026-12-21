package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/env"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// NodeLTS updates Node.js LTS via nvm (if installed) or falls back to DNF.
func NodeLTS() recipe.Recipe {
	return recipe.Recipe{
		Module:    "core",
		Slug:      "node-lts",
		Title:     "Node.js Runtime",
		Bootstrap: true,
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Node.js Runtime")
			nodeUpdated := false

			nvmDir := os.Getenv("NVM_DIR")
			if nvmDir == "" {
				nvmDir = filepath.Join(rc.HomeDir, ".nvm")
			}
			nvmSh := filepath.Join(nvmDir, "nvm.sh")
			if info, err := os.Stat(nvmSh); err == nil && info.Size() > 0 {
				out, err := rc.Exec.Output(ctx, "bash", "-c", fmt.Sprintf(`source %q >/dev/null 2>&1 && type -t nvm >/dev/null && printf "%%s|%%s" "$(nvm current 2>/dev/null || true)" "$(nvm version-remote --lts 2>/dev/null || true)"`, nvmSh))
				if err == nil {
					cur, remote, ok := strings.Cut(strings.TrimSpace(string(out)), "|")
					cur = strings.TrimSpace(cur)
					remote = strings.TrimSpace(remote)
					if ok && remote != "" && remote != "N/A" {
						if cur != "" && cur == remote {
							rc.Log.Ok("Node.js (nvm LTS) up to date (" + cur + ").")
							nodeUpdated = true
						} else if rc.Opts.DryRun {
							rc.Log.Info("[DRY-RUN] Would install Node.js LTS (" + remote + " via nvm)...")
							nodeUpdated = true
						} else {
							if cur == "" {
								cur = "none"
							}
							rc.Log.Action(fmt.Sprintf("Updating Node.js via nvm (%s -> %s)...", cur, remote))
							script := fmt.Sprintf(`source %q >/dev/null 2>&1 && (nvm install --lts --reinstall-packages-from=current || nvm install --lts) && nvm alias default 'lts/*' && nvm use --silent default`, nvmSh)
							if err := rc.Exec.RunBash(ctx, script); err == nil {
								env.RefreshNVMPath()
								verOut, _ := rc.Exec.Output(ctx, "node", "-v")
								ver := strings.TrimSpace(string(verOut))
								if ver == "" {
									ver = remote
								}
								rc.Log.Ok("Node.js updated to " + ver + ".")
								nodeUpdated = true
							} else {
								rc.Log.Warn("Failed to update Node.js via nvm.")
							}
						}
					}
				}
			}

			if !nodeUpdated {
				if _, ok := execx.LookPath("node"); ok {
					verOut, _ := rc.Exec.Output(ctx, "node", "-v")
					rc.Log.Ok("Node.js active (" + strings.TrimSpace(string(verOut)) + ").")
				} else {
					rc.Log.Bootstrap("Installing Node.js via DNF...")
					if err := rc.Exec.RunOrDry(ctx, "sudo", "dnf", "install", "-y", "nodejs", "npm"); err == nil {
						if _, ok := execx.LookPath("node"); ok {
							verOut, _ := rc.Exec.Output(ctx, "node", "-v")
							rc.Log.Ok("Node.js installed (" + strings.TrimSpace(string(verOut)) + ").")
						} else {
							rc.Log.Warn("Node.js installation could not be verified.")
						}
					} else {
						rc.Log.Warn("Failed to install Node.js via DNF.")
					}
				}
			}
			return nil
		},
	}
}
