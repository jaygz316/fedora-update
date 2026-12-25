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

func TestStreamLinesCarriageReturn(t *testing.T) {
	var termBuf, logBuf bytes.Buffer
	r := &Runner{Log: ui.NewLogger(&termBuf, &logBuf)}

	var lines []string
	rc, err := r.StreamLines(context.Background(), "bash", []string{"-c", `printf 'prog 10%%\rprog 50%%\r\nline after\nfinal\r'`}, nil, func(line string) {
		lines = append(lines, line)
	})
	if err != nil || rc != 0 {
		t.Fatalf("got rc=%d err=%v, want rc=0 nil err", rc, err)
	}
	want := []string{"prog 10%", "prog 50%", "line after", "final"}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines %q, want %d lines %q", len(lines), lines, len(want), want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Fatalf("line[%d] = %q, want %q (all=%q)", i, lines[i], want[i], lines)
		}
	}

	// Verify splitCRLFOrCR handles a \r\n sequence split across two reads without emitting an empty token.
	split := splitCRLFOrCR()
	adv, tok, serr := split([]byte("alpha\r"), false)
	if serr != nil || adv != 6 || string(tok) != "alpha" {
		t.Fatalf("chunk 1 got adv=%d tok=%q err=%v", adv, tok, serr)
	}
	adv, tok, serr = split([]byte("\nbeta"), false)
	if serr != nil || adv != 1 || tok != nil {
		t.Fatalf("chunk 2 (leading LF) got adv=%d tok=%q err=%v, want adv=1 tok=nil", adv, tok, serr)
	}
	adv, tok, serr = split([]byte("beta"), true)
	if serr != nil || adv != 4 || string(tok) != "beta" {
		t.Fatalf("chunk 3 got adv=%d tok=%q err=%v", adv, tok, serr)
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
