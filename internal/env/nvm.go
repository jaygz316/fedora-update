package env

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type semver struct {
	major int
	minor int
	patch int
	raw   string
}

func parseSemver(s string) (semver, bool) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(s), "v")
	parts := strings.Split(trimmed, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
		return semver{}, false
	}
	return semver{major: maj, minor: min, patch: pat, raw: "v" + trimmed}, true
}

func (a semver) greaterThan(b semver) bool {
	if a.major != b.major {
		return a.major > b.major
	}
	if a.minor != b.minor {
		return a.minor > b.minor
	}
	return a.patch > b.patch
}

// ResolveNVMNodeBin resolves the default nvm Node.js bin directory and version purely in Go,
// without spawning bash or sourcing nvm.sh. Returns ("", "") if nvm or matching Node version is absent.
func ResolveNVMNodeBin(nvmDir string) (binDir, version string) {
	if nvmDir == "" {
		return "", ""
	}
	installed := listNVMVersions(filepath.Join(nvmDir, "versions", "node"))
	if len(installed) == 0 {
		return "", ""
	}

	target := resolveNVMAlias(nvmDir, "default", 8)
	if target == "" {
		return "", ""
	}

	chosen := matchNVMVersion(installed, target)
	if chosen == "" {
		return "", ""
	}
	bin := filepath.Join(nvmDir, "versions", "node", chosen, "bin")
	if info, err := os.Stat(bin); err != nil || !info.IsDir() {
		return "", ""
	}
	return bin, chosen
}

func listNVMVersions(versionsDir string) []semver {
	entries, err := os.ReadDir(versionsDir)
	if err != nil {
		return nil
	}
	var out []semver
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if sv, ok := parseSemver(e.Name()); ok {
			out = append(out, sv)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].greaterThan(out[j])
	})
	return out
}

func resolveNVMAlias(nvmDir, name string, maxDepth int) string {
	cur := strings.TrimSpace(name)
	for depth := 0; depth < maxDepth && cur != ""; depth++ {
		if cur == "system" {
			return ""
		}
		if cur == "node" || cur == "stable" {
			return "node"
		}
		// Exact semver or numeric prefix does not need an alias file lookup unless one exists.
		aliasPath := filepath.Join(nvmDir, "alias", filepath.FromSlash(cur))
		data, err := os.ReadFile(aliasPath)
		if err != nil {
			if cur == "lts/*" {
				return latestLTSAlias(nvmDir)
			}
			return cur
		}
		next := strings.TrimSpace(string(data))
		if next == "" || next == cur {
			return cur
		}
		cur = next
	}
	return cur
}

func latestLTSAlias(nvmDir string) string {
	ltsDir := filepath.Join(nvmDir, "alias", "lts")
	entries, err := os.ReadDir(ltsDir)
	if err != nil {
		return ""
	}
	var best semver
	found := false
	for _, e := range entries {
		if e.IsDir() || e.Name() == "*" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(ltsDir, e.Name()))
		if err != nil {
			continue
		}
		val := strings.TrimSpace(string(data))
		if sv, ok := parseSemver(val); ok {
			if !found || sv.greaterThan(best) {
				best = sv
				found = true
			}
		}
	}
	if !found {
		return ""
	}
	return best.raw
}

func matchNVMVersion(installed []semver, target string) string {
	if target == "node" || target == "stable" {
		return installed[0].raw
	}
	norm := strings.TrimPrefix(strings.TrimSpace(target), "v")
	if norm == "" {
		return ""
	}
	if sv, ok := parseSemver(norm); ok {
		for _, cand := range installed {
			if cand.raw == sv.raw {
				return cand.raw
			}
		}
		return ""
	}

	// Prefix match on major ("22") or major.minor ("22.14").
	prefix := "v" + norm + "."
	for _, cand := range installed {
		if strings.HasPrefix(cand.raw, prefix) {
			return cand.raw
		}
	}
	return ""
}
