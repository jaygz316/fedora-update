// Package env configures PATH, runtime environment variables, and sudo/polkit access.
package env

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// EnrichPATH prepends standard user toolchain directories and active NVM bin paths to PATH,
// and exports runtime defaults expected by subprocesses.
func EnrichPATH() {
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.Getenv("HOME")
	}

	pnpmHome := os.Getenv("PNPM_HOME")
	if pnpmHome == "" && home != "" {
		pnpmHome = filepath.Join(home, ".local", "share", "pnpm")
	}
	if pnpmHome != "" {
		_ = os.Setenv("PNPM_HOME", pnpmHome)
	}

	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, "bin"),
		filepath.Join(home, ".cargo", "bin"),
		filepath.Join(home, ".bun", "bin"),
		filepath.Join(home, ".npm-global", "bin"),
		pnpmHome,
		filepath.Join(pnpmHome, "bin"),
		filepath.Join(home, ".lmstudio", "bin"),
		filepath.Join(home, "google-cloud-sdk", "bin"),
		filepath.Join(home, "go", "bin"),
		filepath.Join(home, "Android", "Sdk", "cmdline-tools", "latest", "bin"),
		filepath.Join(home, "Android", "Sdk", "platform-tools"),
		filepath.Join(home, "Android", "Sdk", "emulator"),
		"/opt/android-studio-preview/bin",
		filepath.Join(home, ".local", "opt", "android-studio-preview", "bin"),
	}

	for _, d := range dirs {
		if d != "" {
			PrependPATH(d)
		}
	}

	RefreshNVMPath()

	_ = os.Setenv("PYTHONUNBUFFERED", "1")
	_ = os.Setenv("GIT_TERMINAL_PROMPT", "0")
	_ = os.Setenv("FORCE_COLOR", "1")
	_ = os.Setenv("CLICOLOR_FORCE", "1")
}

// PrependPATH adds dir to the front of PATH if it exists as a directory and is not yet present.
func PrependPATH(dir string) {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return
	}
	cur := os.Getenv("PATH")
	for _, p := range filepath.SplitList(cur) {
		if p == dir {
			return
		}
	}
	if cur == "" {
		_ = os.Setenv("PATH", dir)
	} else {
		_ = os.Setenv("PATH", dir+string(os.PathListSeparator)+cur)
	}
}

// RefreshNVMPath resolves the active nvm Node binary directory via a short bash subshell
// and prepends it to PATH so Go subprocesses invoke the current nvm LTS node/npm.
func RefreshNVMPath() {
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.Getenv("HOME")
	}
	nvmDir := os.Getenv("NVM_DIR")
	if nvmDir == "" {
		nvmDir = filepath.Join(home, ".nvm")
	}
	nvmSh := filepath.Join(nvmDir, "nvm.sh")
	info, err := os.Stat(nvmSh)
	if err != nil || info.Size() == 0 {
		return
	}
	_ = os.Setenv("NVM_DIR", nvmDir)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", `source "$NVM_DIR/nvm.sh" >/dev/null 2>&1 && dirname "$(command -v node)"`)
	out, err := cmd.Output()
	if err != nil {
		return
	}
	nodeBin := strings.TrimSpace(string(out))
	if nodeBin != "" {
		PrependPATH(nodeBin)
	}
}

// CleanColorEnv returns os.Environ() with FORCE_COLOR and CLICOLOR_FORCE removed and NO_COLOR=1 added.
func CleanColorEnv() []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "FORCE_COLOR=") || strings.HasPrefix(kv, "CLICOLOR_FORCE=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "NO_COLOR=1")
}
