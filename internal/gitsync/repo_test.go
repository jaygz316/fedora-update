package gitsync

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/ui"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestFastForwardSync(t *testing.T) {
	tmp := t.TempDir()
	origin := filepath.Join(tmp, "origin.git")
	work := filepath.Join(tmp, "work")
	other := filepath.Join(tmp, "other")

	runGit(t, tmp, "init", "--bare", origin)
	runGit(t, tmp, "clone", origin, work)
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "add", ".")
	runGit(t, work, "commit", "-m", "init")
	runGit(t, work, "push", "-u", "origin", "HEAD")

	mgr := lock.NewManager()
	res := FastForwardSync(context.Background(), mgr, nil, work)
	if res.Status != StatusUpToDate {
		t.Fatalf("expected UP_TO_DATE, got %+v", res)
	}

	// Advance origin from a second clone
	runGit(t, tmp, "clone", origin, other)
	if err := os.WriteFile(filepath.Join(other, "b.txt"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "add", ".")
	runGit(t, other, "commit", "-m", "second")
	runGit(t, other, "push")

	res = FastForwardSync(context.Background(), mgr, nil, work)
	if res.Status != StatusUpdated {
		t.Fatalf("expected UPDATED, got %+v", res)
	}

	// Dirty tree should be skipped
	if err := os.WriteFile(filepath.Join(work, "dirty.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = FastForwardSync(context.Background(), mgr, nil, work)
	if res.Status != StatusSkipDirty {
		t.Fatalf("expected SKIP_DIRTY, got %+v", res)
	}
}

func runGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v failed: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func TestSafeRepoUpdate(t *testing.T) {
	tmp := t.TempDir()
	origin := filepath.Join(tmp, "origin.git")
	work := filepath.Join(tmp, "work")
	other := filepath.Join(tmp, "other")

	runGit(t, tmp, "init", "--bare", "-b", "main", origin)
	runGit(t, tmp, "clone", origin, work)
	runGit(t, work, "checkout", "-b", "main")
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "add", ".")
	runGit(t, work, "commit", "-m", "init")
	runGit(t, work, "push", "-u", "origin", "main")

	// 1. Up to date
	var buf bytes.Buffer
	log := ui.NewLogger(&buf, &buf)
	SafeRepoUpdate(context.Background(), log, work, false)
	if !strings.Contains(buf.String(), "is already up to date.") {
		t.Fatalf("expected up-to-date log, got:\n%s", buf.String())
	}

	// 2. Upstream moves ahead, with an unrelated branch and tag
	runGit(t, tmp, "clone", origin, other)
	runGit(t, other, "checkout", "main")
	if err := os.WriteFile(filepath.Join(other, "b.txt"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "add", ".")
	runGit(t, other, "commit", "-m", "second")
	runGit(t, other, "tag", "v9.9.9")
	runGit(t, other, "push", "origin", "main", "v9.9.9")
	runGit(t, other, "checkout", "-b", "other-branch")
	if err := os.WriteFile(filepath.Join(other, "c.txt"), []byte("3"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "add", ".")
	runGit(t, other, "commit", "-m", "other")
	runGit(t, other, "push", "origin", "other-branch")

	wantHead := runGitOutput(t, other, "rev-parse", "main")
	buf.Reset()
	SafeRepoUpdate(context.Background(), log, work, false)
	if !strings.Contains(buf.String(), "synchronized.") {
		t.Fatalf("expected synchronized log, got:\n%s", buf.String())
	}
	if got := runGitOutput(t, work, "rev-parse", "HEAD"); got != wantHead {
		t.Fatalf("work HEAD = %s, want %s", got, wantHead)
	}
	if tags := runGitOutput(t, work, "tag", "-l", "v9.9.9"); tags != "" {
		t.Fatalf("expected tag v9.9.9 not to be fetched, got %q", tags)
	}

	// 3. Dirty tree skips pull
	dirtyFile := filepath.Join(work, "dirty.txt")
	if err := os.WriteFile(dirtyFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	SafeRepoUpdate(context.Background(), log, work, false)
	if !strings.Contains(buf.String(), "skipping pull") {
		t.Fatalf("expected skipping pull log, got:\n%s", buf.String())
	}
	if err := os.Remove(dirtyFile); err != nil {
		t.Fatal(err)
	}

	// 4. Nonexistent origin logs Fetch failed (not timed out)
	runGit(t, work, "remote", "set-url", "origin", filepath.Join(tmp, "missing.git"))
	buf.Reset()
	SafeRepoUpdate(context.Background(), log, work, false)
	if !strings.Contains(buf.String(), "Fetch failed for") {
		t.Fatalf("expected Fetch failed log, got:\n%s", buf.String())
	}
	if strings.Contains(buf.String(), "Fetch timed out") {
		t.Fatalf("did not expect Fetch timed out log, got:\n%s", buf.String())
	}

	// 5. Expired fetch timeout logs Fetch timed out
	runGit(t, work, "remote", "set-url", "origin", origin)
	prevTimeout := safeRepoFetchTimeout
	safeRepoFetchTimeout = 1 * time.Nanosecond
	t.Cleanup(func() { safeRepoFetchTimeout = prevTimeout })
	buf.Reset()
	SafeRepoUpdate(context.Background(), log, work, false)
	if !strings.Contains(buf.String(), "Fetch timed out for") {
		t.Fatalf("expected Fetch timed out log, got:\n%s", buf.String())
	}
}

func TestGitRunToLogKillsChildProcessGroup(t *testing.T) {
	tmp := t.TempDir()
	fakeSSH := filepath.Join(tmp, "fake-ssh.sh")
	if err := os.WriteFile(fakeSSH, []byte("#!/bin/sh\nsleep 30 &\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	start := time.Now()
	err := gitRunToLog(context.Background(), 250*time.Millisecond, tmp, fakeSSH, &buf, "ls-remote", "ssh://127.0.0.1/nonexistent.git")
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed >= 3*time.Second {
		t.Fatalf("gitRunToLog took %s, expected < 3s (child process group may not have been killed)", elapsed)
	}
}
