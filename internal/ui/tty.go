package ui

import (
	"os"
	"sync"

	"golang.org/x/term"
)

// TTYGuard snapshots terminal termios state at startup and restores it after drift or exit.
type TTYGuard struct {
	mu    sync.Mutex
	fd    int
	state *term.State
}

// NewTTYGuard captures stdin terminal state if stdin is a TTY.
func NewTTYGuard() *TTYGuard {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return &TTYGuard{fd: -1}
	}
	state, err := term.GetState(fd)
	if err != nil {
		return &TTYGuard{fd: -1}
	}
	return &TTYGuard{fd: fd, state: state}
}

// Restore resets the terminal back to the captured termios state if available.
func (g *TTYGuard) Restore() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fd < 0 || g.state == nil {
		return
	}
	_ = term.Restore(g.fd, g.state)
}
