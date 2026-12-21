package core

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/gitsync"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
)

// Hostlink syncs ~/projects/hostlink and rebuilds installed GTK4 client and/or systemd server daemon.
func Hostlink() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "hostlink",
		Title:        "Hostlink (Remote Desktop Client & Server)",
		RunningCheck: func(s proc.Snapshot) bool { return len(proc.HostlinkLinuxPIDsFrom(s)) > 0 },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			repoDir := filepath.Join(rc.HomeDir, "projects", "hostlink")
			clientBin := filepath.Join(rc.HomeDir, ".local", "bin", "hostlink-linux")
			serviceFile := filepath.Join(rc.HomeDir, ".config", "systemd", "user", "hostlink.service")

			_, hasClientBin := execx.LookPath("hostlink-linux")
			hasClient := util.FileExists(clientBin) || hasClientBin
			hasServer := util.FileExists(serviceFile)
			if !hasServer {
				if _, err := rc.Exec.Output(ctx, "systemctl", "--user", "cat", "hostlink.service"); err == nil {
					hasServer = true
				}
			}

			if info, err := os.Stat(filepath.Join(repoDir, ".git")); err != nil || !info.IsDir() {
				rc.Log.SkipStep("Hostlink", "repo not present")
				return nil
			}
			if !hasClient && !hasServer {
				rc.Log.SkipStep("Hostlink", "not installed")
				return nil
			}

			rc.Log.Step("Core: Hostlink (Remote Desktop Client & Server)")
			var comps []string
			if hasClient {
				comps = append(comps, "hostlink-linux")
			}
			if hasServer {
				comps = append(comps, "hostlink.service")
			}
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would sync ~/projects/hostlink and rebuild installed components (" + strings.Join(comps, " ") + ") if commits changed.")
				return nil
			}
			if _, ok := execx.LookPath("go"); !ok {
				rc.Log.Warn("Go compiler not found; skipping Hostlink build.")
				return nil
			}

			stateHome := os.Getenv("XDG_STATE_HOME")
			if stateHome == "" {
				stateHome = filepath.Join(rc.HomeDir, ".local", "state")
			}
			stateDir := filepath.Join(stateHome, "fedora-update")
			_ = os.MkdirAll(stateDir, 0o755)

			rc.Log.Action("Syncing ~/projects/hostlink...")
			_ = gitsync.FastForwardSync(ctx, rc.Locks, rc.Log.LogWriter(), repoDir)

			// 1. Native Linux GTK4 client
			clientDir := filepath.Join(repoDir, "clients", "linux")
			if hasClient {
				if info, err := os.Stat(clientDir); err == nil && info.IsDir() {
					updateHostlinkClient(ctx, rc, repoDir, clientDir, clientBin, filepath.Join(stateDir, "hostlink-linux.sha"))
				}
			}

			// 2. Server daemon
			if hasServer {
				updateHostlinkServer(ctx, rc, repoDir, serviceFile, filepath.Join(stateDir, "hostlink-server.sha"))
			}
			return nil
		},
	}
}

func updateHostlinkClient(ctx context.Context, rc *recipe.Context, repoDir, clientDir, clientBin, stampPath string) {
	shaOut, _ := rc.Exec.Output(ctx, "git", "-C", repoDir, "rev-list", "-1", "HEAD", "--", "clients/linux")
	clientSHA := strings.TrimSpace(string(shaOut))
	prevSHA := util.ReadTrimmed(stampPath)

	if !rc.ExplicitTarget && util.FileExists(clientBin) && clientSHA != "" && prevSHA == clientSHA {
		rc.Log.Ok("Hostlink Linux client up to date (" + util.ShortSHA(clientSHA) + ").")
		return
	}
	if proc.IsRunning(proc.HostlinkLinuxPIDs) && !rc.Force {
		rc.Log.Skip("Hostlink Linux client is running; update (" + util.ShortSHA(prevSHA) + " -> " + util.ShortSHA(clientSHA) + ") is available (use --force to update).")
		return
	}
	if !ensureHostlinkClientDeps(ctx, rc) {
		return
	}

	prefix := ""
	if prevSHA != "" {
		prefix = util.ShortSHA(prevSHA) + " -> "
	}
	rc.Log.Action("Building Hostlink Linux client (" + prefix + util.ShortSHA(clientSHA) + ")...")
	if err := rc.Exec.Run(ctx, "make", "-C", clientDir, "build"); err != nil {
		rc.Log.Warn("Failed to build Hostlink Linux client; see " + rc.LogFilePath + " for details.")
		return
	}

	wasRunning := false
	if proc.IsRunning(proc.HostlinkLinuxPIDs) {
		if !rc.Force {
			rc.Log.Skip("Hostlink Linux client was launched during build; leaving it running.")
			return
		}
		stopped, serr := proc.SafeStop(ctx, rc.Log, rc.Opts.DryRun, "Hostlink", proc.HostlinkLinuxPIDs)
		if serr != nil || !stopped {
			return
		}
		wasRunning = true
	}

	rc.Log.Action("Installing Hostlink Linux client...")
	if err := rc.Exec.Run(ctx, "make", "-C", clientDir, "install-desktop"); err == nil {
		if clientSHA != "" {
			_ = os.WriteFile(stampPath, []byte(clientSHA+"\n"), 0o644)
		}
		rc.Log.Ok("Hostlink Linux client updated to " + util.ShortSHA(clientSHA) + ".")
	} else {
		rc.Log.Warn("Failed to install Hostlink Linux client; see " + rc.LogFilePath + " for details.")
	}
	if wasRunning {
		proc.Restart(ctx, rc.Log, rc.Opts.DryRun, rc.LogFilePath, "Hostlink", "hostlink-linux", "hostlink-linux", proc.HostlinkLinuxPIDs)
	}
}

func ensureHostlinkClientDeps(ctx context.Context, rc *recipe.Context) bool {
	allLibs := []string{"gtk4", "libadwaita-1", "cairo", "dav1d", "libavcodec", "libavutil", "libswscale"}
	if _, err := rc.Exec.Output(ctx, "pkg-config", append([]string{"--exists"}, allLibs...)...); err == nil {
		return true
	}

	basePkg := []struct {
		lib string
		pkg string
	}{
		{"gtk4", "gtk4-devel"},
		{"libadwaita-1", "libadwaita-devel"},
		{"cairo", "cairo-devel"},
		{"dav1d", "libdav1d-devel"},
	}
	var missing []string
	for _, item := range basePkg {
		if _, err := rc.Exec.Output(ctx, "pkg-config", "--exists", item.lib); err != nil {
			missing = append(missing, item.pkg)
		}
	}

	ffmpegLibs := []struct {
		lib     string
		freePkg string
	}{
		{"libavcodec", "libavcodec-free-devel"},
		{"libavutil", "libavutil-free-devel"},
		{"libswscale", "libswscale-free-devel"},
	}
	var missingFFmpeg []struct {
		lib     string
		freePkg string
	}
	for _, item := range ffmpegLibs {
		if _, err := rc.Exec.Output(ctx, "pkg-config", "--exists", item.lib); err != nil {
			missingFFmpeg = append(missingFFmpeg, item)
		}
	}
	if len(missingFFmpeg) > 0 {
		if _, err := rc.Exec.Output(ctx, "rpm", "-q", "ffmpeg-free"); err == nil {
			for _, item := range missingFFmpeg {
				missing = append(missing, item.freePkg)
			}
		} else {
			missing = append(missing, "ffmpeg-devel")
		}
	}

	if len(missing) == 0 {
		return true
	}
	if _, hasDNF := execx.LookPath("dnf"); hasDNF {
		rc.Log.Action("Installing missing Hostlink client build deps (" + strings.Join(missing, " ") + ")...")
		args := append([]string{"dnf", "install", "-y"}, missing...)
		if err := rc.Exec.RunSilentLog(ctx, "sudo", args...); err == nil {
			if _, verr := rc.Exec.Output(ctx, "pkg-config", append([]string{"--exists"}, allLibs...)...); verr == nil {
				return true
			}
		}
	}
	rc.Log.Warn("Missing build headers for hostlink-linux (install " + strings.Join(missing, " ") + "); skipping client build.")
	return false
}

func updateHostlinkServer(ctx context.Context, rc *recipe.Context, repoDir, serviceFile, stampPath string) {
	shaOut, _ := rc.Exec.Output(ctx, "git", "-C", repoDir, "rev-list", "-1", "HEAD", "--", "cmd", "internal", "web", "go.mod", "go.sum", "Makefile", "deploy")
	serverSHA := strings.TrimSpace(string(shaOut))
	prevSHA := util.ReadTrimmed(stampPath)

	srcUnit := filepath.Join(repoDir, "deploy", "hostlink.service")
	unitChanged := false
	if util.FileExists(srcUnit) && util.FileExists(serviceFile) {
		a, _ := os.ReadFile(srcUnit)
		b, _ := os.ReadFile(serviceFile)
		unitChanged = !bytes.Equal(a, b)
	}

	binPath := filepath.Join(repoDir, "bin", "hostlink")
	if !rc.ExplicitTarget && util.FileExists(binPath) && serverSHA != "" && prevSHA == serverSHA && !unitChanged {
		rc.Log.Ok("Hostlink server up to date (" + util.ShortSHA(serverSHA) + ").")
		return
	}

	prefix := ""
	if prevSHA != "" {
		prefix = util.ShortSHA(prevSHA) + " -> "
	}
	rc.Log.Action("Building Hostlink server (" + prefix + util.ShortSHA(serverSHA) + ")...")
	_ = os.MkdirAll(filepath.Join(repoDir, "bin"), 0o755)
	newBin := binPath + ".new"
	if err := rc.Exec.RunInDir(ctx, repoDir, nil, "go", "build", "-ldflags=-s -w", "-o", newBin, "./cmd/hostlink"); err != nil {
		_ = os.Remove(newBin)
		rc.Log.Warn("Failed to build Hostlink server; see " + rc.LogFilePath + " for details.")
		return
	}
	_ = os.Rename(newBin, binPath)

	if util.FileExists(srcUnit) {
		srcB, _ := os.ReadFile(srcUnit)
		dstB, derr := os.ReadFile(serviceFile)
		if derr != nil || !bytes.Equal(srcB, dstB) {
			_ = os.MkdirAll(filepath.Dir(serviceFile), 0o755)
			_ = os.WriteFile(serviceFile, srcB, 0o644)
			_ = rc.Exec.Run(ctx, "systemctl", "--user", "daemon-reload")
		}
	}
	if _, err := rc.Exec.Output(ctx, "systemctl", "--user", "is-active", "--quiet", "hostlink.service"); err == nil {
		rc.Log.Action("Restarting hostlink.service (Xvnc sessions stay alive)...")
		if err := rc.Exec.Run(ctx, "systemctl", "--user", "restart", "hostlink.service"); err != nil {
			rc.Log.Warn("Failed to restart hostlink.service.")
		}
	}
	if serverSHA != "" {
		_ = os.WriteFile(stampPath, []byte(serverSHA+"\n"), 0o644)
	}
	rc.Log.Ok("Hostlink server updated to " + util.ShortSHA(serverSHA) + ".")
}
