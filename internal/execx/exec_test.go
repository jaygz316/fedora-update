package execx

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/ui"
)

func TestRunnerDryRun(t *testing.T) {
	var termBuf, logBuf bytes.Buffer
	r := &Runner{DryRun: true, Log: ui.NewLogger(&termBuf, &logBuf), Locks: lock.NewManager()}

	if err := r.RunOrDry(context.Background(), "false"); err != nil {
		t.Fatalf("dry-run should not fail: %v", err)
	}
	if !strings.Contains(termBuf.String(), "[DRY-RUN] Would run: false") {
		t.Fatalf("unexpected dry-run output: %q", termBuf.String())
	}
}

func TestStreamLinesAndExitCode(t *testing.T) {
	var termBuf, logBuf bytes.Buffer
	r := &Runner{Log: ui.NewLogger(&termBuf, &logBuf)}

	var lines []string
	rc, err := r.StreamLines(context.Background(), "bash", []string{"-c", "echo one; echo two; exit 3"}, nil, func(line string) {
		lines = append(lines, line)
	})
	if err == nil || rc != 3 {
		t.Fatalf("got rc=%d err=%v, want rc=3 non-nil err", rc, err)
	}
	if len(lines) != 2 || lines[0] != "one" || lines[1] != "two" {
		t.Fatalf("unexpected lines: %v", lines)
	}
}

func TestNeedsRPMLock(t *testing.T) {
	if !needsRPMLock("sudo", []string{"dnf", "upgrade"}) {
		t.Error("expected sudo dnf to require RPM lock")
	}
	if !needsRPMLock("sudo", []string{"rpm", "-Uvh", "foo.rpm"}) {
		t.Error("expected sudo rpm to require RPM lock")
	}
	if needsRPMLock("sudo", []string{"journalctl"}) {
		t.Error("expected sudo journalctl not to require RPM lock")
	}
}
