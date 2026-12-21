package gitsync

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jaygz316/fedora-update/internal/lock"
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
