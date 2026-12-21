package restart

import (
	"context"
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
