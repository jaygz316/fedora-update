package env

import (
	"os"
	"path/filepath"
	"testing"
)

func mkNVMVersion(t *testing.T, nvmDir, ver string) {
	t.Helper()
	bin := filepath.Join(nvmDir, "versions", "node", ver, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeAlias(t *testing.T, nvmDir, rel, content string) {
	t.Helper()
	p := filepath.Join(nvmDir, "alias", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolveNVMNodeBin(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(t *testing.T, dir string)
		wantVer  string
		wantJoin string
	}{
		{
			name:    "missing nvm dir",
			setup:   func(t *testing.T, dir string) {},
			wantVer: "",
		},
		{
			name: "default -> lts/* -> lts/jod -> v22.14.0",
			setup: func(t *testing.T, dir string) {
				mkNVMVersion(t, dir, "v20.11.0")
				mkNVMVersion(t, dir, "v22.12.0")
				mkNVMVersion(t, dir, "v22.14.0")
				writeAlias(t, dir, "default", "lts/*")
				writeAlias(t, dir, "lts/*", "lts/jod")
				writeAlias(t, dir, "lts/jod", "v22.14.0")
			},
			wantVer:  "v22.14.0",
			wantJoin: "versions/node/v22.14.0/bin",
		},
		{
			name: "default major prefix without leading v",
			setup: func(t *testing.T, dir string) {
				mkNVMVersion(t, dir, "v20.9.0")
				mkNVMVersion(t, dir, "v22.1.0")
				mkNVMVersion(t, dir, "v22.15.1")
				mkNVMVersion(t, dir, "v23.0.0")
				writeAlias(t, dir, "default", "22")
			},
			wantVer:  "v22.15.1",
			wantJoin: "versions/node/v22.15.1/bin",
		},
		{
			name: "default node selects highest semver",
			setup: func(t *testing.T, dir string) {
				mkNVMVersion(t, dir, "v20.9.0")
				mkNVMVersion(t, dir, "v22.10.0")
				mkNVMVersion(t, dir, "v22.2.0")
				writeAlias(t, dir, "default", "node")
			},
			wantVer:  "v22.10.0",
			wantJoin: "versions/node/v22.10.0/bin",
		},
		{
			name: "alias cycle terminates safely",
			setup: func(t *testing.T, dir string) {
				mkNVMVersion(t, dir, "v22.14.0")
				writeAlias(t, dir, "default", "loopA")
				writeAlias(t, dir, "loopA", "loopB")
				writeAlias(t, dir, "loopB", "loopA")
			},
			wantVer: "",
		},
		{
			name: "exact version without alias file",
			setup: func(t *testing.T, dir string) {
				mkNVMVersion(t, dir, "v22.14.0")
				writeAlias(t, dir, "default", "v22.14.0")
			},
			wantVer:  "v22.14.0",
			wantJoin: "versions/node/v22.14.0/bin",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tc.setup(t, dir)
			gotBin, gotVer := ResolveNVMNodeBin(dir)
			if gotVer != tc.wantVer {
				t.Fatalf("version = %q, want %q", gotVer, tc.wantVer)
			}
			if tc.wantVer == "" {
				if gotBin != "" {
					t.Fatalf("bin = %q, want empty", gotBin)
				}
				return
			}
			wantBin := filepath.Join(dir, filepath.FromSlash(tc.wantJoin))
			if gotBin != wantBin {
				t.Fatalf("bin = %q, want %q", gotBin, wantBin)
			}
		})
	}
}
