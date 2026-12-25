package gitsync

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/ui"
	"github.com/jaygz316/fedora-update/internal/version"
)

const (
	envReexecFlag = "FEDORA_UPDATE_REEXEC"
	envReexecNote = "FEDORA_UPDATE_REEXEC_NOTE"
)

var (
	preflightFetchTimeout = 30 * time.Second
	preflightRetryDelay   = 2 * time.Second
	binaryBuildInfoFn     = readBinaryBuildInfo
	rebuildBinaryFn       = RebuildBinary
	execSelfFn            = syscall.Exec
	executablePathFn      = resolveExecutablePath
)

// PreflightResult summarizes the outcome of SelfUpdatePreflight so callers can
// persist captured logs and surface warnings inside the TUI or self-update recipe.
type PreflightResult struct {
	Done     bool
	Updated  bool
	Summary  string
	Warnings []string
	LogText  string
}

// ResolveRepoDir locates the fedora-update git repository root.
func ResolveRepoDir() string {
	if envDir := os.Getenv("FEDORA_UPDATE_REPO"); envDir != "" {
		if isDir(filepath.Join(envDir, ".git")) {
			return envDir
		}
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		for i := 0; i < 3; i++ {
			if isDir(filepath.Join(dir, ".git")) {
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	home, err := os.UserHomeDir()
	if err == nil {
		cand := filepath.Join(home, "projects", "update")
		if isDir(filepath.Join(cand, ".git")) {
			return cand
		}
	}
	return ""
}

// ResolveInstalledBinary returns the resolved path of the running binary unless
// it lives inside the OS temporary directory (e.g. go run / go test).
func ResolveInstalledBinary() (string, bool) {
	exe, err := executablePathFn()
	if err != nil || isTempExecutable(exe) {
		return "", false
	}
	return exe, true
}

func resolveExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		exe = resolved
	}
	return exe, nil
}

func isTempExecutable(exePath string) bool {
	if exePath == "" {
		return true
	}
	tmpDir := filepath.Clean(os.TempDir())
	clean := filepath.Clean(exePath)
	return strings.HasPrefix(clean, tmpDir+string(os.PathSeparator))
}

func readBinaryBuildInfo() (revision string, modified bool, ok bool) {
	bi, ok := debug.ReadBuildInfo()
	if !ok || bi == nil {
		return "", false, false
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = strings.TrimSpace(s.Value)
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	return revision, modified, revision != ""
}

// NeedsBinaryRebuild reports whether the currently running binary was built from a
// different commit than localHead (or from a dirty tree when the repo is now clean).
func NeedsBinaryRebuild(localHead, dirty string) (bool, string) {
	if localHead == "" || dirty != "" {
		return false, ""
	}
	rev, modified, ok := binaryBuildInfoFn()
	if !ok || rev == "" {
		return false, ""
	}
	if rev != localHead {
		return true, fmt.Sprintf("binary %s != HEAD %s", shortSHA(rev), shortSHA(localHead))
	}
	if modified {
		return true, "binary built from modified tree"
	}
	return false, ""
}

// RebuildBinary compiles ./cmd/update from repoDir into a sibling temporary file
// and atomically swaps it over exePath.
func RebuildBinary(ctx context.Context, repoDir, exePath string, logW io.Writer) error {
	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("'go' is unavailable in PATH: %w", err)
	}
	if logW == nil {
		logW = io.Discard
	}
	buildNum, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-list", "--count", "HEAD")
	commit, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "--short", "HEAD")
	date, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "show", "-s", "--format=%cs", "HEAD")
	ldflags := version.LDFlags(buildNum, commit, date)

	tmpBin := filepath.Join(filepath.Dir(exePath), fmt.Sprintf(".update.new.%d", os.Getpid()))
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(cctx, "go", "build", "-ldflags="+ldflags, "-o", tmpBin, "./cmd/update")
	build.Dir = repoDir
	build.Stdout = logW
	build.Stderr = logW
	if err := build.Run(); err != nil {
		_ = os.Remove(tmpBin)
		return fmt.Errorf("go build failed: %w", err)
	}
	if err := os.Rename(tmpBin, exePath); err != nil {
		_ = os.Remove(tmpBin)
		return fmt.Errorf("binary swap failed: %w", err)
	}
	return nil
}

// SelfUpdatePreflight fetches and syncs the fedora-update repo when clean, checks
// whether the running binary matches HEAD, and if HEAD advanced or the binary is
// stale, rebuilds the Go binary atomically and re-execs once before any recipes run.
func SelfUpdatePreflight(ctx context.Context, opts cli.Options, repoDir string, log *ui.Logger) PreflightResult {
	if os.Getenv(envReexecFlag) == "1" {
		note := os.Getenv(envReexecNote)
		_ = os.Unsetenv(envReexecFlag)
		_ = os.Unsetenv(envReexecNote)
		if note == "" {
			note = "fedora-update updated in pre-flight"
		}
		return PreflightResult{
			Done:    true,
			Updated: true,
			Summary: note,
		}
	}
	if opts.DryRun {
		return PreflightResult{}
	}
	for _, sk := range opts.SkipModules {
		if sk == "self" {
			return PreflightResult{}
		}
	}
	if repoDir == "" || !isDir(filepath.Join(repoDir, ".git")) {
		return PreflightResult{}
	}

	var (
		res    PreflightResult
		logBuf bytes.Buffer
	)
	addWarn := func(msg string) {
		log.Warn(msg)
		res.Warnings = append(res.Warnings, msg)
	}
	finish := func() PreflightResult {
		res.LogText = logBuf.String()
		return res
	}

	dirty, _ := gitOutput(ctx, 15*time.Second, repoDir, "", "status", "--porcelain")
	if dirty != "" || hasInProgressGitOp(repoDir) {
		msg := "Local changes in fedora-update; skipping pre-flight self-update."
		log.Skip(msg)
		res.Summary = msg
		return finish()
	}

	upstream, err := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "@{u}")
	if err != nil || upstream == "" {
		addWarn("fedora-update has no upstream tracking branch; skipping pre-flight self-update.")
		return finish()
	}

	log.Action("Checking fedora-update for updates...")
	fetchArgs := trackedFetchArgs(ctx, repoDir)
	if err := fetchWithRetry(ctx, repoDir, &logBuf, fetchArgs); err != nil {
		addWarn("Could not fetch upstream for fedora-update (offline or unreachable); continuing with local copy.")
		return finish()
	}

	oldHead, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "HEAD")
	ahead, behind := AheadBehind(ctx, repoDir)

	if behind > 0 {
		var syncArgs []string
		if ahead == 0 {
			syncArgs = []string{"merge", "--ff-only", "--quiet", "@{u}"}
		} else {
			syncArgs = []string{"rebase", "--autostash", "@{u}"}
		}
		if err := gitRunToLog(ctx, 45*time.Second, repoDir, gitFastSSHCommand, &logBuf, syncArgs...); err != nil {
			addWarn("Pre-flight sync failed for fedora-update; continuing with local copy.")
			return finish()
		}
	}

	newHead, _ := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "HEAD")
	headChanged := oldHead != "" && newHead != "" && oldHead != newHead
	staleBin, staleReason := NeedsBinaryRebuild(newHead, "")

	if !headChanged && !staleBin {
		_ = os.Setenv("FEDORA_UPDATE_PREFLIGHT_DONE", "1")
		res.Done = true
		if ahead > 0 && behind == 0 {
			res.Summary = fmt.Sprintf("fedora-update up to date with upstream (%d local commit(s) ahead)", ahead)
		} else {
			res.Summary = fmt.Sprintf("fedora-update already up to date (%s)", shortSHA(newHead))
		}
		return finish()
	}

	exePath, err := executablePathFn()
	if err != nil || isTempExecutable(exePath) {
		if headChanged {
			addWarn("fedora-update pulled new commits, but could not resolve installed binary for rebuild.")
		}
		res.Done = headChanged
		return finish()
	}

	if headChanged {
		log.Action(fmt.Sprintf("Rebuilding fedora-update (%s -> %s)...", shortSHA(oldHead), shortSHA(newHead)))
	} else {
		log.Action(fmt.Sprintf("Rebuilding stale fedora-update binary (%s)...", staleReason))
	}

	if err := rebuildBinaryFn(ctx, repoDir, exePath, &logBuf); err != nil {
		addWarn(fmt.Sprintf("fedora-update rebuild failed (%v); continuing with current binary.", err))
		res.Done = true
		return finish()
	}

	var note string
	if headChanged {
		note = fmt.Sprintf("fedora-update updated (%s -> %s)", shortSHA(oldHead), shortSHA(newHead))
	} else {
		note = fmt.Sprintf("fedora-update binary rebuilt (%s)", shortSHA(newHead))
	}
	log.Ok(note + "; restarting with latest version...")

	nextEnv := withEnvOverrides(os.Environ(), map[string]string{
		envReexecFlag: "1",
		envReexecNote: note,
	})
	if err := execSelfFn(exePath, os.Args, nextEnv); err != nil {
		addWarn(fmt.Sprintf("%s, but restart failed (%v); continuing with current binary.", note, err))
	}
	res.Done = true
	res.Summary = note
	return finish()
}

func fetchWithRetry(ctx context.Context, repoDir string, logW io.Writer, fetchArgs []string) error {
	err := gitRunToLog(ctx, preflightFetchTimeout, repoDir, gitFastSSHCommand, logW, fetchArgs...)
	if err == nil || ctx.Err() != nil {
		return err
	}
	if preflightRetryDelay > 0 {
		timer := time.NewTimer(preflightRetryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return gitRunToLog(ctx, preflightFetchTimeout, repoDir, gitFastSSHCommand, logW, fetchArgs...)
}

func withEnvOverrides(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		key, _, ok := strings.Cut(kv, "=")
		if ok {
			if _, replace := overrides[key]; replace {
				continue
			}
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// RepoHead returns the full HEAD commit SHA for repoDir, or "" on failure.
func RepoHead(ctx context.Context, repoDir string) string {
	out, err := gitOutput(ctx, 10*time.Second, repoDir, "", "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

// RepoDirty returns porcelain status output for repoDir (empty when clean).
func RepoDirty(ctx context.Context, repoDir string) string {
	out, _ := gitOutput(ctx, 15*time.Second, repoDir, "", "status", "--porcelain")
	return out
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
