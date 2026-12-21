package appswap

import (
	"context"
	"fmt"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// RPMParams configures SwapRPMApp.
type RPMParams struct {
	AppName       string
	RPMFile       string
	Matcher       proc.Matcher
	DesktopID     string
	FallbackCmd   string
	PostInstallFn func()
	Force         bool
	DryRun        bool
	LogFilePath   string
	Log           *ui.Logger
	Exec          *execx.Runner
	Locks         *lock.Manager
}

// SwapRPMApp mirrors lib/rpm-app.sh:swap_rpm_app: acquires the RPM lock while the app stays running,
// stops it only for the rpm/dnf install, runs PostInstallFn, releases the lock BEFORE restarting.
func SwapRPMApp(ctx context.Context, p RPMParams) bool {
	log := p.Log
	isRunning := func() bool { return proc.IsRunning(p.Matcher) }

	if isRunning() {
		log.Action("Waiting for the RPM database before closing " + p.AppName + " (it keeps running meanwhile)...")
	}

	guard, err := p.Locks.AcquireRPM(ctx)
	if err != nil {
		log.Warn("Timed out waiting for the RPM database; skipping " + p.AppName + " install.")
		return false
	}

	wasRunning := false
	if isRunning() {
		if !p.Force {
			log.Skip(p.AppName + " was launched during download; leaving it running.")
			guard.Release()
			return false
		}
		stopped, serr := proc.SafeStop(ctx, log, p.DryRun, p.AppName, p.Matcher)
		if serr != nil || !stopped {
			guard.Release()
			return false
		}
		wasRunning = true
	}

	log.Action("Installing " + p.AppName + " RPM package...")
	held := p.Exec.WithRPMHeld()
	ok := true
	if err := held.Run(ctx, "sudo", "rpm", "-Uvh", "--replacepkgs", p.RPMFile); err != nil {
		log.Action("rpm -U could not apply it directly; retrying via dnf to resolve dependencies...")
		if derr := held.Run(ctx, "sudo", "dnf", "install", "--assumeyes", p.RPMFile); derr != nil {
			ok = false
		}
	}
	if !ok {
		log.Warn(fmt.Sprintf("%s RPM install had issues; see %s.", p.AppName, p.LogFilePath))
	}
	if p.PostInstallFn != nil {
		p.PostInstallFn()
	}

	// Release the RPM lock BEFORE relaunching so child processes do not inherit lock ownership.
	guard.Release()

	if wasRunning {
		proc.Restart(ctx, log, p.DryRun, p.LogFilePath, p.AppName, p.DesktopID, p.FallbackCmd, p.Matcher)
	}
	return ok
}
