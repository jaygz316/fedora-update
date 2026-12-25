package gitsync

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/ui"
)

func setupPreflightRepos(t *testing.T) (origin, work, other string) {
	t.Helper()
	tmp := t.TempDir()
	origin = filepath.Join(tmp, "origin.git")
	work = filepath.Join(tmp, "work")
	other = filepath.Join(tmp, "other")

	runGit(t, tmp, "init", "--bare", "-b", "main", origin)
	runGit(t, tmp, "clone", origin, work)
	runGit(t, work, "checkout", "-b", "main")
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "add", ".")
	runGit(t, work, "commit", "-m", "init")
	runGit(t, work, "push", "-u", "origin", "main")
	return origin, work, other
}

func stubPreflightHooks(t *testing.T, rev string, modified bool, exePath string, rebuildErr, execErr error) (*int, *int, *[]string) {
	t.Helper()
	prevBuildInfo := binaryBuildInfoFn
	prevRebuild := rebuildBinaryFn
	prevExec := execSelfFn
	prevExePath := executablePathFn
	prevRetry := preflightRetryDelay
	t.Cleanup(func() {
		binaryBuildInfoFn = prevBuildInfo
		rebuildBinaryFn = prevRebuild
		execSelfFn = prevExec
		executablePathFn = prevExePath
		preflightRetryDelay = prevRetry
		_ = os.Unsetenv(envReexecFlag)
		_ = os.Unsetenv(envReexecNote)
		_ = os.Unsetenv("FEDORA_UPDATE_PREFLIGHT_DONE")
	})

	preflightRetryDelay = 0
	binaryBuildInfoFn = func() (string, bool, bool) {
		return rev, modified, rev != ""
	}
	executablePathFn = func() (string, error) {
		return exePath, nil
	}

	rebuilds := 0
	execs := 0
	var execEnv []string
	rebuildBinaryFn = func(_ context.Context, _, _ string, _ io.Writer) error {
		rebuilds++
		return rebuildErr
	}
	execSelfFn = func(_ string, _ []string, envv []string) error {
		execs++
		execEnv = append([]string(nil), envv...)
		return execErr
	}
	return &rebuilds, &execs, &execEnv
}

func TestSelfUpdatePreflightUpToDateMatchesBinary(t *testing.T) {
	_, work, _ := setupPreflightRepos(t)
	head := runGitOutput(t, work, "rev-parse", "HEAD")

	rebuilds, execs, _ := stubPreflightHooks(t, head, false, "/opt/update/bin/update", nil, nil)
	var out bytes.Buffer
	res := SelfUpdatePreflight(context.Background(), cli.Options{}, work, ui.NewLogger(&out, &out))

	if !res.Done {
		t.Fatalf("expected Done=true, got %+v", res)
	}
	if *rebuilds != 0 || *execs != 0 {
		t.Fatalf("expected no rebuild/reexec when up to date, got rebuilds=%d execs=%d", *rebuilds, *execs)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", res.Warnings)
	}
}

func TestSelfUpdatePreflightPullsRebuildsAndReexecs(t *testing.T) {
	origin, work, other := setupPreflightRepos(t)
	oldHead := runGitOutput(t, work, "rev-parse", "HEAD")

	runGit(t, filepath.Dir(origin), "clone", origin, other)
	runGit(t, other, "checkout", "main")
	if err := os.WriteFile(filepath.Join(other, "b.txt"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, other, "add", ".")
	runGit(t, other, "commit", "-m", "second")
	runGit(t, other, "tag", "v1.0.0")
	runGit(t, other, "push", "origin", "main", "v1.0.0")
	wantHead := runGitOutput(t, other, "rev-parse", "main")

	rebuilds, execs, execEnv := stubPreflightHooks(t, oldHead, false, "/opt/update/bin/update", nil, nil)
	var out bytes.Buffer
	res := SelfUpdatePreflight(context.Background(), cli.Options{}, work, ui.NewLogger(&out, &out))

	if !res.Done {
		t.Fatalf("expected Done=true, got %+v", res)
	}
	if got := runGitOutput(t, work, "rev-parse", "HEAD"); got != wantHead {
		t.Fatalf("work HEAD = %s, want %s", got, wantHead)
	}
	if tags := runGitOutput(t, work, "tag", "-l", "v1.0.0"); tags != "" {
		t.Fatalf("expected --no-tags fetch to skip v1.0.0, got %q", tags)
	}
	if *rebuilds != 1 || *execs != 1 {
		t.Fatalf("expected 1 rebuild and 1 reexec, got rebuilds=%d execs=%d", *rebuilds, *execs)
	}
	foundReexec := false
	foundNote := false
	for _, kv := range *execEnv {
		if kv == envReexecFlag+"=1" {
			foundReexec = true
		}
		if strings.HasPrefix(kv, envReexecNote+"=") && strings.Contains(kv, shortSHA(wantHead)) {
			foundNote = true
		}
	}
	if !foundReexec || !foundNote {
		t.Fatalf("expected reexec env vars in %v", *execEnv)
	}
}

func TestSelfUpdatePreflightRebuildsStaleBinaryWhenHeadMatchesUpstream(t *testing.T) {
	_, work, _ := setupPreflightRepos(t)
	head := runGitOutput(t, work, "rev-parse", "HEAD")

	// Simulate manual git pull without make build: binary built from older commit.
	rebuilds, execs, _ := stubPreflightHooks(t, "0000000000000000000000000000000000000000", false, "/opt/update/bin/update", nil, nil)
	var out bytes.Buffer
	res := SelfUpdatePreflight(context.Background(), cli.Options{}, work, ui.NewLogger(&out, &out))

	if !res.Done {
		t.Fatalf("expected Done=true, got %+v", res)
	}
	if *rebuilds != 1 || *execs != 1 {
		t.Fatalf("expected stale binary rebuild+reexec when HEAD==@{u}, got rebuilds=%d execs=%d", *rebuilds, *execs)
	}
	if !strings.Contains(res.Summary, shortSHA(head)) {
		t.Fatalf("expected summary to mention %s, got %q", shortSHA(head), res.Summary)
	}
}

func TestSelfUpdatePreflightRebuildsDirtyBuiltBinaryOnCleanRepo(t *testing.T) {
	_, work, _ := setupPreflightRepos(t)
	head := runGitOutput(t, work, "rev-parse", "HEAD")

	rebuilds, execs, _ := stubPreflightHooks(t, head, true, "/opt/update/bin/update", nil, nil)
	var out bytes.Buffer
	res := SelfUpdatePreflight(context.Background(), cli.Options{}, work, ui.NewLogger(&out, &out))

	if !res.Done || *rebuilds != 1 || *execs != 1 {
		t.Fatalf("expected dirty-built binary on clean repo to rebuild+reexec, got res=%+v rebuilds=%d execs=%d", res, *rebuilds, *execs)
	}
}

func TestSelfUpdatePreflightSkipsDirtyWorkingTree(t *testing.T) {
	_, work, _ := setupPreflightRepos(t)
	if err := os.WriteFile(filepath.Join(work, "dirty.txt"), []byte("wip"), 0o644); err != nil {
		t.Fatal(err)
	}

	rebuilds, execs, _ := stubPreflightHooks(t, "0000000", false, "/opt/update/bin/update", nil, nil)
	var out bytes.Buffer
	res := SelfUpdatePreflight(context.Background(), cli.Options{}, work, ui.NewLogger(&out, &out))

	if res.Done || *rebuilds != 0 || *execs != 0 {
		t.Fatalf("expected dirty repo to skip preflight, got res=%+v rebuilds=%d execs=%d", res, *rebuilds, *execs)
	}
}

func TestSelfUpdatePreflightSurfacesFetchAndExecErrors(t *testing.T) {
	t.Run("fetch failure recorded in warnings and log", func(t *testing.T) {
		_, work, _ := setupPreflightRepos(t)
		runGit(t, work, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))

		rebuilds, execs, _ := stubPreflightHooks(t, "0000000", false, "/opt/update/bin/update", nil, nil)
		var out bytes.Buffer
		res := SelfUpdatePreflight(context.Background(), cli.Options{}, work, ui.NewLogger(&out, &out))

		if res.Done || *rebuilds != 0 || *execs != 0 {
			t.Fatalf("expected fetch failure to not rebuild, got res=%+v rebuilds=%d execs=%d", res, *rebuilds, *execs)
		}
		if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "Could not fetch upstream") {
			t.Fatalf("expected fetch warning, got %v", res.Warnings)
		}
		if strings.TrimSpace(res.LogText) == "" {
			t.Fatal("expected git fetch error details in LogText")
		}
	})

	t.Run("exec failure produces warning", func(t *testing.T) {
		_, work, _ := setupPreflightRepos(t)
		rebuilds, execs, _ := stubPreflightHooks(t, "0000000", false, "/opt/update/bin/update", nil, errors.New("EACCES"))
		var out bytes.Buffer
		res := SelfUpdatePreflight(context.Background(), cli.Options{}, work, ui.NewLogger(&out, &out))

		if *rebuilds != 1 || *execs != 1 {
			t.Fatalf("expected rebuild+exec attempt, got rebuilds=%d execs=%d", *rebuilds, *execs)
		}
		if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "restart failed") {
			t.Fatalf("expected exec warning, got %v", res.Warnings)
		}
	})
}

func TestSelfUpdatePreflightReexecShortCircuitsAndClearsEnv(t *testing.T) {
	t.Setenv(envReexecFlag, "1")
	t.Setenv(envReexecNote, "fedora-update updated (abc1234 -> def5678)")

	var out bytes.Buffer
	res := SelfUpdatePreflight(context.Background(), cli.Options{}, "", ui.NewLogger(&out, &out))
	if !res.Done || !res.Updated {
		t.Fatalf("expected Done=true Updated=true, got %+v", res)
	}
	if res.Summary != "fedora-update updated (abc1234 -> def5678)" {
		t.Fatalf("unexpected summary: %q", res.Summary)
	}
	if os.Getenv(envReexecFlag) != "" || os.Getenv(envReexecNote) != "" {
		t.Fatalf("expected reexec env vars to be cleared after consumption")
	}
}
