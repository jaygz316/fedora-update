package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// Config configures the live Bubble Tea dashboard.
type Config struct {
	Title      string
	Version    string
	ModeBadges []string
	LogDisplay string
	DryRun     bool
	CancelRun  context.CancelFunc
}

// Model implements tea.Model for the live fedora-update maintenance dashboard.
type Model struct {
	cfg          Config
	startedAt    time.Time
	now          time.Time
	totalSteps   int
	width        int
	height       int
	spinnerIdx   int
	selectedIdx  int
	expandAll    bool
	expanded     map[string]bool
	showActivity bool
	showWarnings bool
	userToggledW bool

	modules   []*ModuleState
	modIdx    map[string]int
	activity  []ActivityEntry
	warnings  []WarningEntry
	durations []recipe.ModuleDuration
	elapsed   time.Duration
	finished  bool
	canceled  bool
}

// NewModel initializes a dashboard Model ready for tea.NewProgram.
func NewModel(cfg Config) Model {
	now := time.Now()
	if cfg.Title == "" {
		cfg.Title = "Fedora Fleet Maintenance Suite"
	}
	return Model{
		cfg:          cfg,
		startedAt:    now,
		now:          now,
		width:        100,
		height:       30,
		expanded:     make(map[string]bool),
		showActivity: true,
		modIdx:       make(map[string]int),
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return TickMsg(t)
	})
}

// Init starts the 100ms animation and wall-clock ticker.
func (m Model) Init() tea.Cmd {
	return tickCmd()
}

// Update applies terminal resizes, keystrokes, animation ticks, and runner events.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case TickMsg:
		m.now = time.Time(msg)
		m.spinnerIdx++
		if m.finished {
			return m, nil
		}
		return m, tickCmd()

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			m.canceled = true
			if m.cfg.CancelRun != nil {
				m.cfg.CancelRun()
			}
			return m, tea.Quit
		case "up", "k":
			if m.selectedIdx > 0 {
				m.selectedIdx--
			}
		case "down", "j":
			if m.selectedIdx < len(m.modules)-1 {
				m.selectedIdx++
			}
		case "enter", " ":
			if len(m.modules) > 0 && m.selectedIdx >= 0 && m.selectedIdx < len(m.modules) {
				key := m.modules[m.selectedIdx].Key
				m.expanded[key] = !m.expanded[key]
			}
		case "a":
			m.expandAll = !m.expandAll
		case "l":
			m.showActivity = !m.showActivity
		case "w":
			m.userToggledW = true
			m.showWarnings = !m.showWarnings
		}
		return m, nil

	case InitMsg:
		m.totalSteps = msg.TotalSteps
		m.modules = make([]*ModuleState, 0, len(msg.Plans))
		m.modIdx = make(map[string]int, len(msg.Plans))
		for _, p := range msg.Plans {
			ms := &ModuleState{
				Key:       p.Key,
				Label:     p.Label,
				Status:    StatusPending,
				Recipes:   make([]*RecipeState, 0, len(p.Recipes)),
				recipeIdx: make(map[string]int, len(p.Recipes)),
			}
			for _, rs := range p.Recipes {
				ms.recipeIdx[rs.Slug] = len(ms.Recipes)
				ms.Recipes = append(ms.Recipes, &RecipeState{
					Slug:   rs.Slug,
					Title:  rs.Title,
					Status: StatusPending,
				})
			}
			m.modIdx[p.Key] = len(m.modules)
			m.modules = append(m.modules, ms)
		}
		if m.selectedIdx >= len(m.modules) {
			m.selectedIdx = 0
		}
		return m, nil

	case ModuleStartMsg:
		if ms := m.module(msg.ModKey); ms != nil {
			ms.Status = StatusRunning
			ms.StartedAt = msg.At
		}
		return m, nil

	case ModuleDoneMsg:
		if ms := m.module(msg.ModKey); ms != nil {
			ms.Duration = msg.Duration
			ms.Status = computeModuleStatus(ms)
		}
		return m, nil

	case RecipeStartMsg:
		if ms := m.module(msg.ModKey); ms != nil {
			if ms.Status == StatusPending {
				ms.Status = StatusRunning
				ms.StartedAt = msg.At
			}
			if rs := m.recipe(ms, msg.Slug, msg.Title); rs != nil {
				rs.Status = StatusRunning
				rs.StartedAt = msg.At
				rs.LastUpdateAt = msg.At
			}
		}
		return m, nil

	case RecipeLogMsg:
		ms := m.module(msg.ModKey)
		if ms == nil {
			return m, nil
		}
		rs := m.recipe(ms, msg.Slug, msg.Slug)
		if rs == nil {
			return m, nil
		}
		ts := m.now
		if ts.IsZero() {
			ts = time.Now()
		}
		rs.LastUpdateAt = ts
		switch msg.Kind {
		case ui.LogStep:
			rs.LastMsg = msg.Msg
		case ui.LogSkipStep:
			rs.Status = StatusSkipped
			rs.LastMsg = msg.Msg
		case ui.LogAction, ui.LogSubstep, ui.LogBootstrap, ui.LogInfo, ui.LogOk, ui.LogSkip, ui.LogProgress:
			rs.LastMsg = msg.Msg
			if msg.Kind != ui.LogSkip {
				m.recordActivity(ts, msg.ModKey, msg.Slug, msg.Msg)
			}
		case ui.LogWarn:
			rs.WarnCount++
			rs.LastMsg = msg.Msg
			m.recordActivity(ts, msg.ModKey, msg.Slug, msg.Msg)
			m.warnings = append(m.warnings, WarningEntry{
				ModKey: msg.ModKey,
				Slug:   msg.Slug,
				Msg:    msg.Msg,
			})
			if !m.userToggledW {
				m.showWarnings = true
			}
		case ui.LogErr:
			rs.WarnCount++
			rs.LastMsg = msg.Msg
			m.recordActivity(ts, msg.ModKey, msg.Slug, msg.Msg)
			m.warnings = append(m.warnings, WarningEntry{
				ModKey: msg.ModKey,
				Slug:   msg.Slug,
				Msg:    msg.Msg,
				IsErr:  true,
			})
			if !m.userToggledW {
				m.showWarnings = true
			}
		}
		return m, nil

	case RecipeDoneMsg:
		if ms := m.module(msg.ModKey); ms != nil {
			if rs := m.recipe(ms, msg.Slug, msg.Slug); rs != nil {
				rs.Duration = msg.Duration
				switch {
				case msg.Err != nil:
					rs.Status = StatusFailed
				case rs.Status == StatusSkipped:
					// keep skipped
				case rs.WarnCount > 0:
					rs.Status = StatusWarning
				default:
					rs.Status = StatusOK
				}
			}
		}
		return m, nil

	case RunFinishedMsg:
		m.finished = true
		m.durations = msg.Durations
		m.elapsed = msg.TotalElapsed
		return m, tea.Quit
	}

	return m, nil
}

const maxActivityEntries = 50

func (m *Model) recordActivity(at time.Time, modKey, slug, msg string) {
	if msg == "" {
		return
	}
	if n := len(m.activity); n > 0 {
		last := m.activity[n-1]
		if last.ModKey == modKey && last.Slug == slug && last.Msg == msg {
			return
		}
	}
	m.activity = append(m.activity, ActivityEntry{
		At:     at,
		ModKey: modKey,
		Slug:   slug,
		Msg:    msg,
	})
	if len(m.activity) > maxActivityEntries {
		m.activity = m.activity[len(m.activity)-maxActivityEntries:]
	}
}

func (m *Model) module(key string) *ModuleState {
	idx, ok := m.modIdx[key]
	if !ok || idx < 0 || idx >= len(m.modules) {
		return nil
	}
	return m.modules[idx]
}

func (m *Model) recipe(ms *ModuleState, slug, title string) *RecipeState {
	if idx, ok := ms.recipeIdx[slug]; ok && idx >= 0 && idx < len(ms.Recipes) {
		return ms.Recipes[idx]
	}
	rs := &RecipeState{
		Slug:   slug,
		Title:  title,
		Status: StatusRunning,
	}
	ms.recipeIdx[slug] = len(ms.Recipes)
	ms.Recipes = append(ms.Recipes, rs)
	return rs
}

func computeModuleStatus(ms *ModuleState) RecipeStatus {
	var hasFail, hasWarn, hasOK, hasSkip bool
	for _, r := range ms.Recipes {
		switch r.Status {
		case StatusFailed:
			hasFail = true
		case StatusWarning:
			hasWarn = true
		case StatusOK:
			hasOK = true
		case StatusSkipped:
			hasSkip = true
		}
	}
	switch {
	case hasFail:
		return StatusFailed
	case hasWarn:
		return StatusWarning
	case hasOK:
		return StatusOK
	case hasSkip:
		return StatusSkipped
	default:
		return StatusOK
	}
}

// CompletedSteps counts finished recipes across all modules.
func (m Model) CompletedSteps() int {
	done := 0
	for _, ms := range m.modules {
		done += ms.DoneCount()
	}
	return done
}

// ActiveWorkers counts currently running recipes across all modules.
func (m Model) ActiveWorkers() int {
	active := 0
	for _, ms := range m.modules {
		for _, r := range ms.Recipes {
			if r.Status == StatusRunning {
				active++
			}
		}
	}
	return active
}

// Durations returns the final recorded module durations.
func (m Model) Durations() []recipe.ModuleDuration {
	return m.durations
}

// TotalElapsed returns the run's total wall-clock elapsed time.
func (m Model) TotalElapsed() time.Duration {
	if m.elapsed > 0 {
		return m.elapsed
	}
	return m.now.Sub(m.startedAt)
}

// Canceled reports whether the user quit/interrupted the run early.
func (m Model) Canceled() bool {
	return m.canceled
}

// Warnings returns all captured warnings/errors in chronological order.
func (m Model) Warnings() []WarningEntry {
	return m.warnings
}
