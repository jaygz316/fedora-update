package agentsync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// SyncMCP links ~/.gemini/config/mcp_config.json to ~/.agents/mcp_config.json and
// bidirectionally merges MCP servers with ~/.claude.json while preserving unknown fields.
func SyncMCP(p Paths) {
	agentsMCPPath := filepath.Join(p.AgentsDir, "mcp_config.json")
	geminiMCPPath := filepath.Join(p.GeminiConfigDir, "mcp_config.json")
	if fi, err := os.Stat(agentsMCPPath); err != nil || fi.IsDir() {
		return
	}
	_ = ensureRelativeSymlink(geminiMCPPath, agentsMCPPath)

	agentsData, err := readJSONMap(agentsMCPPath)
	if err != nil {
		return
	}
	mergedMCP := ensureMapField(agentsData, "mcpServers")

	claudeJSONPath := filepath.Join(p.Home, ".claude.json")
	if fi, err := os.Stat(claudeJSONPath); err != nil || fi.IsDir() {
		return
	}
	cdata, err := readJSONMap(claudeJSONPath)
	if err != nil {
		return
	}
	cservers := ensureMapField(cdata, "mcpServers")

	agentsChanged := false
	claudeChanged := false

	// 1. Reverse sync: newly added stdio or Streamable HTTP servers from ~/.claude.json -> ~/.agents/mcp_config.json
	for name, raw := range cservers {
		if _, exists := mergedMCP[name]; exists {
			continue
		}
		ccfg, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ctype, _ := ccfg["type"].(string)
		if cmd, hasCmd := ccfg["command"]; hasCmd {
			args := ccfg["args"]
			if args == nil {
				args = []any{}
			}
			entry := map[string]any{"command": cmd, "args": args}
			if env, ok := ccfg["env"]; ok && !isEmptyValue(env) {
				entry["env"] = env
			}
			mergedMCP[name] = entry
			agentsChanged = true
		} else if ctype == "http" {
			if url, ok := ccfg["url"].(string); ok && !strings.HasSuffix(url, "/sse") {
				entry := map[string]any{"serverUrl": url}
				if hdr, ok := ccfg["headers"]; ok && !isEmptyValue(hdr) {
					entry["headers"] = hdr
				}
				mergedMCP[name] = entry
				agentsChanged = true
			}
		}
	}

	// 2. Forward sync: propagate active servers from ~/.agents/mcp_config.json -> ~/.claude.json
	for name, raw := range mergedMCP {
		cfg, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if disabled, _ := cfg["disabled"].(bool); disabled {
			continue
		}
		existing, _ := cservers[name].(map[string]any)
		if cmd, hasCmd := cfg["command"]; hasCmd {
			args := cfg["args"]
			if args == nil {
				args = []any{}
			}
			entry := map[string]any{"type": "stdio", "command": cmd, "args": args}
			if env, ok := cfg["env"]; ok {
				entry["env"] = env
			} else if existing != nil {
				if env, ok := existing["env"]; ok {
					entry["env"] = env
				}
			}
			if !reflect.DeepEqual(existing, entry) {
				cservers[name] = entry
				claudeChanged = true
			}
		} else {
			remoteURL, _ := cfg["serverUrl"].(string)
			if remoteURL == "" {
				remoteURL, _ = cfg["url"].(string)
			}
			if remoteURL == "" {
				continue
			}
			var existingURL string
			if existing != nil {
				existingURL, _ = existing["url"].(string)
			}
			targetURL := existingURL
			if targetURL == "" {
				targetURL = remoteURL
			}
			entry := map[string]any{"type": "http", "url": targetURL}
			if hdr, ok := cfg["headers"]; ok {
				entry["headers"] = hdr
			}
			if !reflect.DeepEqual(existing, entry) {
				cservers[name] = entry
				claudeChanged = true
			}
		}
	}

	if agentsChanged {
		if b, err := json.MarshalIndent(agentsData, "", "  "); err == nil {
			_, _ = writeIfChanged(agentsMCPPath, string(b)+"\n")
		}
	}
	if claudeChanged {
		if b, err := json.MarshalIndent(cdata, "", "  "); err == nil {
			_, _ = writeIfChanged(claudeJSONPath, string(b)+"\n")
		}
	}
}

func readJSONMap(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = make(map[string]any)
	}
	return m, nil
}

func ensureMapField(root map[string]any, key string) map[string]any {
	if existing, ok := root[key].(map[string]any); ok {
		return existing
	}
	m := make(map[string]any)
	root[key] = m
	return m
}

func isEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case map[string]any:
		return len(x) == 0
	case []any:
		return len(x) == 0
	case string:
		return x == ""
	default:
		return false
	}
}
