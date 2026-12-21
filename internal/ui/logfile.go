package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const keepLogFiles = 10

// InitLogFile creates a timestamped log file under ${XDG_STATE_HOME:-~/.local/state}/update,
// updates the last-update.log symlink, and rotates old logs keeping the newest 10.
func InitLogFile() (*os.File, string, error) {
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, "", fmt.Errorf("resolve home directory: %w", err)
		}
		stateHome = filepath.Join(home, ".local", "state")
	}
	logDir := filepath.Join(stateHome, "update")
	return InitLogFileIn(logDir)
}

// InitLogFileIn creates and rotates timestamped log files inside logDir.
func InitLogFileIn(logDir string) (*os.File, string, error) {
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, "", fmt.Errorf("create log dir %s: %w", logDir, err)
	}
	name := fmt.Sprintf("update_%s.log", time.Now().Format("20060102_150405"))
	logPath := filepath.Join(logDir, name)
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, "", fmt.Errorf("open log file %s: %w", logPath, err)
	}

	lastLink := filepath.Join(logDir, "last-update.log")
	_ = os.Remove(lastLink)
	if err := os.Symlink(logPath, lastLink); err != nil {
		_ = os.WriteFile(lastLink, nil, 0o644)
	}

	rotateLogs(logDir, keepLogFiles)
	return f, logPath, nil
}

func rotateLogs(logDir string, keep int) {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return
	}
	var logs []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasPrefix(n, "update_") && strings.HasSuffix(n, ".log") {
			logs = append(logs, filepath.Join(logDir, n))
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(logs)))
	for i := keep; i < len(logs); i++ {
		_ = os.Remove(logs[i])
	}
}
