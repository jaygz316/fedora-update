// Package cli parses command-line flags and renders usage help for fedora-update.
package cli

import (
	"path/filepath"
	"strings"
)

// Options holds parsed CLI configuration for a single invocation.
type Options struct {
	Command        string // "", "install", or "sync-agents"
	InstallWatcher bool
	DoTrim         bool
	OnlyModule     string
	SkipModules    []string
	DryRun         bool
	ForceUpdate    bool
	AutoRestart    bool
	FirmwareUpdate bool
	AppMenu        bool
	AppQueries     []string
	ForceTargets   []string
	Plain          bool
	ShowHelp       bool
	ShowVersion    bool
	OrigArgs       []string
}

// Parse converts argv (including argv[0]) into Options matching the legacy Bash CLI UX.
func Parse(argv []string) Options {
	opts := Options{}
	if len(argv) == 0 {
		return opts
	}
	if filepath.Base(argv[0]) == "update-all" {
		opts.DoTrim = true
	}

	args := argv[1:]
	opts.OrigArgs = append([]string(nil), args...)

	if len(args) > 0 {
		switch args[0] {
		case "install":
			opts.Command = "install"
			args = args[1:]
		case "sync-agents":
			opts.Command = "sync-agents"
			args = args[1:]
		case "version":
			opts.ShowVersion = true
			args = args[1:]
		}
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--install-watcher":
			opts.InstallWatcher = true
		case arg == "--app" || arg == "-a":
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				opts.AppQueries = append(opts.AppQueries, splitCSV(args[i])...)
			} else {
				opts.AppMenu = true
			}
		case strings.HasPrefix(arg, "--app="):
			val := strings.TrimPrefix(arg, "--app=")
			if val != "" {
				opts.AppQueries = append(opts.AppQueries, splitCSV(val)...)
			} else {
				opts.AppMenu = true
			}
		case arg == "--force" || arg == "-f":
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				opts.ForceTargets = append(opts.ForceTargets, splitCSV(args[i])...)
			} else {
				opts.ForceUpdate = true
			}
		case strings.HasPrefix(arg, "--force="):
			val := strings.TrimPrefix(arg, "--force=")
			if val != "" {
				opts.ForceTargets = append(opts.ForceTargets, splitCSV(val)...)
			} else {
				opts.ForceUpdate = true
			}
		case arg == "--trim":
			opts.DoTrim = true
		case arg == "--restart" || arg == "-r":
			opts.AutoRestart = true
			opts.FirmwareUpdate = true
			opts.ForceUpdate = true
		case arg == "--firmware":
			opts.FirmwareUpdate = true
		case arg == "--only":
			if i+1 < len(args) {
				i++
				opts.OnlyModule = args[i]
			}
		case strings.HasPrefix(arg, "--only="):
			opts.OnlyModule = strings.TrimPrefix(arg, "--only=")
		case arg == "--skip":
			if i+1 < len(args) {
				i++
				opts.SkipModules = append(opts.SkipModules, splitCSV(args[i])...)
			}
		case strings.HasPrefix(arg, "--skip="):
			val := strings.TrimPrefix(arg, "--skip=")
			opts.SkipModules = append(opts.SkipModules, splitCSV(val)...)
		case arg == "--dry-run" || arg == "-n":
			opts.DryRun = true
		case arg == "--plain" || arg == "--no-tui":
			opts.Plain = true
		case arg == "-v" || arg == "-V" || arg == "--version":
			opts.ShowVersion = true
		case arg == "-h" || arg == "--help":
			opts.ShowHelp = true
		}
	}

	return opts
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
