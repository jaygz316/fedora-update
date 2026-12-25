package ai

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// OllamaModels upgrades the Ollama binary and pulls installed models concurrently (max 6 workers).
func OllamaModels() recipe.Recipe {
	return recipe.Recipe{
		Module: "ai",
		Slug:   "ollama-models",
		Title:  "Ollama Engine & Installed Models",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			ollamaBin, ok := execx.LookPath("ollama")
			if !ok {
				rc.Log.SkipStep("Ollama Engine", "not installed")
				return nil
			}
			rc.Log.Step("AI: Ollama Engine & Installed Models")
			stepStart := rc.Log.StepStart()

			cvOut, _ := rc.Exec.CombinedOutput(ctx, "ollama", "--version")
			cv := util.SemverRe.FindString(string(cvOut))
			cvDisp := cv
			if cvDisp == "" {
				cvDisp = "unknown"
			}
			rc.Log.Action("Checking Ollama version (current: " + cvDisp + ")...")

			lv := ""
			if !rc.Opts.DryRun {
				if rel, err := netx.LatestGitHubRelease(ctx, "ollama/ollama"); err == nil {
					lv = util.SemverRe.FindString(rel.Tag())
				}
			}

			if cv != "" && lv != "" && cv == lv {
				rc.Log.Ok("Ollama up to date (" + cv + ").")
			} else if lv != "" {
				if rc.Opts.DryRun {
					rc.Log.Info("[DRY-RUN] Would upgrade Ollama (" + cv + " -> " + lv + ")")
				} else {
					rc.Log.Info("Upgrading Ollama (" + cv + " -> " + lv + ")...")
					olArch := "amd64"
					if rc.Arch == "arm64" || rc.Arch == "aarch64" {
						olArch = "arm64"
					}
					prefix := "/usr/local"
					if ollamaBin != "" {
						prefix = filepath.Dir(filepath.Dir(ollamaBin))
					}
					upgraded := false
					_, svcErr := os.Stat("/etc/systemd/system/ollama.service")
					_, hasZstd := execx.LookPath("zstd")
					if svcErr == nil && hasZstd {
						tmpDir, err := os.MkdirTemp("/var/tmp", "ollama-upgrade-*")
						if err == nil {
							archive := filepath.Join(tmpDir, "ollama-linux-"+olArch+".tar.zst")
							rc.Log.Action("Downloading ollama-linux-" + olArch + ".tar.zst (" + lv + ")...")
							dlURL := "https://ollama.com/download/ollama-linux-" + olArch + ".tar.zst"
							if netx.FastDownload(ctx, rc.Log.LogWriter(), dlURL, archive) == nil {
								rc.Log.Action("Extracting Ollama " + lv + " to " + prefix + "...")
								_ = rc.Exec.RunSilentLog(ctx, "sudo", "rm", "-rf", filepath.Join(prefix, "lib", "ollama"))
								_ = rc.Exec.RunSilentLog(ctx, "sudo", "install", "-o0", "-g0", "-m755", "-d", filepath.Join(prefix, "bin"), filepath.Join(prefix, "lib", "ollama"))
								cmd := fmt.Sprintf("zstd -T0 -dc %q | sudo tar -xf - -C %q", archive, prefix)
								if rc.Exec.RunBash(ctx, cmd) == nil {
									_ = rc.Exec.RunSilentLog(ctx, "sudo", "systemctl", "restart", "ollama")
									upgraded = true
									rc.Log.Ok("Ollama binary upgraded to " + lv + ".")
								}
							}
							_ = os.RemoveAll(tmpDir)
						}
					}
					if !upgraded {
						rc.Log.Action("Running official Ollama installer...")
						if err := rc.Exec.RunBash(ctx, "curl -fsSL https://ollama.com/install.sh | sh"); err != nil {
							rc.Log.Warn("Ollama update failed, continuing...")
						}
					}
					rc.Log.Action("Waiting for Ollama daemon to initialize...")
					for i := 0; i < 10; i++ {
						if _, err := rc.Exec.Output(ctx, "ollama", "list"); err == nil {
							break
						}
						time.Sleep(time.Second)
					}
				}
			}

			listOut, err := rc.Exec.Output(ctx, "ollama", "list")
			if err != nil {
				rc.Log.Warn("Ollama not running; skipping model updates.")
				return nil
			}
			var models []string
			lines := strings.Split(string(listOut), "\n")
			for i := 1; i < len(lines); i++ {
				fields := strings.Fields(lines[i])
				if len(fields) > 0 && fields[0] != "" {
					models = append(models, fields[0])
				}
			}
			if len(models) == 0 {
				rc.Log.SetStepStart(stepStart)
				rc.Log.Ok("No local Ollama models installed.")
				return nil
			}

			rc.Log.Info(fmt.Sprintf("Updating %d installed Ollama models concurrently...", len(models)))
			bufs := make([]bytes.Buffer, len(models))
			sem := make(chan struct{}, 6)
			var done atomic.Int32
			var wg sync.WaitGroup
			for i, m := range models {
				wg.Add(1)
				go func(idx int, model string) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					sub := ui.NewLogger(&bufs[idx], io.Discard)
					sub.SetStepStart(time.Now())
					sub.Substep(idx+1, len(models), "Pulling "+model+"...")
					if rc.Opts.DryRun {
						sub.Info("[DRY-RUN] Would pull " + model)
					} else if _, err := rc.Exec.Output(ctx, "ollama", "pull", model); err == nil {
						sub.Ok(model + " up to date.")
					} else {
						sub.Warn("Failed to pull '" + model + "', continuing...")
					}
					rc.Log.Progress(fmt.Sprintf("Pulled %d/%d: %s", done.Add(1), len(models), model))
				}(i, m)
			}
			wg.Wait()

			for i := range bufs {
				if bufs[i].Len() > 0 {
					rc.Log.Print(bufs[i].String())
				}
			}
			rc.Log.SetStepStart(stepStart)
			rc.Log.Ok("All Ollama models updated.")
			return nil
		},
	}
}
