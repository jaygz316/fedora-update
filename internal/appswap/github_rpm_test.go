package appswap

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/ui"
)

func TestSyncGitHubRPMDryRunAndUnavailable(t *testing.T) {
	var termBuf, logBuf bytes.Buffer
	log := ui.NewLogger(&termBuf, &logBuf)
	runner := &execx.Runner{DryRun: true, Log: log}

	// Non-existent binary & RPM should emit SkipStep cleanly without calling GitHub.
	called := false
	err := SyncGitHubRPM(context.Background(), GitHubRPMConfig{
		AppName:      "NoSuchApp",
		StepTitle:    "Core: NoSuchApp",
		BinName:      "fedora-update-nonexistent-bin-xyz",
		RPMName:      "fedora-update-nonexistent-rpm-xyz",
		Repo:         "owner/repo",
		AssetPattern: func(string) *regexp.Regexp { return regexp.MustCompile(`\.rpm$`) },
		DryRun:       true,
		Log:          log,
		Exec:         runner,
		LatestReleaseFn: func(context.Context, string) (netx.GitHubRelease, error) {
			called = true
			return netx.GitHubRelease{}, errors.New("should not be called")
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if called {
		t.Fatal("LatestReleaseFn should not be called when app is not installed")
	}
	if !strings.Contains(termBuf.String(), "NoSuchApp (not installed, skipping)") {
		t.Fatalf("unexpected output: %s", termBuf.String())
	}
}
