package core

import (
	"context"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// PythonCLISuite keeps baseline uv CLI tools and user Python libraries current.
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
				rc.Log.Action("Checking and upgrading uv-managed CLI tools...")
				_ = rc.Exec.RunSilentLog(ctx, "uv", "tool", "upgrade", "--all")
				installedBytes, _ := rc.Exec.Output(ctx, "uv", "tool", "list", "--color", "never")
				installedLines := strings.Split(string(installedBytes), "\n")
				installed := make(map[string]bool)
				for _, line := range installedLines {
					fields := strings.Fields(line)
					if len(fields) > 0 {
						installed[fields[0]] = true
					}
				}
				for i, tool := range cliTools {
					if !installed[tool] {
						rc.Log.Substep(i+1, len(cliTools), "Installing missing "+tool+" via uv...")
						_ = rc.Exec.RunSilentLog(ctx, "uv", "tool", "install", "--force", tool)
					}
				}
				rc.Log.Action("Verifying user Python libraries (" + strings.Join(userLibs, " ") + ")...")
				if rc.Opts.DryRun {
					rc.Log.DryRun("Would run: python3 -m pip install --user --upgrade " + strings.Join(userLibs, " "))
				} else {
					args := append([]string{"-m", "pip", "install", "--user", "--upgrade"}, userLibs...)
					_, _ = rc.Exec.StreamLines(ctx, "python3", args, nil, func(line string) {
						if strings.Contains(line, "Successfully installed") || strings.Contains(line, "Downloading") {
							rc.Log.Printf("  %s--> %s%s\n", "\033[0;36m", line, "\033[0m")
						}
					})
				}
				rc.Log.Ok("Python CLI utilities synchronized.")
				return nil
			}

			if _, err := rc.Exec.Output(ctx, "python3", "-c", "import pip"); err == nil {
				rc.Log.Step("Core: Python CLI Utilities Suite")
				rc.Log.Action("Checking Python CLI tools via pip...")
				all := append(append([]string(nil), cliTools...), userLibs...)
				for i, tool := range all {
					rc.Log.Substep(i+1, len(all), "Verifying "+tool+"...")
					_ = rc.Exec.RunSilentLog(ctx, "python3", "-m", "pip", "install", "--user", "--upgrade", tool)
				}
				rc.Log.Ok("Python CLI utilities synced via pip.")
				return nil
			}

			rc.Log.SkipStep("Python CLI Suite", "uv or pip not found")
			return nil
		},
	}
}
