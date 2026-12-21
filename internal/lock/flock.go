// Package lock coordinates both in-process goroutines and cross-process flock locks.
package lock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// DefaultRPMTimeout is the default wait timeout for the RPM database lock.
const DefaultRPMTimeout = 1800 * time.Second

// Manager serializes access to lock files within the current process and across processes via flock(2).
type Manager struct {
	mu      sync.Mutex
	inProc  map[string]*sync.Mutex
	rpmPath string
}

// NewManager creates a Manager configured with the standard RPM lock path for the current UID.
func NewManager() *Manager {
	return &Manager{
		inProc:  make(map[string]*sync.Mutex),
		rpmPath: fmt.Sprintf("/tmp/fedora-update-rpm-%d.lock", os.Getuid()),
	}
}

// RPMLockPath returns the shared RPM database lock path.
func (m *Manager) RPMLockPath() string {
	return m.rpmPath
}

// RPMTimeout resolves UPDATE_RPM_LOCK_TIMEOUT (seconds) or returns DefaultRPMTimeout.
func RPMTimeout() time.Duration {
	raw := os.Getenv("UPDATE_RPM_LOCK_TIMEOUT")
	if raw == "" {
		return DefaultRPMTimeout
	}
	secs, err := strconv.Atoi(raw)
	if err != nil || secs <= 0 {
		return DefaultRPMTimeout
	}
	return time.Duration(secs) * time.Second
}

// GitLockPath returns the shared per-repo git lock file path under XDG_RUNTIME_DIR (or /tmp).
func GitLockPath(repoName string) string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = "/tmp"
	}
	return filepath.Join(base, fmt.Sprintf("fedora-update-git-%s.lock", repoName))
}

func (m *Manager) mutexFor(path string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mu, ok := m.inProc[path]; ok {
		return mu
	}
	mu := &sync.Mutex{}
	m.inProc[path] = mu
	return mu
}

// Guard represents a held lock. Release is safe to call multiple times.
type Guard struct {
	mu     *sync.Mutex
	file   *os.File
	once   sync.Once
	closed bool
}

// Release unlocks the flock, closes the descriptor, and releases the in-process mutex.
func (g *Guard) Release() {
	if g == nil {
		return
	}
	g.once.Do(func() {
		g.closed = true
		if g.file != nil {
			_ = unix.Flock(int(g.file.Fd()), unix.LOCK_UN)
			_ = g.file.Close()
		}
		if g.mu != nil {
			g.mu.Unlock()
		}
	})
}

// Acquire waits up to timeout (respecting ctx) to lock path both in-process and with flock(2).
func (m *Manager) Acquire(ctx context.Context, path string, timeout time.Duration) (*Guard, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create lock dir for %s: %w", path, err)
	}

	deadline := time.Now().Add(timeout)
	mu := m.mutexFor(path)

	for !mu.TryLock() {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for in-process lock %s", path)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("cancelled waiting for lock %s: %w", path, ctx.Err())
		case <-time.After(25 * time.Millisecond):
		}
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		mu.Unlock()
		return nil, fmt.Errorf("open lock file %s: %w", path, err)
	}

	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return &Guard{mu: mu, file: f}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = f.Close()
			mu.Unlock()
			return nil, fmt.Errorf("flock %s: %w", path, err)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			mu.Unlock()
			return nil, fmt.Errorf("timed out waiting for flock %s", path)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			mu.Unlock()
			return nil, fmt.Errorf("cancelled waiting for flock %s: %w", path, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// AcquireRPM acquires the shared RPM database lock using RPMTimeout().
func (m *Manager) AcquireRPM(ctx context.Context) (*Guard, error) {
	return m.Acquire(ctx, m.rpmPath, RPMTimeout())
}

// WithRPM executes fn while holding the RPM database lock.
func (m *Manager) WithRPM(ctx context.Context, fn func() error) error {
	g, err := m.AcquireRPM(ctx)
	if err != nil {
		return err
	}
	defer g.Release()
	return fn()
}
