package tui

import (
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// RecipeStatus tracks the execution lifecycle of a single recipe or module.
type RecipeStatus int

const (
	// StatusPending indicates work has not started yet.
	StatusPending RecipeStatus = iota
	// StatusRunning indicates work is currently executing.
	StatusRunning
	// StatusOK indicates work completed cleanly.
	StatusOK
	// StatusSkipped indicates work was skipped before or during execution.
	StatusSkipped
	// StatusWarning indicates work completed with non-fatal warnings.
	StatusWarning
	// StatusFailed indicates work returned an error.
	StatusFailed
)

// RecipeState stores live UI state for one recipe.
type RecipeState struct {
	Slug         string
	Title        string
	Status       RecipeStatus
	StartedAt    time.Time
	LastUpdateAt time.Time
	Duration     time.Duration
	LastMsg      string
	WarnCount    int
}

// ActivityEntry captures a chronological progress/status event for the live activity panel.
type ActivityEntry struct {
	At     time.Time
	ModKey string
	Slug   string
	Msg    string
}

// ModuleState stores live UI state for one module card.
type ModuleState struct {
	Key       string
	Label     string
	Status    RecipeStatus
	StartedAt time.Time
	Duration  time.Duration
	Recipes   []*RecipeState
	recipeIdx map[string]int
}

// WarningEntry captures a warning or error line for the live warnings drawer and summary.
type WarningEntry struct {
	ModKey string
	Slug   string
	Msg    string
	IsErr  bool
}

// DoneCount returns the number of finished recipes in the module.
func (m *ModuleState) DoneCount() int {
	done := 0
	for _, r := range m.Recipes {
		if r.Status != StatusPending && r.Status != StatusRunning {
			done++
		}
	}
	return done
}

// WarnCount returns the total number of warnings/errors emitted inside the module.
func (m *ModuleState) WarnCount() int {
	total := 0
	for _, r := range m.Recipes {
		total += r.WarnCount
	}
	return total
}

// ActiveDetail returns the most useful status line for the collapsed module row.
func (m *ModuleState) ActiveDetail() string {
	return m.ActiveDetailAt(time.Time{})
}

// ActiveDetailAt returns the collapsed module status line, appending the quiet
// elapsed age "(Xs)" when the most recently updated running recipe has been
// working on the same step for at least 5 seconds.
func (m *ModuleState) ActiveDetailAt(now time.Time) string {
	var best *RecipeState
	for _, r := range m.Recipes {
		if r.Status != StatusRunning {
			continue
		}
		if best == nil || r.LastUpdateAt.After(best.LastUpdateAt) {
			best = r
		}
	}
	if best != nil {
		detail := best.LastMsg
		if detail == "" {
			detail = best.Title
		}
		if !now.IsZero() && !best.LastUpdateAt.IsZero() {
			if age := now.Sub(best.LastUpdateAt); age >= 5*time.Second {
				detail += " (" + ui.FormatDuration(age) + ")"
			}
		}
		return detail
	}
	if m.Status == StatusPending {
		return "waiting"
	}
	var skipped, okCount, warnCount, failCount int
	for _, r := range m.Recipes {
		switch r.Status {
		case StatusSkipped:
			skipped++
		case StatusOK:
			okCount++
		case StatusWarning:
			warnCount++
		case StatusFailed:
			failCount++
		}
	}
	if failCount > 0 {
		return "finished with errors"
	}
	if warnCount > 0 {
		return "finished with warnings"
	}
	if skipped == len(m.Recipes) && skipped > 0 {
		return "skipped"
	}
	if okCount > 0 {
		return "up to date"
	}
	return "done"
}

// Bubble Tea messages emitted by ProgramObserver and the runner goroutine.
type (
	// InitMsg seeds the ordered module plan and total step denominator.
	InitMsg struct {
		Plans      []recipe.ModulePlan
		TotalSteps int
	}
	// ModuleStartMsg marks a module starting execution.
	ModuleStartMsg struct {
		ModKey string
		At     time.Time
	}
	// ModuleDoneMsg marks a module finished.
	ModuleDoneMsg struct {
		ModKey   string
		Duration time.Duration
	}
	// RecipeStartMsg marks a recipe starting execution.
	RecipeStartMsg struct {
		ModKey string
		Slug   string
		Title  string
		At     time.Time
	}
	// RecipeLogMsg carries a structured Logger event for a running recipe.
	RecipeLogMsg struct {
		ModKey string
		Slug   string
		Kind   ui.LogEventKind
		Msg    string
	}
	// RecipeDoneMsg marks a recipe finished.
	RecipeDoneMsg struct {
		ModKey   string
		Slug     string
		Duration time.Duration
		Err      error
	}
	// RunFinishedMsg signals that Runner.RunAll returned.
	RunFinishedMsg struct {
		Durations    []recipe.ModuleDuration
		TotalElapsed time.Duration
	}
	// TickMsg drives spinner frames and live elapsed wall-clock timers.
	TickMsg time.Time
)

// ProgramObserver adapts recipe.Observer to a Bubble Tea *tea.Program.
type ProgramObserver struct {
	prog    *tea.Program
	stopped atomic.Bool
}

// NewProgramObserver wraps prog so Runner lifecycle events update the TUI safely.
func NewProgramObserver(prog *tea.Program) *ProgramObserver {
	return &ProgramObserver{prog: prog}
}

// Stop disables further message sends after the TUI exits.
func (o *ProgramObserver) Stop() {
	if o == nil {
		return
	}
	o.stopped.Store(true)
}

func (o *ProgramObserver) send(msg tea.Msg) {
	if o == nil || o.prog == nil || o.stopped.Load() {
		return
	}
	o.prog.Send(msg)
}

// OnInit sends the upfront execution plan.
func (o *ProgramObserver) OnInit(plans []recipe.ModulePlan, totalSteps int) {
	o.send(InitMsg{Plans: plans, TotalSteps: totalSteps})
}

// OnModuleStart signals that modKey began running.
func (o *ProgramObserver) OnModuleStart(modKey string) {
	o.send(ModuleStartMsg{ModKey: modKey, At: time.Now()})
}

// OnModuleDone signals that modKey finished.
func (o *ProgramObserver) OnModuleDone(modKey string, dur time.Duration) {
	o.send(ModuleDoneMsg{ModKey: modKey, Duration: dur})
}

// OnRecipeStart signals that slug inside modKey began running.
func (o *ProgramObserver) OnRecipeStart(modKey, slug, title string) {
	o.send(RecipeStartMsg{ModKey: modKey, Slug: slug, Title: title, At: time.Now()})
}

// OnRecipeLog forwards a structured log event for slug inside modKey.
func (o *ProgramObserver) OnRecipeLog(modKey, slug string, kind ui.LogEventKind, msg string) {
	o.send(RecipeLogMsg{ModKey: modKey, Slug: slug, Kind: kind, Msg: msg})
}

// OnRecipeDone signals that slug inside modKey finished.
func (o *ProgramObserver) OnRecipeDone(modKey, slug string, dur time.Duration, err error) {
	o.send(RecipeDoneMsg{ModKey: modKey, Slug: slug, Duration: dur, Err: err})
}
