// Package recipe defines the recipe contract, selector, interactive picker, and ordered parallel runner.
package recipe

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// ModuleMeta pairs a module key with its human-readable summary label.
type ModuleMeta struct {
	Key   string
	Label string
}

// ModuleOrder defines canonical execution and summary ordering across all 10 modules.
var ModuleOrder = []ModuleMeta{
	{Key: "core", Label: "Core Baseline"},
	{Key: "dnf", Label: "DNF Packages"},
	{Key: "flatpak", Label: "Flatpaks"},
	{Key: "snap", Label: "Snap Packages"},
	{Key: "firmware", Label: "Firmware (LVFS)"},
	{Key: "ai", Label: "AI Runtimes"},
	{Key: "dev", Label: "Dev Toolchains"},
	{Key: "git", Label: "Git Documentation"},
	{Key: "self", Label: "Self-Update"},
	{Key: "cleanup", Label: "System Cleanup"},
}

// SharedState carries cross-recipe state safely across concurrent goroutines.
type SharedState struct {
	NpmGlobalSynced   atomic.Bool
	DNFChanged        atomic.Bool
	RebootCheckRC     atomic.Int32
	FirmwareReboot    atomic.Bool
	PreflightDone     bool
	PreflightSummary  string
	PreflightWarnings []string
}

// NewSharedState initializes SharedState with RebootCheckRC unset (-1).
func NewSharedState(preflightDone bool) *SharedState {
	s := &SharedState{PreflightDone: preflightDone}
	s.RebootCheckRC.Store(-1)
	return s
}

// Context is passed to every recipe's Run function.
type Context struct {
	Opts           cli.Options
	RepoDir        string
	HomeDir        string
	Arch           string
	Log            *ui.Logger
	LogFilePath    string
	Exec           *execx.Runner
	Locks          *lock.Manager
	State          *SharedState
	Force          bool
	ExplicitTarget bool
}

// Recipe describes one isolated maintenance task.
type Recipe struct {
	Module       string
	Slug         string
	Title        string
	Bootstrap    bool
	After        string // Optional slug dependency within the bootstrap wave.
	RunLast      bool
	RequireTrim  bool
	RunningCheck func(proc.Snapshot) bool
	Run          func(ctx context.Context, rc *Context) error
}

// ID returns the canonical "module/slug" identifier.
func (r Recipe) ID() string {
	return r.Module + "/" + r.Slug
}

// ModuleDuration records elapsed wall time for one module in the execution summary.
type ModuleDuration struct {
	Key      string
	Label    string
	Duration time.Duration
}
