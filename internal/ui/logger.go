// Package ui provides colored terminal/log output, step accounting, log rotation, and TTY state guarding.
package ui

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// ANSI escape codes used across fedora-update output.
const (
	Bold    = "\033[1m"
	Green   = "\033[0;32m"
	Yellow  = "\033[0;33m"
	Red     = "\033[0;31m"
	Cyan    = "\033[0;36m"
	Magenta = "\033[0;35m"
	Reset   = "\033[0m"
)

// Logger writes formatted status lines to both a terminal writer and a full log writer.
type Logger struct {
	mu         sync.Mutex
	termW      io.Writer
	logW       io.Writer
	stepCount  int
	totalSteps int
	stepStart  time.Time
	hook       LogHook
}

// NewLogger creates a Logger writing to termW and logW (defaulting nil writers to io.Discard).
func NewLogger(termW, logW io.Writer) *Logger {
	if termW == nil {
		termW = io.Discard
	}
	if logW == nil {
		logW = io.Discard
	}
	return &Logger{termW: termW, logW: logW}
}

// NewStdLogger creates a Logger writing only to os.Stdout.
func NewStdLogger() *Logger {
	return NewLogger(os.Stdout, io.Discard)
}

// NewChild creates an isolated Logger for a parallel recipe or module wave, pre-seeded with its step offset.
func (l *Logger) NewChild(termW, logW io.Writer, stepStart, totalSteps int) *Logger {
	c := NewLogger(termW, logW)
	c.stepCount = stepStart
	c.totalSteps = totalSteps
	return c
}

// SetHook registers a callback invoked on structured log events (outside Logger's mutex).
func (l *Logger) SetHook(fn LogHook) {
	l.mu.Lock()
	l.hook = fn
	l.mu.Unlock()
}

func (l *Logger) emit(kind LogEventKind, msg string) {
	l.mu.Lock()
	fn := l.hook
	l.mu.Unlock()
	if fn != nil {
		fn(kind, msg)
	}
}

// SetTotalSteps sets the denominator displayed in [step/total] headers.
func (l *Logger) SetTotalSteps(total int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.totalSteps = total
}

// TotalSteps returns the configured total step count.
func (l *Logger) TotalSteps() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.totalSteps
}

// StepCount returns the current step index.
func (l *Logger) StepCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stepCount
}

// StepStart returns the start time of the active step (zero if cleared).
func (l *Logger) StepStart() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stepStart
}

// SetStepStart restores a saved step start time (used around concurrent sub-tasks inside one recipe).
func (l *Logger) SetStepStart(t time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stepStart = t
}

// FormatDuration renders durations >= 60s as "Xm Ys" and shorter durations as "Xs".
func FormatDuration(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	if s < 0 {
		s = 0
	}
	if s >= 60 {
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%ds", s)
}

func (l *Logger) writeBoth(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = io.WriteString(l.termW, s)
	_, _ = io.WriteString(l.logW, s)
}

// LogOnly appends s exclusively to the full log writer.
func (l *Logger) LogOnly(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = io.WriteString(l.logW, s)
}

// LogWriter returns a thread-safe writer that writes only to the log file sink.
func (l *Logger) LogWriter() io.Writer {
	return lockedWriter{mu: &l.mu, w: l.logW}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (lw lockedWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	return lw.w.Write(p)
}

// Print writes s to both terminal and log writers.
func (l *Logger) Print(s string) {
	l.writeBoth(s)
}

// Printf writes formatted output to both terminal and log writers.
func (l *Logger) Printf(format string, args ...any) {
	l.writeBoth(fmt.Sprintf(format, args...))
}

// Step increments the step counter, records the start time, and prints the step header.
func (l *Logger) Step(title string) {
	l.mu.Lock()
	l.stepCount++
	l.stepStart = time.Now()
	var line string
	if l.totalSteps > 0 {
		line = fmt.Sprintf("\n%s%s[+] [%d/%d] %s...%s\n", Bold, Green, l.stepCount, l.totalSteps, title, Reset)
	} else {
		line = fmt.Sprintf("\n%s%s[+] [%d] %s...%s\n", Bold, Green, l.stepCount, title, Reset)
	}
	_, _ = io.WriteString(l.termW, line)
	_, _ = io.WriteString(l.logW, line)
	fn := l.hook
	l.mu.Unlock()
	if fn != nil {
		fn(LogStep, title)
	}
}

// SkipStep increments the step counter and prints a skipped step header.
func (l *Logger) SkipStep(title, reason string) {
	if reason == "" {
		reason = "not found"
	}
	l.mu.Lock()
	l.stepCount++
	var line string
	if l.totalSteps > 0 {
		line = fmt.Sprintf("\n%s[-] [%d/%d] %s (%s, skipping)%s\n", Yellow, l.stepCount, l.totalSteps, title, reason, Reset)
	} else {
		line = fmt.Sprintf("\n%s[-] [%d] %s (%s, skipping)%s\n", Yellow, l.stepCount, title, reason, Reset)
	}
	_, _ = io.WriteString(l.termW, line)
	_, _ = io.WriteString(l.logW, line)
	fn := l.hook
	l.mu.Unlock()
	if fn != nil {
		fn(LogSkipStep, title+" ("+reason+")")
	}
}

// Substep logs a numbered sub-operation inside a step.
func (l *Logger) Substep(idx, total int, msg string) {
	l.writeBoth(fmt.Sprintf("  %s%s--> [%d/%d]%s %s\n", Bold, Cyan, idx, total, Reset, msg))
	l.emit(LogSubstep, fmt.Sprintf("[%d/%d] %s", idx, total, msg))
}

// Action logs an active progress action.
func (l *Logger) Action(msg string) {
	l.writeBoth(fmt.Sprintf("  %s... %s%s\n", Cyan, msg, Reset))
	l.emit(LogAction, msg)
}

// Progress emits a live sub-step progress detail to structured observers
// without writing to terminal or log outputs.
func (l *Logger) Progress(msg string) {
	l.emit(LogProgress, msg)
}

// Info logs an informational line.
func (l *Logger) Info(msg string) {
	l.writeBoth(fmt.Sprintf("  %s[*] %s%s\n", Bold, msg, Reset))
	l.emit(LogInfo, msg)
}

// Ok logs success, appending elapsed duration if the current step ran for at least 3s.
func (l *Logger) Ok(msg string) {
	l.mu.Lock()
	var line string
	if !l.stepStart.IsZero() {
		elapsed := time.Since(l.stepStart)
		if elapsed >= 3*time.Second {
			line = fmt.Sprintf("  %s[OK] %s %s(took %s)%s\n", Green, msg, Cyan, FormatDuration(elapsed), Reset)
		} else {
			line = fmt.Sprintf("  %s[OK] %s%s\n", Green, msg, Reset)
		}
	} else {
		line = fmt.Sprintf("  %s[OK] %s%s\n", Green, msg, Reset)
	}
	l.stepStart = time.Time{}
	_, _ = io.WriteString(l.termW, line)
	_, _ = io.WriteString(l.logW, line)
	fn := l.hook
	l.mu.Unlock()
	if fn != nil {
		fn(LogOk, msg)
	}
}

// Warn logs a warning line.
func (l *Logger) Warn(msg string) {
	l.writeBoth(fmt.Sprintf("  %s^ WARNING: %s%s\n", Yellow, msg, Reset))
	l.emit(LogWarn, msg)
}

// Err logs an error line.
func (l *Logger) Err(msg string) {
	l.writeBoth(fmt.Sprintf("  %s^ ERROR: %s%s\n", Red, msg, Reset))
	l.emit(LogErr, msg)
}

// Bootstrap logs a bootstrap install notice.
func (l *Logger) Bootstrap(msg string) {
	l.writeBoth(fmt.Sprintf("  %s%s--> [BOOTSTRAP] %s%s\n", Bold, Magenta, msg, Reset))
	l.emit(LogBootstrap, msg)
}

// Skip logs a skipped item inside a step.
func (l *Logger) Skip(msg string) {
	l.writeBoth(fmt.Sprintf("  %s[SKIP] %s%s\n", Yellow, msg, Reset))
	l.emit(LogSkip, msg)
}

// DryRun logs a dry-run preview line.
func (l *Logger) DryRun(msg string) {
	l.writeBoth(fmt.Sprintf("  %s[DRY-RUN] %s%s\n", Magenta, msg, Reset))
}
