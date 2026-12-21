package core

import (
	"bytes"
	"context"
	"strings"
	"sync"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// PythonCLISuite keeps baseline uv CLI tools and user Python libraries current,
// running upgrades concurrently and batching pip calls into a single invocation.
func PythonCLISuite() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "python-cli-suite",
		Title:  "Python CLI Utilities Suite",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			cliTools := []string{"esptool", "meshtastic", "openai-whisper", "mcp", "rich-click", "tabulate", "pyinstaller", "uvicorn", "websockets"}
			userLibs := []string{"google-antigravity", "google-genai", "setuptools"}

			if _, ok := execx.LookPath("uv"); ok {
				rc.Log.Step("Core: Python CLI Utilities Suite")
				rc.Log.Action("Checking and upgrading uv-managed CLI tools & user Python libraries...")

				// Run uv tool upgrade --all and pip user-lib upgrade concurrently.
				var pipBuf bytes.Buffer
				var wg sync.WaitGroup
				wg.Add(2)
				go func() {
					defer wg.Done()
					_ = rc.Exec.RunSilentLog(ctx, "uv", "tool", "upgrade", "--all")
				}()
				go func() {
					defer wg.Done()
					if rc.Opts.DryRun {
						return
					}
					if needUpgrade, _ := pythonPackagesNeedUpgrade(ctx, rc, userLibs); !needUpgrade {
						return
					}
					args := append([]string{"-m", "pip", "install", "--user", "--upgrade"}, userLibs...)
					_, _ = rc.Exec.StreamLines(ctx, "python3", args, nil, func(line string) {
						if strings.Contains(line, "Successfully installed") || strings.Contains(line, "Downloading") {
							pipBuf.WriteString("  " + ui.Cyan + "--> " + line + ui.Reset + "\n")
						}
					})
				}()
				wg.Wait()

				installedBytes, _ := rc.Exec.Output(ctx, "uv", "tool", "list", "--color", "never")
				installed := make(map[string]bool)
				for _, line := range strings.Split(string(installedBytes), "\n") {
					fields := strings.Fields(line)
					if len(fields) > 0 {
						installed[fields[0]] = true
					}
				}

				var missing []string
				for _, tool := range cliTools {
					if !installed[tool] {
						missing = append(missing, tool)
					}
				}
				if len(missing) > 0 {
					sem := make(chan struct{}, 4)
					var mwg sync.WaitGroup
					for i, tool := range missing {
						rc.Log.Substep(i+1, len(missing), "Installing missing "+tool+" via uv...")
						mwg.Add(1)
						go func(t string) {
							defer mwg.Done()
							sem <- struct{}{}
							defer func() { <-sem }()
							_ = rc.Exec.RunSilentLog(ctx, "uv", "tool", "install", "--force", t)
						}(tool)
					}
					mwg.Wait()
				}

				rc.Log.Action("Verifying user Python libraries (" + strings.Join(userLibs, " ") + ")...")
				if rc.Opts.DryRun {
					rc.Log.DryRun("Would run: python3 -m pip install --user --upgrade " + strings.Join(userLibs, " "))
				} else if pipBuf.Len() > 0 {
					rc.Log.Print(pipBuf.String())
				}
				rc.Log.Ok("Python CLI utilities synchronized.")
				return nil
			}

			if _, err := rc.Exec.Output(ctx, "python3", "-c", "import pip"); err == nil {
				rc.Log.Step("Core: Python CLI Utilities Suite")
				all := append(append([]string(nil), cliTools...), userLibs...)
				rc.Log.Action("Upgrading Python CLI tools & libraries via single pip invocation...")
				args := append([]string{"-m", "pip", "install", "--user", "--upgrade"}, all...)
				_ = rc.Exec.RunSilentLog(ctx, "python3", args...)
				rc.Log.Ok("Python CLI utilities synced via pip.")
				return nil
			}

			rc.Log.SkipStep("Python CLI Suite", "uv or pip not found")
			return nil
		},
	}
}
