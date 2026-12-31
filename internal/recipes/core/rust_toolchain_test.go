package core

import "testing"

func TestResolveCrateLatest(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "stable and prerelease prefers stable",
			body: `{"crate":{"max_stable_version":"2.13.1","max_version":"3.0.0-alpha.7"}}`,
			want: "2.13.1",
		},
		{
			name: "prerelease only falls back to max_version",
			body: `{"crate":{"max_stable_version":null,"max_version":"0.1.0-alpha.1"}}`,
			want: "0.1.0-alpha.1",
		},
		{
			name: "invalid json returns empty",
			body: `{not-json`,
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveCrateLatest([]byte(tc.body))
			if got != tc.want {
				t.Fatalf("resolveCrateLatest() = %q, want %q", got, tc.want)
			}
		})
	}
}
