// Package gitsync implements guarded git updates, locked fast-forward sync, and Go self-update preflight.
package gitsync

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/ui"
)

const gitSSHCommand = "ssh -o BatchMode=yes -o ConnectTimeout=15"
const gitFastSSHCommand = "ssh -o BatchMode=yes -o ConnectTimeout=10"

// SyncStatus classifies the result of FastForwardSync.
type SyncStatus string

const (
	StatusUpdated        SyncStatus = "UPDATED"
	StatusUpToDate       SyncStatus = "UP_TO_DATE"
	StatusSkipDirty      SyncStatus = "SKIP_DIRTY"
	StatusSkipNoUpstream SyncStatus = "SKIP_NO_UPSTREAM"
	StatusSkipAhead      SyncStatus = "SKIP_AHEAD"
	StatusSkipDiverged   SyncStatus = "SKIP_DIVERGED"
	StatusFailed         SyncStatus = "FAILED"
)

// SyncResult describes the outcome of synchronizing one repository.
type SyncResult struct {
	Status SyncStatus
	Name   string
	Detail string
}

func gitEnv(sshCmd string) []string {
	env := append([]string(nil), os.Environ()...)
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND="+sshCmd)
}

func gitOutput(ctx context.Context, timeout time.Duration, dir, sshCmd string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(cctx, "git", full...)
	if sshCmd != "" {
		cmd.Env = gitEnv(sshCmd)
	} else {
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func gitRunToLog(ctx context.Context, timeout time.Duration, dir, sshCmd, logFilePath string, args ...string) error {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(cctx, "git", full...)
	cmd.Env = gitEnv(sshCmd)
	if logFilePath != "" {
		if lf, err := os.OpenFile(logFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			cmd.Stdout = lf
			cmd.Stderr = lf
			err = cmd.Run()
			_ = lf.Close()
			return err
		}
	}
	return cmd.Run()
}

// SafeRepoUpdate mirrors lib/apps.sh:safe_git_repo_update (dirty check, upstream check, fetch, rebase --autostash).
func SafeRepoUpdate(ctx context.Context, log *ui.Logger, repoPath string, dryRun bool) {
	name := filepath.Base(repoPath)
	info, err := os.Stat(repoPath)
	if err != nil || !info.IsDir() {
		log.Warn(name + " not found, skipping.")
		return
	}
	if _, err := gitOutput(ctx, 10*time.Second, repoPath, "", "rev-parse", "--is-inside-work-tree"); err != nil {
		log.Warn(name + " is not a git repo.")
		return
	}

	log.Action("Inspecting " + name + "...")
	dirty, _ := gitOutput(ctx, 15*time.Second, repoPath, "", "status", "--porcelain")
	if dirty != "" {
		log.Skip("Local changes in " + name + "; skipping pull to preserve local edits.")
		return
	}
	upstream, err := gitOutput(ctx, 10*time.Second, repoPath, "", "rev-parse", "@{u}")
	if err != nil || upstream == "" {
		log.Skip(name + " has no upstream tracking branch; skipping.")
		return
	}
	if dryRun {
		log.Info("[DRY-RUN] Would fetch & pull upstream changes into " + name)
		return
	}

	log.Action("Fetching upstream for " + name + "...")
	if err := gitRunToLog(ctx, 45*time.Second, repoPath, gitSSHCommand, "", "fetch", "--all", "--prune"); err != nil {
		log.Warn("Fetch timed out for " + name + ".")
		return
	}
	localC, _ := gitOutput(ctx, 10*time.Second, repoPath, "", "rev-parse", "HEAD")
	upstreamC, _ := gitOutput(ctx, 10*time.Second, repoPath, "", "rev-parse", "@{u}")
	if localC != "" && upstreamC != "" && localC == upstreamC {
		log.Ok(name + " is already up to date.")
		return
	}
	log.Info("Pulling upstream changes into " + name + "...")
	if err := gitRunToLog(ctx, 60*time.Second, repoPath, gitSSHCommand, "", "pull", "--rebase", "--autostash"); err == nil {
		log.Ok(name + " synchronized.")
	} else {
		log.Warn("Pull/rebase failed for " + name + ".")
	}
}

// FastForwardSync acquires a per-repo flock and pulls cleanly only when behind and not ahead/dirty.
func FastForwardSync(ctx context.Context, locks *lock.Manager, logFilePath, repoPath string) SyncResult {
	name := filepath.Base(repoPath)
	if locks != nil {
		g, err := locks.Acquire(ctx, lock.GitLockPath(name), 60*time.Second)
		if err != nil {
			return SyncResult{Status: StatusFailed, Name: name, Detail: "lock timeout"}
		}
		defer g.Release()
	}

	dirty, _ := gitOutput(ctx, 15*time.Second, repoPath, "", "status", "--porcelain")
	if dirty != "" || hasInProgressGitOp(repoPath) {
		return SyncResult{Status: StatusSkipDirty, Name: name}
	}
	upstream, err := gitOutput(ctx, 10*time.Second, repoPath, "", "rev-parse", "@{u}")
	if err != nil || upstream == "" {
		return SyncResult{Status: StatusSkipNoUpstream, Name: name}
	}
	if err := gitRunToLog(ctx, 30*time.Second, repoPath, gitFastSSHCommand, logFilePath, "fetch", "--quiet"); err != nil {
		return SyncResult{Status: StatusFailed, Name: name, Detail: "fetch failed"}
	}
	ahead, behind := AheadBehind(ctx, repoPath)
	switch {
	case ahead == 0 && behind == 0:
		return SyncResult{Status: StatusUpToDate, Name: name}
	case behind == 0 && ahead > 0:
		return SyncResult{Status: StatusSkipAhead, Name: name, Detail: fmt.Sprintf("%d ahead", ahead)}
	case ahead > 0 && behind > 0:
		return SyncResult{Status: StatusSkipDiverged, Name: name, Detail: fmt.Sprintf("%d ahead, %d behind", ahead, behind)}
	}

	oldShort, _ := gitOutput(ctx, 10*time.Second, repoPath, "", "rev-parse", "--short", "HEAD")
	if oldShort == "" {
		oldShort = "?"
	}
	if err := gitRunToLog(ctx, 45*time.Second, repoPath, gitFastSSHCommand, logFilePath, "pull", "--ff-only", "--quiet"); err != nil {
		return SyncResult{Status: StatusFailed, Name: name, Detail: "fast-forward pull failed"}
	}
	newShort, _ := gitOutput(ctx, 10*time.Second, repoPath, "", "rev-parse", "--short", "HEAD")
	if newShort == "" {
		newShort = "?"
	}
	return SyncResult{Status: StatusUpdated, Name: name, Detail: oldShort + ".." + newShort}
}

// AheadBehind returns (ahead, behind) counts comparing HEAD against @{u}.
func AheadBehind(ctx context.Context, repoPath string) (ahead, behind int) {
	out, err := gitOutput(ctx, 10*time.Second, repoPath, "", "rev-list", "--left-right", "--count", "HEAD...@{u}")
	if err != nil {
		return 0, 0
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return 0, 0
	}
	ahead, _ = strconv.Atoi(fields[0])
	behind, _ = strconv.Atoi(fields[1])
	return ahead, behind
}

func hasInProgressGitOp(repoPath string) bool {
	gitDir := filepath.Join(repoPath, ".git")
	for _, marker := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD"} {
		if _, err := os.Stat(filepath.Join(gitDir, marker)); err == nil {
			return true
		}
	}
	return false
}
