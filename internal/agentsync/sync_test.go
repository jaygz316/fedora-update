package agentsync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncAll(t *testing.T) {
	home := t.TempDir()
	p := NewPaths(home)

	// Create conflict file and skill
	skillDir := filepath.Join(p.ClaudeDir, "skills", "demo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: demo\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	conflict := filepath.Join(p.AgentsDir, "notes.sync-conflict-20260101.md")
	_ = os.MkdirAll(p.AgentsDir, 0o755)
	if err := os.WriteFile(conflict, []byte("dup"), 0o644); err != nil {
		t.Fatal(err)
	}
	unslop := filepath.Join(p.AgentsDir, "skills", "unslop", "SKILL.md")
	_ = os.MkdirAll(filepath.Dir(unslop), 0o755)
	if err := os.WriteFile(unslop, []byte("---\nname: unslop\ndescription: old desc\ndisable-model-invocation: true\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AgentsDir, "AGENTS.md"), []byte("# agents"), 0o644); err != nil {
		t.Fatal(err)
	}

	// MCP configs with extra fields to verify preservation
	agentsMCP := `{"extra":1,"mcpServers":{"srvA":{"command":"node","args":["a.js"]}}}`
	claudeJSON := `{"theme":"dark","mcpServers":{"srvB":{"type":"stdio","command":"go","args":["run"]}}}`
	if err := os.WriteFile(filepath.Join(p.AgentsDir, "mcp_config.json"), []byte(agentsMCP), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(claudeJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	CleanSyncConflicts(p)
	if _, err := os.Stat(conflict); !os.IsNotExist(err) {
		t.Error("expected conflict file to be removed")
	}

	SyncSkills(p)
	if _, err := os.Stat(filepath.Join(p.AgentsDir, "skills", "demo-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected demo-skill promoted to ~/.agents/skills: %v", err)
	}
	if fi, err := os.Lstat(filepath.Join(p.GeminiConfigDir, "skills", "demo-skill")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink in gemini config skills: err=%v", err)
	}
	ub, _ := os.ReadFile(unslop)
	if !strings.Contains(string(ub), "Cut AI tells from any writing. Must always apply.") || strings.Contains(string(ub), "disable-model-invocation") {
		t.Fatalf("unexpected unslop frontmatter: %s", string(ub))
	}

	SyncRulesAndAgents(p)
	if _, err := os.ReadFile(filepath.Join(p.ClaudeDir, "CLAUDE.md")); err != nil {
		t.Fatalf("expected CLAUDE.md written: %v", err)
	}

	SyncMCP(p)
	am, err := readJSONMap(filepath.Join(p.AgentsDir, "mcp_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if am["extra"] != float64(1) {
		t.Errorf("lost unknown field extra: %+v", am)
	}
	if _, ok := am["mcpServers"].(map[string]any)["srvB"]; !ok {
		t.Errorf("expected srvB reverse-synced to agents mcp_config.json: %+v", am)
	}
	cjBytes, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	var cj map[string]any
	_ = json.Unmarshal(cjBytes, &cj)
	if cj["theme"] != "dark" {
		t.Errorf("lost unknown field theme: %+v", cj)
	}
	if _, ok := cj["mcpServers"].(map[string]any)["srvA"]; !ok {
		t.Errorf("expected srvA forward-synced to .claude.json: %+v", cj)
	}
}

func TestCleanSyncConflictsSkipsHeavyDirs(t *testing.T) {
	home := t.TempDir()
	p := NewPaths(home)

	keep := []string{
		filepath.Join(p.GeminiDir, ".stversions", "a.sync-conflict-1.md"),
		filepath.Join(p.AgentsDir, "node_modules", "pkg", "b.sync-conflict-2.js"),
		filepath.Join(p.ClaudeDir, "cache", "c.sync-conflict-3.json"),
	}
	remove := []string{
		filepath.Join(p.AgentsDir, "d.sync-conflict-4.md"),
		filepath.Join(p.ClaudeDir, "skills", "e.sync-conflict-5.md"),
	}
	for _, f := range append(append([]string(nil), keep...), remove...) {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	CleanSyncConflicts(p)

	for _, f := range keep {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("expected %s to be preserved (skipped dir), err=%v", f, err)
		}
	}
	for _, f := range remove {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("expected %s to be removed", f)
		}
	}
}
