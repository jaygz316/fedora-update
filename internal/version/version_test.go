package version

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestInfoFormatting(t *testing.T) {
	tests := []struct {
		name      string
		info      Info
		wantShort string
		wantLong  string
	}{
		{
			name:      "full clean release",
			info:      Info{BuildNum: "42", Commit: "ff940bb", Date: "2026-12-25"},
			wantShort: "v2.42 (ff940bb)",
			wantLong:  "fedora-update v2.42 (ff940bb, 2026-12-25)",
		},
		{
			name:      "dirty tree",
			info:      Info{BuildNum: "42", Commit: "ff940bb", Date: "2026-12-25", Modified: true},
			wantShort: "v2.42 (ff940bb+dirty)",
			wantLong:  "fedora-update v2.42 (ff940bb+dirty, 2026-12-25)",
		},
		{
			name:      "plain go build without build num",
			info:      Info{Commit: "ff940bb", Date: "2026-12-25"},
			wantShort: "v2 (ff940bb)",
			wantLong:  "fedora-update v2 (ff940bb, 2026-12-25)",
		},
		{
			name:      "no metadata dev build",
			info:      Info{},
			wantShort: "v2-dev",
			wantLong:  "fedora-update v2-dev",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.info.Short(); got != tc.wantShort {
				t.Fatalf("Short() = %q, want %q", got, tc.wantShort)
			}
			if got := tc.info.Long(); got != tc.wantLong {
				t.Fatalf("Long() = %q, want %q", got, tc.wantLong)
			}
		})
	}
}

func TestCurrentReadsBuildInfoAndLDFlags(t *testing.T) {
	prevRead := readBuildInfoFn
	prevBuildNum, prevCommit, prevDate := BuildNum, Commit, BuildDate
	t.Cleanup(func() {
		readBuildInfoFn = prevRead
		BuildNum, Commit, BuildDate = prevBuildNum, prevCommit, prevDate
	})

	BuildNum = "41"
	Commit = ""
	BuildDate = ""
	readBuildInfoFn = func() (*debug.BuildInfo, bool) {
		return &debug.BuildInfo{
			Settings: []debug.BuildSetting{
				{Key: "vcs.revision", Value: "ff940bb84477cb8596051ec3d0bc281192dd00ec"},
				{Key: "vcs.time", Value: "2026-12-25T16:47:18Z"},
				{Key: "vcs.modified", Value: "false"},
			},
		}, true
	}

	got := Current()
	if got.Short() != "v2.41 (ff940bb)" {
		t.Fatalf("Short() = %q, want %q", got.Short(), "v2.41 (ff940bb)")
	}
	if got.Long() != "fedora-update v2.41 (ff940bb, 2026-12-25)" {
		t.Fatalf("Long() = %q, want %q", got.Long(), "fedora-update v2.41 (ff940bb, 2026-12-25)")
	}
}

func TestLDFlags(t *testing.T) {
	flags := LDFlags("42", "abc1234", "2026-12-25")
	for _, want := range []string{
		"-s -w",
		"internal/version.BuildNum=42",
		"internal/version.Commit=abc1234",
		"internal/version.BuildDate=2026-12-25",
	} {
		if !strings.Contains(flags, want) {
			t.Fatalf("LDFlags() = %q, missing %q", flags, want)
		}
	}
}
