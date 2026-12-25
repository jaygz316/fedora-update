package restart

import (
	"context"
	"io"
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

func TestIsCloseKey(t *testing.T) {
	for _, tc := range []struct {
		b    byte
		want bool
	}{
		{'\r', true},
		{'\n', true},
		{3, true},
		{4, true},
		{'a', false},
		{' ', false},
		{27, false},
	} {
		if got := isCloseKey(tc.b); got != tc.want {
			t.Fatalf("isCloseKey(%q) = %v, want %v", tc.b, got, tc.want)
		}
	}
}

func TestWaitForEnter(t *testing.T) {
	if !waitForEnter(context.Background(), strings.NewReader("abc \r")) {
		t.Fatal("expected waitForEnter to return true on CR after non-enter bytes")
	}
	if !waitForEnter(context.Background(), strings.NewReader("xyz\n")) {
		t.Fatal("expected waitForEnter to return true on LF after non-enter bytes")
	}
	if waitForEnter(context.Background(), strings.NewReader("abc")) {
		t.Fatal("expected waitForEnter to return false on EOF without close key")
	}

	pr, pw := io.Pipe()
	defer func() { _ = pr.Close() }()
	defer func() { _ = pw.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitForEnter(ctx, pr) {
		t.Fatal("expected waitForEnter to return false on canceled context")
	}
}
