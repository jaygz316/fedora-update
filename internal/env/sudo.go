package env

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"time"

	"golang.org/x/term"

	"github.com/jaygz316/fedora-update/internal/ui"
)

const polkitRulePath = "/etc/polkit-1/rules.d/49-nopasswd-fedora-update.rules"

// EnsurePasswordlessSudo verifies or configures passwordless sudo and Polkit rules,
// and starts a cancellable keepalive goroutine. The returned stop function cancels it.
func EnsurePasswordlessSudo(ctx context.Context, log *ui.Logger, dryRun bool) func() {
	noop := func() {}
	if _, err := exec.LookPath("sudo"); err != nil {
		log.Warn("'sudo' not found.")
		return noop
	}

	username := os.Getenv("USER")
	if username == "" {
		if u, err := user.Current(); err == nil {
			username = u.Username
		}
	}
	sudoersFile := "/etc/sudoers.d/" + username

	writePolkit := func() {
		if dryRun {
			return
		}
		info, err := os.Stat("/etc/polkit-1/rules.d")
		if err != nil || !info.IsDir() {
			return
		}
		if _, err := os.Stat(polkitRulePath); err == nil {
			return
		}
		content := fmt.Sprintf(`polkit.addRule(function(action, subject) {
    if (subject.user == "%s" || subject.isInGroup("wheel")) {
        return polkit.Result.YES;
    }
});
`, username)
		cmd := exec.CommandContext(ctx, "sudo", "tee", polkitRulePath)
		cmd.Stdin = bytes.NewBufferString(content)
		cmd.Stdout = nil
		cmd.Stderr = nil
		if err := cmd.Run(); err == nil {
			_ = exec.CommandContext(ctx, "sudo", "chmod", "0644", polkitRulePath).Run()
		}
	}

	sudoOK := sudoNonInteractive(ctx)
	if sudoOK {
		writePolkit()
		log.Ok("Passwordless sudo & Polkit verified.")
	} else if dryRun {
		log.Info("[DRY-RUN] Would verify/configure passwordless sudo & Polkit rules.")
		return noop
	} else {
		log.Printf("\n%s%s------------------------------------------------------------%s\n", ui.Bold, ui.Cyan, ui.Reset)
		log.Printf("%s  Configuring passwordless sudo for 1-click runs...%s\n", ui.Cyan, ui.Reset)
		log.Printf("%s%s------------------------------------------------------------%s\n", ui.Bold, ui.Cyan, ui.Reset)
		if hasInteractiveTTY() {
			auth := exec.CommandContext(ctx, "sudo", "-v")
			auth.Stdin = os.Stdin
			auth.Stdout = os.Stdout
			auth.Stderr = os.Stderr
			if err := auth.Run(); err == nil {
				line := fmt.Sprintf("%s ALL=(ALL:ALL) NOPASSWD: ALL\n", username)
				tee := exec.CommandContext(ctx, "sudo", "tee", sudoersFile)
				tee.Stdin = bytes.NewBufferString(line)
				_ = tee.Run()
				_ = exec.CommandContext(ctx, "sudo", "chmod", "0440", sudoersFile).Run()
				_ = exec.CommandContext(ctx, "sudo", "chown", "root:root", sudoersFile).Run()
				writePolkit()
				sudoOK = sudoNonInteractive(ctx)
				if sudoOK {
					log.Ok("Passwordless sudo configured for " + username + ".")
				} else {
					log.Warn("Configured rules but validation returned non-zero.")
				}
			} else {
				log.Warn("Authentication failed. Privileged operations may prompt.")
			}
		} else {
			log.Warn("Non-interactive session. Run 'update' in a terminal once to finish setup.")
		}
	}

	if !sudoOK {
		return noop
	}

	keepCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(60 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-keepCtx.Done():
				return
			case <-t.C:
				_ = sudoNonInteractive(keepCtx)
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func sudoNonInteractive(ctx context.Context) bool {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(cctx, "sudo", "-n", "true").Run() == nil
}

func hasInteractiveTTY() bool {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		return true
	}
	f, err := os.Open("/dev/tty")
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
