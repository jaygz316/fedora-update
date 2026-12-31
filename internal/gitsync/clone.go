package gitsync

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/jaygz316/fedora-update/internal/lock"
)

var cloneRepoTimeout = 180 * time.Second

// CloneRepo clones url into destDir on branch with primary remote remoteName (default "origin"),
// optionally adding a secondary upstream remote (e.g. "upstream" or "origin" on forks).
func CloneRepo(ctx context.Context, locks *lock.Manager, logW io.Writer, destDir, url, branch, remoteName, upstreamName, upstreamURL string) SyncResult {
	name := filepath.Base(destDir)
	if remoteName == "" {
		remoteName = "origin"
	}
	if locks != nil {
		g, err := locks.Acquire(ctx, lock.GitLockPath(name), 60*time.Second)
		if err != nil {
			return SyncResult{Status: StatusFailed, Name: name, Detail: "lock timeout"}
		}
		defer g.Release()
	}

	args := []string{"clone", "--quiet", "--origin", remoteName}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	args = append(args, url, destDir)

	cctx, cancel := context.WithTimeout(ctx, cloneRepoTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "git", args...)
	configureCmdGroup(cmd)
	cmd.Env = gitEnv(gitSSHCommand)
	if logW == nil {
		logW = io.Discard
	}
	cmd.Stdout = logW
	cmd.Stderr = logW
	if err := cmd.Run(); err != nil {
		_ = os.RemoveAll(destDir)
		detail := "clone failed"
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			detail = "clone timed out"
		}
		return SyncResult{Status: StatusFailed, Name: name, Detail: detail}
	}

	if upstreamName != "" && upstreamURL != "" {
		if err := gitRunToLog(ctx, 15*time.Second, destDir, "", logW, "remote", "add", upstreamName, upstreamURL); err != nil {
			return SyncResult{Status: StatusFailed, Name: name, Detail: "failed adding upstream remote"}
		}
	}

	shortSHA, _ := gitOutput(ctx, 10*time.Second, destDir, "", "rev-parse", "--short", "HEAD")
	if shortSHA == "" {
		shortSHA = "?"
	}
	return SyncResult{Status: StatusCloned, Name: name, Detail: shortSHA}
}
