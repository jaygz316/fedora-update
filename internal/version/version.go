// Package version exposes the build version number and embedded VCS metadata for fedora-update.
package version

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// Major is the major release prefix for the Go rewrite of fedora-update.
const Major = "2"

// Build-time variables injected via -ldflags "-X github.com/jaygz316/fedora-update/internal/version.<Var>=...".
var (
	BuildNum  = "" // Monotonic git commit count (git rev-list --count HEAD)
	Commit    = "" // Optional fallback short/full commit SHA when VCS stamping is absent
	BuildDate = "" // Optional fallback commit/build date (YYYY-MM-DD)
)

var readBuildInfoFn = debug.ReadBuildInfo

// Info describes the compiled binary's version metadata.
type Info struct {
	BuildNum string
	Commit   string
	FullSHA  string
	Date     string
	Modified bool
}

// Current resolves version metadata from ldflags and Go's embedded VCS build info.
func Current() Info {
	info := Info{
		BuildNum: strings.TrimSpace(BuildNum),
		Date:     strings.TrimSpace(BuildDate),
	}

	if bi, ok := readBuildInfoFn(); ok && bi != nil {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				rev := strings.TrimSpace(s.Value)
				if rev != "" {
					info.FullSHA = rev
					info.Commit = shortSHA(rev)
				}
			case "vcs.time":
				if info.Date == "" && len(s.Value) >= 10 {
					info.Date = s.Value[:10]
				}
			case "vcs.modified":
				info.Modified = s.Value == "true"
			}
		}
	}

	if info.Commit == "" {
		c := strings.TrimSpace(Commit)
		if c != "" {
			info.FullSHA = c
			info.Commit = shortSHA(c)
		}
	}

	return info
}

// Short returns a compact version label suitable for TUI headers and log banners,
// e.g. "v2.42 (abc1234)" or "v2.42 (abc1234+dirty)".
func Short() string {
	return Current().Short()
}

// Long returns a detailed CLI version line for `update --version`,
// e.g. "fedora-update v2.42 (abc1234, 2026-12-25)".
func Long() string {
	return Current().Long()
}

// Short formats Info as a compact version string.
func (i Info) Short() string {
	ver := "v" + Major
	if i.BuildNum != "" {
		ver += "." + i.BuildNum
	}
	if i.Commit == "" {
		if i.BuildNum != "" {
			return ver
		}
		return ver + "-dev"
	}
	sha := i.Commit
	if i.Modified {
		sha += "+dirty"
	}
	return fmt.Sprintf("%s (%s)", ver, sha)
}

// Long formats Info as a full version string including commit date when available.
func (i Info) Long() string {
	ver := "v" + Major
	if i.BuildNum != "" {
		ver += "." + i.BuildNum
	}
	var details []string
	if i.Commit != "" {
		sha := i.Commit
		if i.Modified {
			sha += "+dirty"
		}
		details = append(details, sha)
	}
	if i.Date != "" {
		details = append(details, i.Date)
	}
	if len(details) == 0 {
		if i.BuildNum == "" {
			ver += "-dev"
		}
		return "fedora-update " + ver
	}
	return fmt.Sprintf("fedora-update %s (%s)", ver, strings.Join(details, ", "))
}

// LDFlags builds the -ldflags argument injecting BuildNum (and optional Commit/Date)
// for consistent builds across Makefile and self-update rebuilds.
func LDFlags(buildNum, commit, date string) string {
	parts := []string{"-s", "-w"}
	const pkg = "github.com/jaygz316/fedora-update/internal/version"
	if n := strings.TrimSpace(buildNum); n != "" {
		parts = append(parts, "-X", pkg+".BuildNum="+n)
	}
	if c := strings.TrimSpace(commit); c != "" {
		parts = append(parts, "-X", pkg+".Commit="+c)
	}
	if d := strings.TrimSpace(date); d != "" {
		parts = append(parts, "-X", pkg+".BuildDate="+d)
	}
	return strings.Join(parts, " ")
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
