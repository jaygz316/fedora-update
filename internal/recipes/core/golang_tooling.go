package core

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/ui"
)

type goProxyLatest struct {
	Version string `json:"Version"`
}

// GolangTooling installs Go if absent and updates gopls, dlv, and goplay concurrently.
func GolangTooling() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "golang-tooling",
		Title:  "Go Compiler & Developer Tooling",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Go Compiler & Developer Tooling")
			if _, ok := execx.LookPath("go"); !ok {
				rc.Log.Bootstrap("Installing Go via DNF...")
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "install", "-y", "golang")
			}
			if _, ok := execx.LookPath("go"); !ok {
				rc.Log.Warn("Go compiler could not be verified.")
				return nil
			}

			stepStart := rc.Log.StepStart()
			tools := []struct {
				bin  string
				path string
			}{
				{"gopls", "golang.org/x/tools/gopls"},
				{"dlv", "github.com/go-delve/delve/cmd/dlv"},
				{"goplay", "github.com/haya14busa/goplay/cmd/goplay"},
			}

			bufs := make([]bytes.Buffer, len(tools))
			var wg sync.WaitGroup
			for i, tool := range tools {
				wg.Add(1)
				go func(idx int, binName, modInstall string) {
					defer wg.Done()
					subLog := ui.NewLogger(&bufs[idx], rc.Log.LogWriter())
					updateGoTool(ctx, rc, subLog, binName, modInstall)
				}(i, tool.bin, tool.path)
			}
			wg.Wait()

			for i := range bufs {
				if bufs[i].Len() > 0 {
					rc.Log.Print(bufs[i].String())
				}
			}
			rc.Log.SetStepStart(stepStart)
			rc.Log.Ok("Go tooling verified.")
			return nil
		},
	}
}

func updateGoTool(ctx context.Context, rc *recipe.Context, log *ui.Logger, binName, installPath string) {
	binPath := filepath.Join(rc.HomeDir, "go", "bin", binName)
	if info, err := os.Stat(binPath); err == nil && !info.IsDir() {
		if bi, berr := buildinfo.ReadFile(binPath); berr == nil && bi.Main.Path != "" {
			curVer := bi.Main.Version
			latestURL := "https://proxy.golang.org/" + bi.Main.Path + "/@latest"
			if body, err := netx.HTTPGetBytes(ctx, latestURL, 3*time.Second, nil); err == nil {
				var p goProxyLatest
				if json.Unmarshal(body, &p) == nil && p.Version != "" && curVer == p.Version {
					log.Ok(binName + " already up to date (" + curVer + ").")
					return
				}
			}
		}
	}

	if rc.Opts.DryRun {
		log.Info("[DRY-RUN] Would install/update " + binName + " (" + installPath + "@latest)")
		return
	}
	log.Info("Installing/updating " + binName + "...")
	env := append(os.Environ(), "GOTOOLCHAIN=auto")
	if err := rc.Exec.RunSilentLogInDir(ctx, "", env, "go", "install", installPath+"@latest"); err == nil {
		log.Ok(binName + " updated.")
	} else {
		log.Warn("Failed to update " + binName + ".")
	}
}
