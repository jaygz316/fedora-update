package agentsync

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// InstallSystemdWatcher writes agent-config-sync.{service,path} invoking "<exePath> sync-agents"
// and enables the user path watcher unit.
func InstallSystemdWatcher(ctx context.Context, p Paths, exePath string) {
	if exePath == "" {
		exePath = filepath.Join(p.Home, ".local", "bin", "update")
	}
	systemdDir := filepath.Join(p.Home, ".config", "systemd", "user")
	if err := os.MkdirAll(systemdDir, 0o755); err != nil {
		return
	}

	servicePath := filepath.Join(systemdDir, "agent-config-sync.service")
	pathUnitPath := filepath.Join(systemdDir, "agent-config-sync.path")

	serviceContent := fmt.Sprintf(`[Unit]
Description=Synchronize AI Agent Skills, Rules, Subagents, and MCP Configs
StartLimitIntervalSec=10
StartLimitBurst=5

[Service]
Type=oneshot
ExecStart=%s sync-agents
`, exePath)

	pathContent := `[Unit]
Description=Watch AI Agent Configurations for New Skills and MCPs

[Path]
PathChanged=%h/.agents/skills
PathChanged=%h/.gemini/config/skills
PathChanged=%h/.claude/skills
PathChanged=%h/.agents/mcp_config.json
PathChanged=%h/.claude.json

[Install]
WantedBy=default.target
`

	sChanged, _ := writeIfChanged(servicePath, serviceContent)
	pChanged, _ := writeIfChanged(pathUnitPath, pathContent)

	if sChanged || pChanged {
		_ = exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload").Run()
	} else if exec.CommandContext(ctx, "systemctl", "--user", "is-active", "--quiet", "agent-config-sync.path").Run() == nil {
		return
	}
	_ = exec.CommandContext(ctx, "systemctl", "--user", "enable", "--now", "agent-config-sync.path").Run()
}
