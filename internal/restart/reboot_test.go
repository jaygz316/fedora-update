package restart

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseFwupdRebootPending(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{"empty", `{"Devices":[]}`, false},
		{"clean", `{"Devices":[{"UpdateState":2}]}`, false},
		{"pending state 1", `{"Devices":[{"UpdateState":2},{"UpdateState":1}]}`, true},
		{"needs reboot state 4", `{"Devices":[{"UpdateState":4}]}`, true},
		{"invalid json", `not-json`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseFwupdRebootPending([]byte(tc.raw)); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIsYesKey(t *testing.T) {
	for _, tc := range []struct {
		b    byte
		want bool
	}{
		{'y', true},
		{'Y', true},
		{'n', false},
		{'N', false},
		{'\r', false},
		{'\n', false},
		{27, false},
		{3, false},
	} {
		if got := isYesKey(tc.b); got != tc.want {
			t.Fatalf("isYesKey(%q) = %v, want %v", tc.b, got, tc.want)
		}
	}
}

func TestCheckRebootRequiredCached(t *testing.T) {
	tests := []struct {
		name    string
		rc      int
		fw      bool
		wantReq bool
		wantSub string
	}{
		{"none needed", 0, false, false, ""},
		{"kernel only", 1, false, true, "kernel or core libraries"},
		{"firmware only", 0, true, true, "staged firmware"},
		{"both", 1, true, true, "firmware"},
		{"unknown rc without check", -1, false, false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, reason, rc := CheckRebootRequired(context.Background(), nil, tc.rc, tc.fw, false)
			if req != tc.wantReq {
				t.Fatalf("required = %v, want %v (reason=%q)", req, tc.wantReq, reason)
			}
			if rc != tc.rc {
				t.Fatalf("rc = %d, want %d", rc, tc.rc)
			}
			if tc.wantSub != "" && !strings.Contains(reason, tc.wantSub) {
				t.Fatalf("reason = %q, want substring %q", reason, tc.wantSub)
			}
		})
	}
}

func TestClassifyCloseKey(t *testing.T) {
	for _, tc := range []struct {
		b          byte
		wantChoice closeChoice
		wantOK     bool
	}{
		{'\r', closeChoiceClose, true},
		{'\n', closeChoiceClose, true},
		{'q', closeChoiceStay, true},
		{'Q', closeChoiceStay, true},
		{27, closeChoiceStay, true},
		{3, closeChoiceStay, true},
		{4, closeChoiceStay, true},
		{'a', closeChoiceStay, false},
		{' ', closeChoiceStay, false},
	} {
		gotChoice, gotOK := classifyCloseKey(tc.b)
		if gotChoice != tc.wantChoice || gotOK != tc.wantOK {
			t.Fatalf("classifyCloseKey(%q) = (%v, %v), want (%v, %v)", tc.b, gotChoice, gotOK, tc.wantChoice, tc.wantOK)
		}
	}
}

func TestWaitForCloseChoice(t *testing.T) {
	if got := waitForCloseChoice(context.Background(), strings.NewReader("abc \r")); got != closeChoiceClose {
		t.Fatalf("got %v, want closeChoiceClose on CR", got)
	}
	if got := waitForCloseChoice(context.Background(), strings.NewReader("xyz\n")); got != closeChoiceClose {
		t.Fatalf("got %v, want closeChoiceClose on LF", got)
	}
	if got := waitForCloseChoice(context.Background(), strings.NewReader("q")); got != closeChoiceStay {
		t.Fatalf("got %v, want closeChoiceStay on q", got)
	}
	if got := waitForCloseChoice(context.Background(), strings.NewReader("")); got != closeChoiceStay {
		t.Fatalf("got %v, want closeChoiceStay on EOF", got)
	}
	if got := waitForCloseChoice(context.Background(), strings.NewReader(string(byte(27)))); got != closeChoiceStay {
		t.Fatalf("got %v, want closeChoiceStay on Esc", got)
	}
	if got := waitForCloseChoice(context.Background(), strings.NewReader("abc")); got != closeChoiceStay {
		t.Fatalf("got %v, want closeChoiceStay on EOF without key", got)
	}

	pr, pw := io.Pipe()
	defer func() { _ = pr.Close() }()
	defer func() { _ = pw.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := waitForCloseChoice(ctx, pr); got != closeChoiceStay {
		t.Fatalf("got %v, want closeChoiceStay on canceled context", got)
	}
}

func TestIsShellComm(t *testing.T) {
	for _, comm := range []string{"bash", "-bash", "zsh", "fish", "sh"} {
		if !isShellComm(comm) {
			t.Errorf("isShellComm(%q) = false, want true", comm)
		}
	}
	for _, comm := range []string{"konsole", "ghostty", "systemd", "warp-terminal"} {
		if isShellComm(comm) {
			t.Errorf("isShellComm(%q) = true, want false", comm)
		}
	}
}

func writeFakeProc(t *testing.T, root string, pid, ppid int, comm string) {
	t.Helper()
	dir := filepath.Join(root, fmt.Sprintf("%d", pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stat := fmt.Sprintf("%d (%s) S %d 0 0 0 0 0\n", pid, comm, ppid)
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTerminalCloseTargets(t *testing.T) {
	t.Run("bash session leader", func(t *testing.T) {
		root := t.TempDir()
		writeFakeProc(t, root, 100, 1, "konsole")
		writeFakeProc(t, root, 200, 100, "bash")
		writeFakeProc(t, root, 300, 200, "update")
		got := terminalCloseTargets(root, 300, 200, 200)
		if len(got) != 1 || got[0] != 200 {
			t.Fatalf("got %v, want [200]", got)
		}
	})

	t.Run("nested shell inside session", func(t *testing.T) {
		root := t.TempDir()
		writeFakeProc(t, root, 100, 1, "konsole")
		writeFakeProc(t, root, 200, 100, "bash")
		writeFakeProc(t, root, 250, 200, "zsh")
		writeFakeProc(t, root, 300, 250, "update")
		got := terminalCloseTargets(root, 300, 250, 200)
		if len(got) != 2 || got[0] != 250 || got[1] != 200 {
			t.Fatalf("got %v, want [250 200]", got)
		}
	})

	t.Run("direct terminal launch", func(t *testing.T) {
		root := t.TempDir()
		writeFakeProc(t, root, 300, 100, "update")
		if got := terminalCloseTargets(root, 300, 100, 300); len(got) != 0 {
			t.Fatalf("got %v, want nil", got)
		}
	})

	t.Run("non-shell session leader", func(t *testing.T) {
		root := t.TempDir()
		writeFakeProc(t, root, 100, 1, "konsole")
		writeFakeProc(t, root, 300, 100, "update")
		if got := terminalCloseTargets(root, 300, 100, 100); len(got) != 0 {
			t.Fatalf("got %v, want nil", got)
		}
	})
}
