// Package execx wraps os/exec with dry-run support, RPM locking, log routing, and line streaming.
package execx

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// Runner executes external commands under shared dry-run, logging, and RPM-lock policies.
type Runner struct {
	DryRun  bool
	Log     *ui.Logger
	Locks   *lock.Manager
	RPMHeld bool
}

// WithRPMHeld returns a shallow copy of Runner marked as already holding the RPM lock.
func (r *Runner) WithRPMHeld() *Runner {
	cp := *r
	cp.RPMHeld = true
	return &cp
}

func needsRPMLock(name string, args []string) bool {
	if name != "sudo" || len(args) == 0 {
		return false
	}
	if args[0] == "rpm" {
		return true
	}
	if args[0] == "dnf" {
		return len(args) < 2 || args[1] != "needs-restarting"
	}
	return false
}

func (r *Runner) wrapLock(ctx context.Context, name string, args []string, fn func() error) error {
	if !r.RPMHeld && r.Locks != nil && needsRPMLock(name, args) {
		return r.Locks.WithRPM(ctx, fn)
	}
	return fn()
}

// Run executes name args..., attaching stdout/stderr to the logger's log sink and terminal writer.
func (r *Runner) Run(ctx context.Context, name string, args ...string) error {
	return r.RunInDir(ctx, "", nil, name, args...)
}

// RunInDir executes name args... inside dir with optional extra env entries.
func (r *Runner) RunInDir(ctx context.Context, dir string, env []string, name string, args ...string) error {
	return r.wrapLock(ctx, name, args, func() error {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Dir = dir
		if env != nil {
			cmd.Env = env
		}
		lw := r.Log.LogWriter()
		cmd.Stdout = lw
		cmd.Stderr = lw
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
		}
		return nil
	})
}

// RunOrDry prints a dry-run line when DryRun is true, otherwise runs the command under RPM lock as needed.
func (r *Runner) RunOrDry(ctx context.Context, name string, args ...string) error {
	if r.DryRun {
		r.Log.DryRun("Would run: " + strings.TrimSpace(name+" "+strings.Join(args, " ")))
		return nil
	}
	return r.wrapLock(ctx, name, args, func() error {
		cmd := exec.CommandContext(ctx, name, args...)
		w := r.Log.LogWriter()
		cmd.Stdout = w
		cmd.Stderr = w
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
		}
		return nil
	})
}

// RunSilentLog prints a dry-run line when DryRun is true, otherwise appends stdout/stderr to the log file only.
func (r *Runner) RunSilentLog(ctx context.Context, name string, args ...string) error {
	if r.DryRun {
		r.Log.DryRun("Would run: " + strings.TrimSpace(name+" "+strings.Join(args, " ")))
		return nil
	}
	return r.RunInDir(ctx, "", nil, name, args...)
}

// RunSilentLogInDir runs name args... in dir with optional env, logging only to the log file.
func (r *Runner) RunSilentLogInDir(ctx context.Context, dir string, env []string, name string, args ...string) error {
	if r.DryRun {
		r.Log.DryRun("Would run: " + strings.TrimSpace(name+" "+strings.Join(args, " ")))
		return nil
	}
	return r.RunInDir(ctx, dir, env, name, args...)
}

// RunBash executes a bash script snippet, logging output only to the log sink unless DryRun is true.
func (r *Runner) RunBash(ctx context.Context, script string) error {
	if r.DryRun {
		r.Log.DryRun("Would run bash snippet")
		return nil
	}
	return r.RunSilentLog(ctx, "bash", "-c", script)
}

// Output runs name args... and returns trimmed stdout bytes.
func (r *Runner) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	var out []byte
	err := r.wrapLock(ctx, name, args, func() error {
		cmd := exec.CommandContext(ctx, name, args...)
		var stdout bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = io.Discard
		runErr := cmd.Run()
		out = stdout.Bytes()
		if runErr != nil {
			return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), runErr)
		}
		return nil
	})
	return out, err
}

// CombinedOutput runs name args... and returns combined stdout+stderr bytes.
func (r *Runner) CombinedOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	var out []byte
	err := r.wrapLock(ctx, name, args, func() error {
		cmd := exec.CommandContext(ctx, name, args...)
		var buf bytes.Buffer
		cmd.Stdout = &buf
		cmd.Stderr = &buf
		runErr := cmd.Run()
		out = buf.Bytes()
		if runErr != nil {
			return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), runErr)
		}
		return nil
	})
	return out, err
}

// StreamLines executes name args... (combined stdout+stderr) and invokes fn for each line.
func (r *Runner) StreamLines(ctx context.Context, name string, args []string, env []string, fn func(line string)) (int, error) {
	exitCode := 0
	err := r.wrapLock(ctx, name, args, func() error {
		cmd := exec.CommandContext(ctx, name, args...)
		if env != nil {
			cmd.Env = env
		}
		pr, pw := io.Pipe()
		cmd.Stdout = pw
		cmd.Stderr = pw

		if err := cmd.Start(); err != nil {
			_ = pw.Close()
			_ = pr.Close()
			return fmt.Errorf("start %s: %w", name, err)
		}

		done := make(chan struct{})
		go func() {
			defer close(done)
			scanner := bufio.NewScanner(pr)
			scanner.Buffer(make([]byte, 64*1024), 1024*1024)
			scanner.Split(splitCRLFOrCR())
			for scanner.Scan() {
				fn(scanner.Text())
			}
			_ = pr.Close()
		}()

		waitErr := cmd.Wait()
		_ = pw.Close()
		<-done
		if waitErr != nil {
			if ee, ok := waitErr.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else {
				exitCode = -1
			}
			return waitErr
		}
		return nil
	})
	return exitCode, err
}

// LookPath checks whether binary exists in PATH.
func LookPath(binary string) (string, bool) {
	p, err := exec.LookPath(binary)
	if err != nil {
		return "", false
	}
	return p, true
}

// ExitCode extracts the process exit code from err (0 for nil, -1 for non-ExitError).
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// splitCRLFOrCR splits tokens on \r\n, \n, or standalone \r so carriage-return
// progress updates stream immediately without creating empty lines for split \r\n.
func splitCRLFOrCR() bufio.SplitFunc {
	lastWasCR := false
	return func(data []byte, atEOF bool) (advance int, token []byte, err error) {
		if lastWasCR && len(data) > 0 {
			lastWasCR = false
			if data[0] == '\n' {
				return 1, nil, nil
			}
		}
		if atEOF && len(data) == 0 {
			return 0, nil, nil
		}
		for i, b := range data {
			if b == '\n' {
				return i + 1, data[:i], nil
			}
			if b == '\r' {
				if i+1 < len(data) {
					if data[i+1] == '\n' {
						return i + 2, data[:i], nil
					}
					return i + 1, data[:i], nil
				}
				if atEOF {
					return i + 1, data[:i], nil
				}
				lastWasCR = true
				return i + 1, data[:i], nil
			}
		}
		if atEOF {
			return len(data), data, nil
		}
		return 0, nil, nil
	}
}
