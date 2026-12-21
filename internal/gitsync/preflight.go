package gitsync

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// ResolveRepoDir locates the fedora-update git repository root.
func ResolveRepoDir() string {
	if envDir := os.Getenv("FEDORA_UPDATE_REPO"); envDir != "" {
		if isDir(filepath.Join(envDir, ".git")) {
			return envDir
		}
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		for i := 0; i < 3; i++ {
			if isDir(filepath.Join(dir, ".git")) {
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	home, err := os.UserHomeDir()
	if err == nil {
		cand := filepath.Join(home, "projects", "update")
		if isDir(filepath.Join(cand, ".git")) {
			return cand
		}
	}
	return ""
}

// SelfUpdatePreflight fetches and pulls the fedora-update repo when clean; if HEAD advances,
// it rebuilds the Go binary, swaps it atomically over the running executable, and re-execs once.
func SelfUpdatePreflight(ctx context.Context, opts cli.Options, repoDir string, log *ui.Logger) bool {
	if os.Getenv("FEDORA_UPDATE_REEXEC") == "1" || opts.DryRun {
		return os.Getenv("FEDORA_UPDATE_REEXEC") == "1"
	}
	for _, sk := range opts.SkipModules {
		if sk == "self" {
			return false
		}
	}
	if repoDir == "" || !isDir(filepath.Join(repoDir, ".git")) {
		return false
	}

	dirty, _ := gitOutput(ctx, 15*time.Second, repoDir, "", "status", "--porcelain")
	if dirty != "" {
		log.Skip("Local changes in fedora-update; skipping pre-flight self-update.")
		return false
	}
	upstream, err := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "@{u}")
	if err != nil || upstream == "" {
		return false
	}
	if err := gitRunToLog(ctx, 20*time.Second, repoDir, gitFastSSHCommand, log.LogWriter(), "fetch", "--quiet", "origin"); err != nil {
		log.Warn("Could not fetch origin for fedora-update (offline or unreachable); continuing with local copy.")
		return false
	}
	localHead, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "HEAD")
	upstreamHead, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "@{u}")
	if localHead != "" && upstreamHead != "" && localHead == upstreamHead {
		_ = os.Setenv("FEDORA_UPDATE_PREFLIGHT_DONE", "1")
		return true
	}

	oldShort, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "--short", "HEAD")
	if err := gitRunToLog(ctx, 30*time.Second, repoDir, gitFastSSHCommand, log.LogWriter(), "pull", "--rebase", "--autostash", "--quiet"); err != nil {
		log.Warn("Pre-flight pull failed for fedora-update; continuing with local copy.")
		return false
	}
	newShort, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "--short", "HEAD")
	if oldShort == newShort || newShort == "" {
		_ = os.Setenv("FEDORA_UPDATE_PREFLIGHT_DONE", "1")
		return true
	}

	exePath, err := os.Executable()
	if err != nil {
		log.Warn("Updated repo but could not resolve executable path for rebuild.")
		return true
	}
	if resolved, rerr := filepath.EvalSymlinks(exePath); rerr == nil {
		exePath = resolved
	}
	if _, err := exec.LookPath("go"); err != nil {
		log.Warn("fedora-update pulled new commits, but 'go' is unavailable to rebuild.")
		return true
	}

	tmpBin := filepath.Join(filepath.Dir(exePath), fmt.Sprintf(".update.new.%d", os.Getpid()))
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(cctx, "go", "build", "-ldflags=-s -w", "-o", tmpBin, "./cmd/update")
	build.Dir = repoDir
	if err := build.Run(); err != nil {
		_ = os.Remove(tmpBin)
		log.Warn("fedora-update rebuild failed after pull; continuing with current binary.")
		return true
	}
	if err := os.Rename(tmpBin, exePath); err != nil {
		_ = os.Remove(tmpBin)
		log.Warn("fedora-update binary swap failed after pull; continuing with current binary.")
		return true
	}

	log.Ok(fmt.Sprintf("fedora-update updated (%s -> %s); restarting with latest version...", oldShort, newShort))
	env := append(os.Environ(), "FEDORA_UPDATE_REEXEC=1")
	_ = syscall.Exec(exePath, os.Args, env)
	return true
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
