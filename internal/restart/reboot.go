// Package restart detects pending kernel/fwupd reboots and runs the cancellable --restart countdown.
package restart

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"

	"golang.org/x/term"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/ui"
)

type fwupdDevicesDoc struct {
	Devices []struct {
		UpdateState int `json:"UpdateState"`
	} `json:"Devices"`
}

// FirmwareRebootPending returns true when fwupdmgr reports any device with UpdateState 1 or 4.
func FirmwareRebootPending(ctx context.Context) bool {
	if _, err := exec.LookPath("fwupdmgr"); err != nil {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "fwupdmgr", "get-devices", "--json").Output()
	if err != nil {
		return false
	}
	return parseFwupdRebootPending(out)
}

func parseFwupdRebootPending(raw []byte) bool {
	var doc fwupdDevicesDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return false
	}
	for _, d := range doc.Devices {
		if d.UpdateState == 1 || d.UpdateState == 4 {
			return true
		}
	}
	return false
}

// MaybeAutoRestart mirrors lib/restart.sh: reboots after a cancellable countdown if required.
func MaybeAutoRestart(ctx context.Context, opts cli.Options, runner *execx.Runner, log *ui.Logger, logFilePath string, rebootCheckRC int) {
	if !opts.AutoRestart {
		return
	}
	if opts.DryRun {
		log.Printf("%s[DRY-RUN] Would reboot now if 'dnf needs-restarting -r' or a staged fwupd firmware update requires it.%s\n", ui.Yellow, ui.Reset)
		return
	}
	if _, err := exec.LookPath("dnf"); err != nil {
		log.Warn("--restart: dnf not found; cannot determine whether a reboot is required.")
		return
	}

	rc := rebootCheckRC
	if rc < 0 {
		_, err := runner.Output(ctx, "sudo", "dnf", "needs-restarting", "-q", "-r")
		rc = execx.ExitCode(err)
	}
	if rc != 1 && FirmwareRebootPending(ctx) {
		log.Info("--restart: Firmware update staged by fwupd; reboot required to apply it.")
		rc = 1
	}
	if rc == 0 {
		log.Ok("--restart: No reboot required.")
		return
	}
	if rc != 1 {
		log.Warn(fmt.Sprintf("--restart: 'dnf needs-restarting -r' failed (exit %d); not rebooting.", rc))
		return
	}

	delay := restartDelay()
	log.Printf("\n%s%sReboot required — restarting in %ds. Press any key to cancel.%s\n", ui.Bold, ui.Red, delay, ui.Reset)
	if waitCancelKey(ctx, time.Duration(delay)*time.Second) {
		log.Warn("--restart: Reboot cancelled by user. Run: systemctl reboot")
		return
	}

	if logFilePath != "" {
		if lf, err := os.OpenFile(logFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			_, _ = fmt.Fprintf(lf, "[%s] --restart: rebooting system\n", time.Now().Format("2006-01-02 15:04:05"))
			_ = lf.Close()
		}
	}
	if err := exec.CommandContext(ctx, "systemctl", "reboot").Run(); err != nil {
		_ = exec.CommandContext(ctx, "sudo", "systemctl", "reboot").Run()
	}
}

func restartDelay() int {
	if raw := os.Getenv("UPDATE_RESTART_DELAY"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			return n
		}
	}
	return 30
}

func waitCancelKey(ctx context.Context, delay time.Duration) bool {
	tty, err := os.OpenFile("/dev/tty", os.O_RDONLY, 0)
	if err != nil {
		select {
		case <-ctx.Done():
			return true
		case <-time.After(delay):
			return false
		}
	}
	defer func() { _ = tty.Close() }()

	oldState, err := term.MakeRaw(int(tty.Fd()))
	if err == nil {
		defer func() { _ = term.Restore(int(tty.Fd()), oldState) }()
	}

	pressed := make(chan struct{}, 1)
	go func() {
		var buf [1]byte
		if n, rerr := tty.Read(buf[:]); rerr == nil && n > 0 {
			pressed <- struct{}{}
		}
	}()

	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return true
	case <-pressed:
		return true
	case <-timer.C:
		return false
	}
}
