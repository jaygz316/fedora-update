package ui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{45 * time.Second, "45s"},
		{60 * time.Second, "1m 0s"},
		{125 * time.Second, "2m 5s"},
		{-2 * time.Second, "0s"},
	}
	for _, tc := range tests {
		if got := FormatDuration(tc.d); got != tc.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestLoggerStepsAndOk(t *testing.T) {
	var termBuf, logBuf bytes.Buffer
	l := NewLogger(&termBuf, &logBuf)
	l.SetTotalSteps(3)

	l.Step("First")
	l.Ok("done")
	l.SkipStep("Second", "not installed")
	l.Step("Third")
	l.SetStepStart(time.Now().Add(-5 * time.Second))
	l.Ok("slow done")

	out := termBuf.String()
	if out != logBuf.String() {
		t.Fatalf("term and log output differ:\nterm=%q\nlog=%q", out, logBuf.String())
	}
	for _, want := range []string{
		"[+] [1/3] First...",
		"[OK] done",
		"[-] [2/3] Second (not installed, skipping)",
		"[+] [3/3] Third...",
		"(took 5s)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestInitLogFileRotation(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 12; i++ {
		name := filepath.Join(dir, "update_20260101_0000"+string(rune('0'+i/10))+string(rune('0'+i%10))+".log")
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, path, err := InitLogFileIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected log file %s: %v", path, err)
	}
	target, err := os.Readlink(filepath.Join(dir, "last-update.log"))
	if err != nil || target != path {
		t.Fatalf("last-update.log symlink = %q (err=%v), want %q", target, err, path)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "update_") && strings.HasSuffix(e.Name(), ".log") {
			count++
		}
	}
	if count != keepLogFiles {
		t.Fatalf("got %d rotated log files, want %d", count, keepLogFiles)
	}
}

func TestLoggerProgressHookOnly(t *testing.T) {
	var termBuf, logBuf bytes.Buffer
	l := NewLogger(&termBuf, &logBuf)

	var gotKind LogEventKind
	var gotMsg string
	called := false
	l.SetHook(func(kind LogEventKind, msg string) {
		called = true
		gotKind = kind
		gotMsg = msg
	})

	l.Progress("Downloading [1/10] foo")

	if !called {
		t.Fatal("expected Progress to invoke LogHook")
	}
	if gotKind != LogProgress || gotMsg != "Downloading [1/10] foo" {
		t.Fatalf("hook got (%v, %q), want (%v, %q)", gotKind, gotMsg, LogProgress, "Downloading [1/10] foo")
	}
	if termBuf.Len() != 0 || logBuf.Len() != 0 {
		t.Fatalf("expected no terminal/log output, got term=%q log=%q", termBuf.String(), logBuf.String())
	}
}
