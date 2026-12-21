package proc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jaygz316/fedora-update/internal/ui"
)

// SafeStop gracefully stops an application's processes while protecting ancestors of this process.
// It returns (true, nil) when stopped (or already not running, or in dry-run).
func SafeStop(ctx context.Context, log *ui.Logger, dryRun bool, appName string, matcher Matcher) (bool, error) {
	pids := matcher()
	if len(pids) == 0 {
		return true, nil
	}

	if dryRun {
		log.Info(fmt.Sprintf("[DRY-RUN] Would safely shut down %s (PIDs: %s), apply update, and restart.", appName, joinPIDs(pids)))
		return true, nil
	}

	for _, pid := range pids {
		if IsAncestor("/proc", pid) {
			log.Warn(fmt.Sprintf("%s (PID %d) is an ancestor of this update process; skipping shutdown to protect current session.", appName, pid))
			return false, nil
		}
	}

	log.Action("Sending graceful shutdown signal (SIGTERM) to " + appName + "...")

	pidSet := make(map[int]bool, len(pids))
	for _, pid := range pids {
		pidSet[pid] = true
	}

	var rootPIDs []int
	for _, pid := range pids {
		info, ok := ReadProcess("/proc", pid)
		if !ok || !pidSet[info.PPID] {
			rootPIDs = append(rootPIDs, pid)
		}
	}
	if len(rootPIDs) == 0 {
		rootPIDs = pids
	}

	for _, pid := range rootPIDs {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}

	waited := 0
	for len(matcher()) > 0 && waited < 10 {
		if !sleepCtx(ctx, 500*time.Millisecond) {
			return false, ctx.Err()
		}
		waited++
	}

	if rem := matcher(); len(rem) > 0 {
		for _, pid := range rem {
			_ = syscall.Kill(pid, syscall.SIGTERM)
		}
		for len(matcher()) > 0 && waited < 30 {
			if !sleepCtx(ctx, 500*time.Millisecond) {
				return false, ctx.Err()
			}
			waited++
		}
	}

	if rem := matcher(); len(rem) > 0 {
		log.Warn(appName + " did not terminate cleanly within 15s; sending SIGKILL...")
		for _, pid := range rem {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		if !sleepCtx(ctx, time.Second) {
			return false, ctx.Err()
		}
	}

	if len(matcher()) > 0 {
		log.Err("Failed to stop " + appName + "; skipping update.")
		return false, nil
	}

	log.Ok(appName + " shut down safely.")
	return true, nil
}

// Restart relaunches a desktop application using systemd autostart, gtk-launch, or fallbackCmd,
// hydrating GUI session variables when invoked headless.
func Restart(ctx context.Context, log *ui.Logger, dryRun bool, logFilePath, appName, desktopID, fallbackCmd string, matcher Matcher) bool {
	if dryRun {
		log.Info("[DRY-RUN] Would restart " + appName + ".")
		return true
	}

	log.Info("Restarting " + appName + "...")
	hydrateGUIEnv(ctx)

	waitAlive := func() bool {
		if matcher == nil {
			return true
		}
		for i := 0; i < 6 && len(matcher()) == 0; i++ {
			if !sleepCtx(ctx, 500*time.Millisecond) {
				return false
			}
		}
		if len(matcher()) == 0 {
			return false
		}
		if !sleepCtx(ctx, 3*time.Second) {
			return false
		}
		return len(matcher()) > 0
	}

	unit := "app-" + desktopID + "@autostart.service"
	if exec.CommandContext(ctx, "systemctl", "--user", "cat", unit).Run() == nil {
		if exec.CommandContext(ctx, "systemctl", "--user", "start", unit).Run() == nil {
			if waitAlive() {
				log.Ok(appName + " restarted via systemd autostart service.")
				return true
			}
		}
	}

	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		if _, err := exec.LookPath("gtk-launch"); err == nil {
			if exec.CommandContext(ctx, "gtk-launch", desktopID).Run() == nil {
				if waitAlive() {
					log.Ok(appName + " restarted via desktop launcher.")
					return true
				}
			}
		}
	}

	if fallbackCmd != "" {
		cmd := exec.Command("bash", "-c", fallbackCmd)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if logFilePath != "" {
			if lf, err := os.OpenFile(logFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
				cmd.Stdout = lf
				cmd.Stderr = lf
				defer func() { _ = lf.Close() }()
			}
		}
		if err := cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			if waitAlive() {
				log.Ok(appName + " restarted in background.")
				return true
			}
		}
	}

	if matcher != nil && len(matcher()) == 0 {
		log.Warn(appName + " launch attempted, but process did not stay running.")
	} else {
		log.Warn("Could not restart " + appName + " (no launcher or command available).")
	}
	return false
}

func hydrateGUIEnv(ctx context.Context) {
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		return
	}
	xdg := os.Getenv("XDG_RUNTIME_DIR")
	if xdg == "" {
		xdg = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	info, err := os.Stat(xdg)
	if err != nil || !info.IsDir() {
		return
	}
	_ = os.Setenv("XDG_RUNTIME_DIR", xdg)
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "systemctl", "--user", "show-environment").Output()
	if err != nil {
		return
	}
	allowed := map[string]bool{
		"DISPLAY":                  true,
		"WAYLAND_DISPLAY":          true,
		"XAUTHORITY":               true,
		"DBUS_SESSION_BUS_ADDRESS": true,
		"XDG_CURRENT_DESKTOP":      true,
		"XDG_SESSION_TYPE":         true,
	}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok && allowed[k] {
			_ = os.Setenv(k, v)
		}
	}
}

func joinPIDs(pids []int) string {
	parts := make([]string, len(pids))
	for i, p := range pids {
		parts[i] = strconv.Itoa(p)
	}
	return strings.Join(parts, " ")
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
