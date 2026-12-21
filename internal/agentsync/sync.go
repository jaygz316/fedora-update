// Package agentsync synchronizes shared AI agent skills, rules, subagents, MCP configs, and systemd watcher.
package agentsync

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var reUnslopFrontmatter = regexp.MustCompile(`(?s)^---\nname:\s*unslop\ndescription:.*?\n(?:disable-model-invocation:.*?\n)?---`)

// Paths bundles root configuration directories relative to a home directory.
type Paths struct {
	Home            string
	AgentsDir       string
	ClaudeDir       string
	GeminiDir       string
	GeminiConfigDir string
}

// NewPaths constructs Paths for home.
func NewPaths(home string) Paths {
	g := filepath.Join(home, ".gemini")
	return Paths{
		Home:            home,
		AgentsDir:       filepath.Join(home, ".agents"),
		ClaudeDir:       filepath.Join(home, ".claude"),
		GeminiDir:       g,
		GeminiConfigDir: filepath.Join(g, "config"),
	}
}

// Run executes conflict cleanup, skill sync, rules/agents symlinks, MCP sync, and optional watcher install.
func Run(ctx context.Context, home, exePath string, installWatcher bool) error {
	p := NewPaths(home)
	CleanSyncConflicts(p)
	SyncSkills(p)
	SyncRulesAndAgents(p)
	SyncMCP(p)
	if installWatcher {
		InstallSystemdWatcher(ctx, p, exePath)
	}
	return nil
}

var skipConflictWalkDirs = map[string]bool{
	".git":                        true,
	"node_modules":                true,
	"__pycache__":                 true,
	".stversions":                 true,
	".stfolder":                   true,
	"antigravity-browser-profile": true,
	"antigravity-backup":          true,
	"antigravity-ide":             true,
	"antigravity-acp":             true,
	"cache":                       true,
	"backups":                     true,
	"backup-conversations":        true,
	"file-history":                true,
	"paste-cache":                 true,
	"shell-snapshots":             true,
	"session-env":                 true,
	"debug":                       true,
	"telemetry":                   true,
	"code_tracker":                true,
	"sidecar_data":                true,
	"implicit":                    true,
	"plugin_data":                 true,
	"builtin":                     true,
	"worktrees":                   true,
	"crashes":                     true,
	"daemon":                      true,
	"presence":                    true,
	".system_generated":           true,
	"tmp":                         true,
}

// CleanSyncConflicts deletes Syncthing .sync-conflict- files under ~/.agents, ~/.claude, and ~/.gemini.
func CleanSyncConflicts(p Paths) {
	for _, root := range []string{p.AgentsDir, p.ClaudeDir, p.GeminiDir} {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && path != root && skipConflictWalkDirs[d.Name()] {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.Contains(d.Name(), ".sync-conflict-") {
				_ = os.Remove(path)
			}
			return nil
		})
	}
}

// SyncSkills promotes newer skill directories into ~/.agents/skills and symlinks them back to all targets.
func SyncSkills(p Paths) {
	canonical := filepath.Join(p.AgentsDir, "skills")
	_ = os.MkdirAll(canonical, 0o755)
	targetDirs := []string{
		filepath.Join(p.GeminiConfigDir, "skills"),
		filepath.Join(p.GeminiDir, "skills"),
		filepath.Join(p.GeminiDir, "antigravity", "skills"),
		filepath.Join(p.ClaudeDir, "skills"),
	}

	for _, srcRoot := range targetDirs {
		fi, err := os.Lstat(srcRoot)
		if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			continue
		}
		entries, err := os.ReadDir(srcRoot)
		if err != nil {
			continue
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || name == "synced" {
				continue
			}
			srcPath := filepath.Join(srcRoot, name)
			sfi, err := os.Lstat(srcPath)
			if err != nil || sfi.Mode()&os.ModeSymlink != 0 || !sfi.IsDir() {
				continue
			}
			dstPath := filepath.Join(canonical, name)
			srcMD := filepath.Join(srcPath, "SKILL.md")
			dstMD := filepath.Join(dstPath, "SKILL.md")
			if _, err := os.Lstat(dstPath); os.IsNotExist(err) {
				_ = copyTree(srcPath, dstPath)
			} else if name != "unslop" {
				si, sErr := os.Stat(srcMD)
				di, dErr := os.Stat(dstMD)
				if sErr == nil && dErr == nil && si.ModTime().After(di.ModTime()) {
					_ = os.RemoveAll(dstPath)
					_ = copyTree(srcPath, dstPath)
				}
			}
		}
	}

	patchUnslopFrontmatter(canonical)

	entries, err := os.ReadDir(canonical)
	if err != nil {
		return
	}
	var skills []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		fi, serr := os.Stat(filepath.Join(canonical, name))
		if serr == nil && fi.IsDir() {
			skills = append(skills, name)
		}
	}
	sort.Strings(skills)

	for _, tdir := range targetDirs {
		_ = os.MkdirAll(tdir, 0o755)
		for _, s := range skills {
			_ = ensureRelativeSymlink(filepath.Join(tdir, s), filepath.Join(canonical, s))
		}
	}
}

func patchUnslopFrontmatter(canonicalSkills string) {
	md := filepath.Join(canonicalSkills, "unslop", "SKILL.md")
	b, err := os.ReadFile(md)
	if err != nil {
		return
	}
	content := string(b)
	replacement := "---\nname: unslop\ndescription: Cut AI tells from any writing. Must always apply.\n---"
	loc := reUnslopFrontmatter.FindStringIndex(content)
	if loc == nil {
		return
	}
	updated := content[:loc[0]] + replacement + content[loc[1]:]
	if updated != content {
		_ = os.WriteFile(md, []byte(updated), 0o644)
	}
}

// SyncRulesAndAgents links rules, agents, AGENTS.md, and writes ~/.claude/CLAUDE.md imports.
func SyncRulesAndAgents(p Paths) {
	rulesDir := filepath.Join(p.AgentsDir, "rules")
	agentsSubDir := filepath.Join(p.AgentsDir, "agents")
	agentsMD := filepath.Join(p.AgentsDir, "AGENTS.md")
	_ = os.MkdirAll(rulesDir, 0o755)
	_ = os.MkdirAll(agentsSubDir, 0o755)

	scriptsLink := filepath.Join(agentsSubDir, "scripts")
	scriptsTarget := filepath.Join(p.Home, "Documents", "cases", ".gemini", "agents", "scripts")
	if fi, err := os.Lstat(scriptsLink); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		_ = ensureRelativeSymlink(scriptsLink, scriptsTarget)
	}

	if fi, err := os.Stat(agentsMD); err == nil && !fi.IsDir() {
		_ = ensureRelativeSymlink(filepath.Join(p.GeminiDir, "GEMINI.md"), agentsMD)
		_ = ensureRelativeSymlink(filepath.Join(p.GeminiConfigDir, "AGENTS.md"), agentsMD)
		_ = ensureRelativeSymlink(filepath.Join(p.ClaudeDir, "AGENTS.md"), agentsMD)
	}

	_ = ensureRelativeSymlink(filepath.Join(p.GeminiConfigDir, "rules"), rulesDir)
	_ = ensureRelativeSymlink(filepath.Join(p.ClaudeDir, "rules"), rulesDir)
	_ = ensureRelativeSymlink(filepath.Join(p.GeminiConfigDir, "agents"), agentsSubDir)
	_ = ensureRelativeSymlink(filepath.Join(p.ClaudeDir, "agents"), agentsSubDir)

	claudeMD := filepath.Join(p.ClaudeDir, "CLAUDE.md")
	desired := "@AGENTS.md\n@rules/homelab_topology_and_power_safety.md\n@rules/typesafe_efficiency.md\n"
	_, _ = writeIfChanged(claudeMD, desired)
}

func writeIfChanged(path, content string) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() {
		if existing, rerr := os.ReadFile(path); rerr == nil && string(existing) == content {
			return false, nil
		}
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func ensureRelativeSymlink(linkPath, targetAbs string) error {
	parent := filepath.Dir(linkPath)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	rel, err := filepath.Rel(parent, targetAbs)
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(linkPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			if cur, rerr := os.Readlink(linkPath); rerr == nil && cur == rel {
				return nil
			}
			_ = os.Remove(linkPath)
		} else if fi.IsDir() {
			_ = os.RemoveAll(linkPath)
		} else {
			_ = os.Remove(linkPath)
		}
	}
	return os.Symlink(rel, linkPath)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		fi, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return os.Symlink(linkTarget, target)
		}
		if d.IsDir() {
			return os.MkdirAll(target, fi.Mode().Perm())
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, fi.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			return err
		}
		return out.Close()
	})
}
