// Package appswap provides minimal-downtime atomic swaps for tarball and RPM desktop apps.
package appswap

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// TarParams configures SyncTarApp.
type TarParams struct {
	AppName     string
	TargetDir   string
	DownloadURL string
	LatestVer   string
	CurrentVer  string
	Matcher     proc.Matcher
	DesktopID   string
	FallbackCmd string
	LauncherFn  func()
	UseSudo     bool
	Force       bool
	DryRun      bool
	LogFilePath string
	Log         *ui.Logger
	Exec        *execx.Runner
}

// SyncTarApp mirrors lib/apps.sh:sync_tar_app: downloads and stages while the app keeps running,
// stops only for the swap when forced, swaps atomically with rollback, and restarts if it was running.
func SyncTarApp(ctx context.Context, p TarParams) error {
	log := p.Log
	isRunning := func() bool { return proc.IsRunning(p.Matcher) }
	runLauncher := func() {
		if p.LauncherFn != nil {
			p.LauncherFn()
		}
	}

	cur := p.CurrentVer
	if cur == "" {
		cur = "none"
	}

	if isRunning() && !p.Force {
		log.Skip(p.AppName + " is running; skipping update (use --force to restart).")
		runLauncher()
		return nil
	}

	if p.DryRun {
		log.Info(fmt.Sprintf("[DRY-RUN] Would download & stage %s (%s -> %s) while it keeps running...", p.AppName, cur, p.LatestVer))
		if isRunning() {
			log.Info(fmt.Sprintf("[DRY-RUN] Would then shut down %s, swap in the new build, and restart it.", p.AppName))
		}
		runLauncher()
		return nil
	}

	parentDir := filepath.Dir(p.TargetDir)
	baseName := filepath.Base(p.TargetDir)
	stageDir := filepath.Join(parentDir, "."+baseName+".staging")
	oldDir := filepath.Join(parentDir, "."+baseName+".old")

	log.Info(fmt.Sprintf("Updating %s (%s -> %s)...", p.AppName, cur, p.LatestVer))
	log.Action(fmt.Sprintf("Downloading %s archive (%s)...", p.AppName, p.LatestVer))

	tmpDir, err := os.MkdirTemp("", "app-update-*")
	if err != nil {
		return fmt.Errorf("create temp dir for %s: %w", p.AppName, err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	archiveFile := filepath.Join(tmpDir, "app.tar.gz")
	if err := netx.FastDownload(ctx, log.LogWriter(), p.DownloadURL, archiveFile); err != nil {
		log.Warn(fmt.Sprintf("Failed to download %s archive from %s", p.AppName, p.DownloadURL))
		runLauncher()
		return err
	}

	log.Action(fmt.Sprintf("Staging %s %s...", p.AppName, p.LatestVer))
	if err := maybeSudoMkdir(ctx, p.UseSudo, parentDir); err != nil {
		runLauncher()
		return err
	}
	_ = maybeSudoRm(ctx, p.UseSudo, stageDir, oldDir)
	if err := maybeSudoMkdir(ctx, p.UseSudo, stageDir); err != nil {
		runLauncher()
		return err
	}
	if p.UseSudo {
		owner := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
		_ = exec.CommandContext(ctx, "sudo", "chown", owner, stageDir).Run()
	}

	if err := exec.CommandContext(ctx, "tar", "-xzf", archiveFile, "-C", stageDir).Run(); err != nil {
		log.Warn("Failed to extract " + p.AppName + " archive.")
		_ = maybeSudoRm(ctx, p.UseSudo, stageDir)
		runLauncher()
		return fmt.Errorf("extract %s: %w", p.AppName, err)
	}

	newBuild := unwrapSingleDir(stageDir)

	wasRunning := false
	if isRunning() {
		if !p.Force {
			log.Skip(p.AppName + " was launched during download; leaving it running.")
			_ = maybeSudoRm(ctx, p.UseSudo, stageDir)
			runLauncher()
			return nil
		}
		stopped, err := proc.SafeStop(ctx, log, p.DryRun, p.AppName, p.Matcher)
		if err != nil || !stopped {
			_ = maybeSudoRm(ctx, p.UseSudo, stageDir)
			runLauncher()
			if err != nil {
				return err
			}
			return fmt.Errorf("failed to stop %s", p.AppName)
		}
		wasRunning = true
	}

	log.Action(fmt.Sprintf("Swapping in %s %s...", p.AppName, p.LatestVer))
	if _, err := os.Stat(p.TargetDir); err == nil {
		_ = maybeSudoMv(ctx, p.UseSudo, p.TargetDir, oldDir)
	}
	if err := maybeSudoMv(ctx, p.UseSudo, newBuild, p.TargetDir); err != nil {
		log.Warn("Failed to install " + p.AppName + "; restoring previous version.")
		if _, oerr := os.Stat(oldDir); oerr == nil {
			_ = maybeSudoMv(ctx, p.UseSudo, oldDir, p.TargetDir)
		}
	} else {
		writeVersionFile(ctx, p.UseSudo, filepath.Join(p.TargetDir, ".version"), p.LatestVer)
		runLauncher()
		log.Ok(fmt.Sprintf("%s updated to %s.", p.AppName, p.LatestVer))
	}

	if wasRunning {
		proc.Restart(ctx, log, p.DryRun, p.LogFilePath, p.AppName, p.DesktopID, p.FallbackCmd, p.Matcher)
	}
	_ = maybeSudoRm(ctx, p.UseSudo, stageDir, oldDir)
	return nil
}

func unwrapSingleDir(stageDir string) string {
	entries, err := os.ReadDir(stageDir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		return stageDir
	}
	return filepath.Join(stageDir, entries[0].Name())
}

func writeVersionFile(ctx context.Context, useSudo bool, path, version string) {
	data := []byte(version + "\n")
	if os.WriteFile(path, data, 0o644) == nil || !useSudo {
		return
	}
	cmd := exec.CommandContext(ctx, "sudo", "tee", path)
	cmd.Stdin = strings.NewReader(version + "\n")
	_ = cmd.Run()
}

func maybeSudoMkdir(ctx context.Context, useSudo bool, dir string) error {
	if !useSudo {
		return os.MkdirAll(dir, 0o755)
	}
	return exec.CommandContext(ctx, "sudo", "mkdir", "-p", dir).Run()
}

func maybeSudoRm(ctx context.Context, useSudo bool, paths ...string) error {
	if !useSudo {
		for _, p := range paths {
			_ = os.RemoveAll(p)
		}
		return nil
	}
	args := append([]string{"rm", "-rf"}, paths...)
	return exec.CommandContext(ctx, "sudo", args...).Run()
}

func maybeSudoMv(ctx context.Context, useSudo bool, src, dst string) error {
	if !useSudo {
		return os.Rename(src, dst)
	}
	return exec.CommandContext(ctx, "sudo", "mv", src, dst).Run()
}
