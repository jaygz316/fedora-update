// Package restart detects pending kernel/fwupd reboots, runs the cancellable --restart countdown,
// and offers an interactive reboot prompt after routine updates when required.
package restart

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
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

// CheckRebootRequired inspects cached/live dnf needs-restarting and fwupd state,
// returning whether a reboot is needed, a human-readable reason, and the dnf exit code.
func CheckRebootRequired(ctx context.Context, runner *execx.Runner, rebootCheckRC int, firmwarePending, checkDNF bool) (bool, string, int) {
	rc := rebootCheckRC
	if rc < 0 && checkDNF {
		if _, err := exec.LookPath("dnf"); err == nil && runner != nil {
			_, err = runner.Output(ctx, "sudo", "dnf", "needs-restarting", "-q", "-r")
			rc = execx.ExitCode(err)
		}
	}
	fw := firmwarePending
	if !fw && checkDNF && rc != 1 {
		fw = FirmwareRebootPending(ctx)
	}
	return formatRebootDecision(rc, fw)
}

func formatRebootDecision(rc int, fw bool) (bool, string, int) {
	needKernel := rc == 1
	switch {
	case needKernel && fw:
		return true, "kernel or core libraries updated and staged firmware update pending", rc
	case needKernel:
		return true, "kernel or core libraries updated", rc
	case fw:
		return true, "staged firmware update pending", rc
	default:
		return false, "", rc
	}
}

func isYesKey(b byte) bool {
	return b == 'y' || b == 'Y'
}

func isCloseKey(b byte) bool {
	return b == '\r' || b == '\n' || b == 3 || b == 4
}

func isInteractiveTerminal() bool {
	if os.Getenv("CI") != "" || os.Getenv("UPDATE_NO_PAUSE") == "1" {
		return false
	}
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func waitForEnter(ctx context.Context, r io.Reader) bool {
	if ctx.Err() != nil {
		return false
	}
	done := make(chan bool, 1)
	go func() {
		var buf [1]byte
		for {
			n, err := r.Read(buf[:])
			if n > 0 && isCloseKey(buf[0]) {
				done <- true
				return
			}
			if err != nil {
				done <- false
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
		return false
	case ok := <-done:
		return ok
	}
}

// WaitToCloseWindow prompts the user to press Enter on interactive terminals
// (unless CI is set or UPDATE_NO_PAUSE=1) so terminal windows stay open until dismissed.
func WaitToCloseWindow(ctx context.Context, log *ui.Logger, prefix string) {
	if !isInteractiveTerminal() {
		return
	}
	tty, closeTTY := openInteractiveTTY()
	if tty == nil {
		return
	}
	defer closeTTY()

	oldState, err := term.MakeRaw(int(tty.Fd()))
	if err == nil {
		defer func() { _ = term.Restore(int(tty.Fd()), oldState) }()
	}

	log.Printf("\n  %s%sPress Enter to close this window...%s ", prefix, ui.Bold, ui.Reset)
	_ = waitForEnter(ctx, tty)
	log.Printf("\n")
}

// HandlePostUpdate runs automatic countdown reboot (--restart), prompts interactively
// when a reboot is required after a non-dry-run update, or waits for Enter to close when no reboot is needed.
func HandlePostUpdate(ctx context.Context, opts cli.Options, runner *execx.Runner, log *ui.Logger, logFilePath string, rebootCheckRC int, firmwareReboot bool) {
	if opts.AutoRestart {
		if opts.DryRun {
			log.Printf("%s[DRY-RUN] Would reboot now if 'dnf needs-restarting -r' or a staged fwupd firmware update requires it.%s\n", ui.Yellow, ui.Reset)
			return
		}
		if _, err := exec.LookPath("dnf"); err != nil {
			log.Warn("--restart: dnf not found; cannot determine whether a reboot is required.")
			return
		}
		required, reason, rc := CheckRebootRequired(ctx, runner, rebootCheckRC, firmwareReboot, true)
		if !required {
			if rc == 0 {
				log.Ok("--restart: No reboot required.")
			} else {
				log.Warn(fmt.Sprintf("--restart: 'dnf needs-restarting -r' failed (exit %d); not rebooting.", rc))
			}
			WaitToCloseWindow(ctx, log, "")
			return
		}
		if strings.Contains(reason, "firmware") {
			log.Info("--restart: " + reason + ".")
		}

		delay := restartDelay()
		log.Printf("\n%s%sReboot required — restarting in %ds. Press any key to cancel.%s\n", ui.Bold, ui.Red, delay, ui.Reset)
		if waitCancelKey(ctx, time.Duration(delay)*time.Second) {
			log.Warn("--restart: Reboot cancelled by user. Run: systemctl reboot")
			return
		}
		performReboot(ctx, logFilePath, "--restart: rebooting system")
		return
	}

	if opts.DryRun {
		return
	}

	checkDNF := opts.OnlyModule == "dnf" || opts.FirmwareUpdate
	required, reason, _ := CheckRebootRequired(ctx, runner, rebootCheckRC, firmwareReboot, checkDNF)
	if !required {
		prefix := ""
		if rebootCheckRC == 0 && !firmwareReboot {
			prefix = "No reboot needed. "
		}
		WaitToCloseWindow(ctx, log, prefix)
		return
	}

	log.Printf("\n%s%sReboot required — %s.%s\n", ui.Bold, ui.Red, reason, ui.Reset)
	tty, closeTTY := openInteractiveTTY()
	if tty == nil {
		log.Printf("  Run: %ssystemctl reboot%s  (or re-run with %s--restart%s)\n", ui.Bold, ui.Reset, ui.Bold, ui.Reset)
		return
	}
	defer closeTTY()

	log.Printf("  %sReboot now? [y/N]: %s", ui.Bold, ui.Reset)
	yes := readYesNo(ctx, tty)
	if yes {
		log.Printf("y\n")
		log.Info("Rebooting system...")
		performReboot(ctx, logFilePath, "user confirmed reboot")
		return
	}
	log.Printf("n\n")
	log.Printf("  Skipped reboot. Run: %ssystemctl reboot%s\n", ui.Bold, ui.Reset)
}

// MaybeAutoRestart preserves the existing helper entrypoint for callers without firmware state.
func MaybeAutoRestart(ctx context.Context, opts cli.Options, runner *execx.Runner, log *ui.Logger, logFilePath string, rebootCheckRC int) {
	HandlePostUpdate(ctx, opts, runner, log, logFilePath, rebootCheckRC, false)
}

func performReboot(ctx context.Context, logFilePath, note string) {
	if logFilePath != "" {
		if lf, err := os.OpenFile(logFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			_, _ = fmt.Fprintf(lf, "[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), note)
			_ = lf.Close()
		}
	}
	if err := exec.CommandContext(ctx, "systemctl", "reboot").Run(); err != nil {
		_ = exec.CommandContext(ctx, "sudo", "systemctl", "reboot").Run()
	}
}

func openInteractiveTTY() (*os.File, func()) {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		if tty, err := os.OpenFile("/dev/tty", os.O_RDONLY, 0); err == nil {
			return tty, func() { _ = tty.Close() }
		}
		return os.Stdin, func() {}
	}
	if tty, err := os.OpenFile("/dev/tty", os.O_RDONLY, 0); err == nil {
		return tty, func() { _ = tty.Close() }
	}
	return nil, func() {}
}

func readYesNo(ctx context.Context, tty *os.File) bool {
	oldState, err := term.MakeRaw(int(tty.Fd()))
	if err == nil {
		defer func() { _ = term.Restore(int(tty.Fd()), oldState) }()
	}
	ch := make(chan byte, 1)
	go func() {
		var buf [1]byte
		if n, rerr := tty.Read(buf[:]); rerr == nil && n > 0 {
			ch <- buf[0]
		}
	}()
	select {
	case <-ctx.Done():
		return false
	case b := <-ch:
		return isYesKey(b)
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
