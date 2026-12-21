package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsTransientNetworkOutput(t *testing.T) {
	positive := []string{
		"Error resolving “api.github.com”: Temporary failure in name resolution",
		"curl: (6) Could not resolve host: example.com",
		"dial tcp: i/o timeout: Connection timed out",
		"read: connection reset by peer",
		"net/http: TLS handshake timeout",
		"connect: network is unreachable",
	}
	for _, s := range positive {
		if !isTransientNetworkOutput(s) {
			t.Errorf("expected transient=true for %q", s)
		}
	}

	negative := []string{
		"",
		"Summary: 0 updated, 2 skipped, 0 failed",
		"permission denied",
		"invalid checksum",
	}
	for _, s := range negative {
		if isTransientNetworkOutput(s) {
			t.Errorf("expected transient=false for %q", s)
		}
	}
}

func TestParsePyPIVersion(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"valid", `{"info":{"version":" 26.3.1 "}}`, "26.3.1"},
		{"empty info", `{"info":{}}`, ""},
		{"empty body", ``, ""},
		{"invalid json", `{not-json`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parsePyPIVersion([]byte(tc.body)); got != tc.want {
				t.Fatalf("parsePyPIVersion() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReadNpmrcPrefix(t *testing.T) {
	home := t.TempDir()
	if got := readNpmrcPrefix(home); got != "" {
		t.Fatalf("expected empty prefix when .npmrc missing, got %q", got)
	}

	npmrc := "# comment\n; another comment\nprefix=~/.npm-global\n"
	if err := os.WriteFile(filepath.Join(home, ".npmrc"), []byte(npmrc), 0o600); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".npm-global")
	if got := readNpmrcPrefix(home); got != want {
		t.Fatalf("readNpmrcPrefix() = %q, want %q", got, want)
	}

	if err := os.WriteFile(filepath.Join(home, ".npmrc"), []byte("prefix=/usr\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readNpmrcPrefix(home); got != "/usr" {
		t.Fatalf("readNpmrcPrefix(/usr) = %q, want /usr", got)
	}
}
