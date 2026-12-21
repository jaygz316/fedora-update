package restart

import "testing"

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
