package gitsync

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jaygz316/fedora-update/internal/lock"
)

func TestCloneRepoCustomRemoteAndFastForwardSync(t *testing.T) {
	tmp := t.TempDir()
	upstreamBare := filepath.Join(tmp, "upstream.git")
	jayBare := filepath.Join(tmp, "jay.git")
	seed := filepath.Join(tmp, "seed")
	upstreamWork := filepath.Join(tmp, "upstream-work")
	jayWork := filepath.Join(tmp, "jay-work")
	dest := filepath.Join(tmp, "bookorbit")

	runGit(t, tmp, "init", "--bare", "-b", "main", upstreamBare)
	runGit(t, tmp, "init", "--bare", "-b", "main", jayBare)

	runGit(t, tmp, "clone", jayBare, seed)
	runGit(t, seed, "checkout", "-b", "main")
	if err := os.WriteFile(filepath.Join(seed, "a.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, seed, "add", ".")
	runGit(t, seed, "commit", "-m", "init")
	runGit(t, seed, "push", "-u", "origin", "main")
	runGit(t, seed, "remote", "add", "up", upstreamBare)
	runGit(t, seed, "push", "up", "main")

	mgr := lock.NewManager()
	res := CloneRepo(context.Background(), mgr, nil, dest, jayBare, "main", "jay", "origin", upstreamBare)
	if res.Status != StatusCloned {
		t.Fatalf("expected CLONED, got %+v", res)
	}

	if got := runGitOutput(t, dest, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); got != "jay/main" {
		t.Fatalf("upstream tracking = %q, want jay/main", got)
	}
	if got := runGitOutput(t, dest, "remote", "get-url", "origin"); got != upstreamBare {
		t.Fatalf("origin URL = %q, want %q", got, upstreamBare)
	}

	// Advance jay remote -> FastForwardSync should update.
	runGit(t, tmp, "clone", jayBare, jayWork)
	if err := os.WriteFile(filepath.Join(jayWork, "jay.txt"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, jayWork, "add", ".")
	runGit(t, jayWork, "commit", "-m", "jay commit")
	runGit(t, jayWork, "push")

	res = FastForwardSync(context.Background(), mgr, nil, dest)
	if res.Status != StatusUpdated {
		t.Fatalf("expected UPDATED after jay push, got %+v", res)
	}

	// Advance upstream origin remote -> FastForwardSync should ignore it and report UP_TO_DATE.
	runGit(t, tmp, "clone", upstreamBare, upstreamWork)
	if err := os.WriteFile(filepath.Join(upstreamWork, "up.txt"), []byte("3"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, upstreamWork, "add", ".")
	runGit(t, upstreamWork, "commit", "-m", "upstream commit")
	runGit(t, upstreamWork, "push")

	res = FastForwardSync(context.Background(), mgr, nil, dest)
	if res.Status != StatusUpToDate {
		t.Fatalf("expected UP_TO_DATE after upstream origin push, got %+v", res)
	}
}
