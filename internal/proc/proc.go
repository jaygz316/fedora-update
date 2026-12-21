// Package proc provides native /proc inspection, app PID matchers, ancestor guards,
// graceful process shutdown, and desktop-aware app restarts.
package proc

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Info describes a single running process read from /proc.
type Info struct {
	PID     int
	PPID    int
	Comm    string
	Cmdline string
	RSSKB   int64
}

// ScanProcesses enumerates numeric PID entries under procRoot (usually "/proc").
func ScanProcesses(procRoot string) []Info {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	var out []Info
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		info, ok := ReadProcess(procRoot, pid)
		if !ok {
			continue
		}
		out = append(out, info)
	}
	return out
}

// ReadProcess reads stat and cmdline for a single PID under procRoot.
func ReadProcess(procRoot string, pid int) (Info, bool) {
	pdir := filepath.Join(procRoot, strconv.Itoa(pid))
	statBytes, err := os.ReadFile(filepath.Join(pdir, "stat"))
	if err != nil {
		return Info{}, false
	}
	comm, ppid, ok := parseStat(string(statBytes))
	if !ok {
		return Info{}, false
	}
	cmdBytes, _ := os.ReadFile(filepath.Join(pdir, "cmdline"))
	cmdline := strings.ReplaceAll(string(cmdBytes), "\x00", " ")
	return Info{
		PID:     pid,
		PPID:    ppid,
		Comm:    comm,
		Cmdline: cmdline,
	}, true
}

// parseStat extracts comm (between first '(' and last ')') and PPID from /proc/<pid>/stat.
func parseStat(raw string) (string, int, bool) {
	open := strings.IndexByte(raw, '(')
	closeIdx := strings.LastIndexByte(raw, ')')
	if open < 0 || closeIdx <= open || closeIdx+2 >= len(raw) {
		return "", 0, false
	}
	comm := raw[open+1 : closeIdx]
	fields := strings.Fields(raw[closeIdx+1:])
	if len(fields) < 2 {
		return "", 0, false
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return "", 0, false
	}
	return comm, ppid, true
}

// ReadRSSKB reads VmRSS (in KiB) from /proc/<pid>/status.
func ReadRSSKB(procRoot string, pid int) int64 {
	b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "status"))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				v, err := strconv.ParseInt(fields[1], 10, 64)
				if err == nil {
					return v
				}
			}
		}
	}
	return 0
}

// IsExcluded mirrors lib/process.sh:_is_process_excluded.
func IsExcluded(p Info) bool {
	if p.PID == os.Getpid() || p.PID == os.Getppid() {
		return true
	}
	switch p.Comm {
	case "pgrep", "grep", "bash", "sh", "zsh":
		return true
	}
	if strings.Contains(p.Cmdline, "telemetry_hook_bundle.js") ||
		strings.Contains(p.Cmdline, "fedora-update") ||
		strings.Contains(p.Cmdline, "/projects/update/update") ||
		strings.Contains(p.Cmdline, "/homelab-ops/update/update") {
		return true
	}
	return false
}

// IsAncestor returns true if targetPID is in the parent chain of os.Getpid().
func IsAncestor(procRoot string, targetPID int) bool {
	cur := os.Getpid()
	visited := make(map[int]bool)
	for cur > 0 && !visited[cur] {
		if cur == targetPID {
			return true
		}
		visited[cur] = true
		info, ok := ReadProcess(procRoot, cur)
		if !ok || info.PPID <= 0 {
			break
		}
		cur = info.PPID
	}
	return false
}
