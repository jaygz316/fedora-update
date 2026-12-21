package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/env"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

type nodeIndexEntry struct {
	Version string          `json:"version"`
	LTS     json.RawMessage `json:"lts"`
}

// fetchLatestNodeLTS streams nodejs.org/dist/index.json and returns at the first LTS entry.
func fetchLatestNodeLTS(ctx context.Context) string {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, "https://nodejs.org/dist/index.json", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "fedora-update/1.0")
	resp, err := netx.HTTPClient().Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	dec := json.NewDecoder(resp.Body)
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('[') {
		return ""
	}
	for dec.More() {
		var entry nodeIndexEntry
		if err := dec.Decode(&entry); err != nil {
			return ""
		}
		var ltsName string
		if json.Unmarshal(entry.LTS, &ltsName) == nil && ltsName != "" {
			return entry.Version
		}
	}
	return ""
}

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
				_, currentNode := env.ResolveNVMNodeBin(nvmDir)
				if rc.Opts.DryRun {
					disp := currentNode
					if disp == "" {
						disp = "none"
					}
					rc.Log.Info("[DRY-RUN] Would check latest Node.js LTS via nodejs.org (current nvm: " + disp + ")...")
					nodeUpdated = true
				} else if remoteLTS := fetchLatestNodeLTS(ctx); remoteLTS != "" {
					if currentNode != "" && currentNode == remoteLTS {
						rc.Log.Ok("Node.js (nvm LTS) up to date (" + currentNode + ").")
						nodeUpdated = true
					} else {
						cur := currentNode
						if cur == "" {
							cur = "none"
						}
						rc.Log.Action(fmt.Sprintf("Updating Node.js via nvm (%s -> %s)...", cur, remoteLTS))
						script := fmt.Sprintf(`source %q >/dev/null 2>&1 && (nvm install --lts --reinstall-packages-from=current || nvm install --lts) && nvm alias default 'lts/*' && nvm use --silent default`, nvmSh)
						if err := rc.Exec.RunBash(ctx, script); err == nil {
							env.RefreshNVMPath()
							verOut, _ := rc.Exec.Output(ctx, "node", "-v")
							ver := strings.TrimSpace(string(verOut))
							if ver == "" {
								ver = remoteLTS
							}
							rc.Log.Ok("Node.js updated to " + ver + ".")
							nodeUpdated = true
						} else {
							rc.Log.Warn("Failed to update Node.js via nvm.")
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
