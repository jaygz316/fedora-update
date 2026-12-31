package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/env"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
)

type crateResp struct {
	Crate struct {
		MaxStableVersion string `json:"max_stable_version"`
		MaxVersion       string `json:"max_version"`
	} `json:"crate"`
}

func resolveCrateLatest(body []byte) string {
	var cr crateResp
	if err := json.Unmarshal(body, &cr); err != nil {
		return ""
	}
	if cr.Crate.MaxStableVersion != "" {
		return cr.Crate.MaxStableVersion
	}
	return cr.Crate.MaxVersion
}

// RustToolchain installs/updates rustup toolchains and cargo-tauri when present.
func RustToolchain() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "rust-toolchain",
		Title:  "Rust Toolchain & Cargo Tools (rustup)",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Rust Toolchain & Cargo Tools (rustup)")
			rustupBin := filepath.Join(rc.HomeDir, ".cargo", "bin", "rustup")
			if _, ok := execx.LookPath("rustup"); !ok {
				if _, err := os.Stat(rustupBin); err != nil {
					rc.Log.Bootstrap("Installing Rustup...")
					if rc.Opts.DryRun {
						rc.Log.DryRun("Would install rustup toolchain from https://sh.rustup.rs")
						return nil
					}
					_ = rc.Exec.RunBash(ctx, "curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y --default-toolchain stable")
					env.PrependPATH(filepath.Join(rc.HomeDir, ".cargo", "bin"))
				}
			}

			if _, ok := execx.LookPath("rustup"); ok || util.FileExists(rustupBin) {
				env.PrependPATH(filepath.Join(rc.HomeDir, ".cargo", "bin"))
				if rc.Opts.DryRun {
					rc.Log.DryRun("Would run: rustup update")
				} else {
					rc.Log.Action("Checking Rust toolchains (rustup update)...")
					_, _ = rc.Exec.StreamLines(ctx, "rustup", []string{"update"}, nil, func(line string) {
						rc.Log.LogOnly(line + "\n")
						trimmed := strings.TrimSpace(line)
						low := strings.ToLower(trimmed)
						if strings.Contains(low, "syncing") || strings.Contains(low, "downloading") || strings.Contains(low, "installing") ||
							strings.Contains(low, "installed") || strings.Contains(low, "updated") || strings.Contains(low, "unchanged") {
							rc.Log.Progress(trimmed)
						}
						if strings.Contains(line, "installed") || strings.Contains(line, "updated") || strings.Contains(line, "unchanged") {
							rc.Log.Print("  " + line + "\n")
						}
					})
				}

				tauriBin := filepath.Join(rc.HomeDir, ".cargo", "bin", "cargo-tauri")
				if util.FileExists(tauriBin) {
					verOut, _ := rc.Exec.Output(ctx, "cargo", "tauri", "--version")
					current := util.SemverRe.FindString(string(verOut))
					latest := ""
					if body, err := netx.HTTPGetBytes(ctx, "https://crates.io/api/v1/crates/tauri-cli", 5*time.Second, map[string]string{"User-Agent": "fedora-update"}); err == nil {
						latest = resolveCrateLatest(body)
					}
					if current != "" && latest != "" && current == latest {
						rc.Log.Ok("tauri-cli already up to date (" + current + ").")
					} else {
						curDisp := current
						if curDisp == "" {
							curDisp = "unknown"
						}
						rc.Log.Action("Updating tauri-cli (" + curDisp + " -> " + latest + ")...")
						_ = rc.Exec.RunSilentLog(ctx, "cargo", "install", "tauri-cli", "--locked")
					}
				}
				rc.Log.Ok("Rust toolchain up to date.")
			} else {
				rc.Log.Warn("Rust toolchain installation could not be completed.")
			}
			return nil
		},
	}
}
