package proc

import (
	"strings"
)

// Snapshot is a point-in-time list of processes read from /proc.
type Snapshot []Info

// TakeSnapshot reads all running processes from /proc once.
func TakeSnapshot() Snapshot {
	return ScanProcesses("/proc")
}

// Matcher returns matching PIDs for a specific application.
type Matcher func() []int

// AndroidStudioPIDs returns PIDs belonging to Android Studio.
func AndroidStudioPIDs() []int { return AndroidStudioPIDsFrom(TakeSnapshot()) }

// AndroidStudioPIDsFrom returns PIDs belonging to Android Studio from snap.
func AndroidStudioPIDsFrom(snap Snapshot) []int { return matchAndroidStudio(snap) }

func matchAndroidStudio(procs []Info) []int {
	var primary, fallback []int
	for _, p := range procs {
		if IsExcluded(p) {
			continue
		}
		if strings.Contains(p.Cmdline, "com.intellij.idea.Main") || strings.Contains(p.Cmdline, "/android-studio") {
			primary = append(primary, p.PID)
			continue
		}
		if p.Comm == "studio.sh" || p.Comm == "studio64" || p.Comm == "studio" {
			if strings.Contains(p.Cmdline, "android-studio") ||
				strings.Contains(p.Cmdline, "com.intellij.idea.Main") ||
				strings.Contains(p.Cmdline, "studio.sh") ||
				strings.Contains(p.Cmdline, "studio") {
				fallback = append(fallback, p.PID)
			}
		}
	}
	if len(primary) > 0 {
		return primary
	}
	return fallback
}

// AntigravityDesktopPIDs returns PIDs belonging to Antigravity Desktop (excluding CLI/IDE).
func AntigravityDesktopPIDs() []int { return AntigravityDesktopPIDsFrom(TakeSnapshot()) }

// AntigravityDesktopPIDsFrom returns PIDs belonging to Antigravity Desktop from snap.
func AntigravityDesktopPIDsFrom(snap Snapshot) []int { return matchAntigravityDesktop(snap) }

func matchAntigravityDesktop(procs []Info) []int {
	var out []int
	for _, p := range procs {
		if IsExcluded(p) {
			continue
		}
		if p.Comm != "antigravity-app" && p.Comm != "antigravity" {
			continue
		}
		if (strings.Contains(p.Cmdline, "/opt/antigravity/antigravity") ||
			strings.Contains(p.Cmdline, "/.local/opt/antigravity/antigravity")) &&
			!strings.Contains(p.Cmdline, "antigravity-cli") &&
			!strings.Contains(p.Cmdline, "antigravity-ide") {
			out = append(out, p.PID)
		}
	}
	return out
}

// VSCodePIDs returns PIDs for Visual Studio Code.
func VSCodePIDs() []int { return VSCodePIDsFrom(TakeSnapshot()) }

// VSCodePIDsFrom returns PIDs for Visual Studio Code from snap.
func VSCodePIDsFrom(snap Snapshot) []int { return matchExactComm(snap, "code") }

// CLIPIDs returns PIDs for a CLI binary, excluding herdr server daemons.
func CLIPIDs(name string) []int { return CLIPIDsFrom(TakeSnapshot(), name) }

// CLIPIDsFrom returns PIDs for a CLI binary from snap, excluding herdr server daemons.
func CLIPIDsFrom(snap Snapshot, name string) []int { return matchCLI(snap, name) }

func matchCLI(procs []Info, name string) []int {
	var out []int
	for _, p := range procs {
		if IsExcluded(p) || p.Comm != name {
			continue
		}
		if name == "herdr" && strings.Contains(p.Cmdline, "server") {
			continue
		}
		out = append(out, p.PID)
	}
	return out
}

// RustDeskSessionPIDs returns interactive RustDesk window/session PIDs (excluding services/trays).
func RustDeskSessionPIDs() []int { return RustDeskSessionPIDsFrom(TakeSnapshot()) }

// RustDeskSessionPIDsFrom returns interactive RustDesk session PIDs from snap.
func RustDeskSessionPIDsFrom(snap Snapshot) []int { return matchRustDeskSession(snap) }

func matchRustDeskSession(procs []Info) []int {
	var out []int
	for _, p := range procs {
		if IsExcluded(p) || p.Comm != "rustdesk" {
			continue
		}
		if p.Cmdline == "" {
			continue
		}
		if strings.Contains(p.Cmdline, "--service") ||
			strings.Contains(p.Cmdline, "--server") ||
			strings.Contains(p.Cmdline, "--tray") ||
			strings.Contains(p.Cmdline, "--check-hwcodec-config") {
			continue
		}
		out = append(out, p.PID)
	}
	return out
}

// NVBroadcastPIDs returns PIDs belonging to NV Broadcast.
func NVBroadcastPIDs() []int { return NVBroadcastPIDsFrom(TakeSnapshot()) }

// NVBroadcastPIDsFrom returns PIDs belonging to NV Broadcast from snap.
func NVBroadcastPIDsFrom(snap Snapshot) []int { return matchNVBroadcast(snap) }

func matchNVBroadcast(procs []Info) []int {
	var out []int
	for _, p := range procs {
		if IsExcluded(p) {
			continue
		}
		if strings.HasPrefix(p.Cmdline, "/opt/nvbroadcast/.venv/bin/python") || p.Comm == "nvbroadcast" {
			out = append(out, p.PID)
		}
	}
	return out
}

// OpenLogiPIDs returns PIDs belonging to openlogi-desktop.
func OpenLogiPIDs() []int { return OpenLogiPIDsFrom(TakeSnapshot()) }

// OpenLogiPIDsFrom returns PIDs belonging to openlogi-desktop from snap.
func OpenLogiPIDsFrom(snap Snapshot) []int { return matchExactComm(snap, "openlogi-desktop") }

// BambuStudioPIDs returns PIDs belonging to Bambu Studio.
func BambuStudioPIDs() []int { return BambuStudioPIDsFrom(TakeSnapshot()) }

// BambuStudioPIDsFrom returns PIDs belonging to Bambu Studio from snap.
func BambuStudioPIDsFrom(snap Snapshot) []int { return matchBambuStudio(snap) }

func matchBambuStudio(procs []Info) []int {
	var out []int
	for _, p := range procs {
		if IsExcluded(p) {
			continue
		}
		if p.Comm == "bambu-studio" || strings.Contains(p.Cmdline, "/Applications/BambuStudio") {
			out = append(out, p.PID)
		}
	}
	return out
}

// HostlinkLinuxPIDs returns PIDs belonging to hostlink-linux.
func HostlinkLinuxPIDs() []int { return HostlinkLinuxPIDsFrom(TakeSnapshot()) }

// HostlinkLinuxPIDsFrom returns PIDs belonging to hostlink-linux from snap.
func HostlinkLinuxPIDsFrom(snap Snapshot) []int { return matchExactComm(snap, "hostlink-linux") }

// PlasmashellRSSKB returns the summed VmRSS (in KiB) across all plasmashell processes.
func PlasmashellRSSKB() (totalKB int64, running bool) {
	for _, p := range TakeSnapshot() {
		if p.Comm == "plasmashell" {
			running = true
			totalKB += ReadRSSKB("/proc", p.PID)
		}
	}
	return totalKB, running
}

func matchExactComm(procs []Info, comm string) []int {
	var out []int
	for _, p := range procs {
		if IsExcluded(p) || p.Comm != comm {
			continue
		}
		out = append(out, p.PID)
	}
	return out
}

// IsRunning returns true if matcher finds at least one PID.
func IsRunning(m Matcher) bool {
	return m != nil && len(m()) > 0
}
