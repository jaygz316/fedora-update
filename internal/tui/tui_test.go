package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/ui"
)

func TestModelLifecycleAndViews(t *testing.T) {
	canceled := false
	m := NewModel(Config{
		Title:      "Test Suite",
		Version:    "v2.42 (abc1234)",
		ModeBadges: []string{"DRY-RUN", "TRIM"},
		LogDisplay: "/tmp/test.log",
		DryRun:     true,
		CancelRun:  func() { canceled = true },
	})

	next, _ := m.Update(InitMsg{
		TotalSteps: 3,
		Plans: []recipe.ModulePlan{
			{
				Key:   "core-bootstrap",
				Label: "Core Bootstrap",
				Recipes: []recipe.RecipeSummary{
					{Slug: "c-build", Title: "C Build Tools"},
				},
			},
			{
				Key:   "dnf",
				Label: "DNF Packages",
				Recipes: []recipe.RecipeSummary{
					{Slug: "upgrade", Title: "DNF Upgrade"},
					{Slug: "inputactions", Title: "InputActions"},
				},
			},
		},
	})
	m = next.(Model)

	next, _ = m.Update(ModuleStartMsg{ModKey: "dnf", At: time.Now()})
	m = next.(Model)
	next, _ = m.Update(RecipeStartMsg{ModKey: "dnf", Slug: "upgrade", Title: "DNF Upgrade", At: time.Now()})
	m = next.(Model)
	next, _ = m.Update(RecipeLogMsg{ModKey: "dnf", Slug: "upgrade", Kind: ui.LogAction, Msg: "Refreshing metadata..."})
	m = next.(Model)
	next, _ = m.Update(RecipeLogMsg{ModKey: "dnf", Slug: "upgrade", Kind: ui.LogProgress, Msg: "Downloading [1/34] foo"})
	m = next.(Model)
	next, _ = m.Update(RecipeLogMsg{ModKey: "dnf", Slug: "inputactions", Kind: ui.LogWarn, Msg: "Missing ECM"})
	m = next.(Model)
	next, _ = m.Update(RecipeDoneMsg{ModKey: "dnf", Slug: "upgrade", Duration: 4 * time.Second})
	m = next.(Model)
	next, _ = m.Update(RecipeDoneMsg{ModKey: "dnf", Slug: "inputactions", Duration: 2 * time.Second, Err: errors.New("exit 1")})
	m = next.(Model)
	next, _ = m.Update(ModuleDoneMsg{ModKey: "dnf", Duration: 6 * time.Second})
	m = next.(Model)

	if m.CompletedSteps() != 2 {
		t.Fatalf("CompletedSteps() = %d, want 2", m.CompletedSteps())
	}
	if len(m.Warnings()) != 1 {
		t.Fatalf("Warnings() len = %d, want 1", len(m.Warnings()))
	}
	if !m.showWarnings {
		t.Fatal("expected warnings drawer to auto-open on LogWarn")
	}

	// Move selection down and expand recipes
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)

	// Narrow 80x24 and wide 140x40 renders must include title, modules, activity, and warning text.
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 140, Height: 40}} {
		next, _ = m.Update(size)
		m = next.(Model)
		out := m.View()
		for _, want := range []string{"Test Suite", "v2.42 (abc1234)", "Core Bootstrap", "DNF Packages", "Live Activity", "Downloading [1/34] foo", "Missing ECM", "DRY-RUN"} {
			if !strings.Contains(out, want) {
				t.Fatalf("View(%dx%d) missing %q:\n%s", size.Width, size.Height, want, out)
			}
		}
	}

	// Pressing 'l' toggles the Live Activity panel.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	m = next.(Model)
	if m.showActivity {
		t.Fatal("expected 'l' to hide Live Activity panel")
	}
	if strings.Contains(m.View(), "Live Activity") {
		t.Fatalf("expected View() to omit Live Activity after toggle:\n%s", m.View())
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	m = next.(Model)
	if !m.showActivity {
		t.Fatal("expected second 'l' to show Live Activity panel")
	}

	// RunFinishedMsg records summary and quits.
	next, cmd := m.Update(RunFinishedMsg{
		Durations: []recipe.ModuleDuration{
			{Key: "core-bootstrap", Label: "Core Bootstrap", Duration: 2 * time.Second},
			{Key: "dnf", Label: "DNF Packages", Duration: 6 * time.Second},
		},
		TotalElapsed: 8 * time.Second,
	})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected tea.Quit cmd on RunFinishedMsg")
	}

	summary := RenderFinalSummary(m, "/tmp/test.log", true, true)
	for _, want := range []string{"Execution Summary", "v2.42 (abc1234)", "DNF Packages", "Missing ECM", "Reboot required", "/tmp/test.log"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("RenderFinalSummary missing %q:\n%s", want, summary)
		}
	}

	// Pressing q cancels the run context.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = next.(Model)
	if !canceled || !m.Canceled() {
		t.Fatal("expected q key to invoke CancelRun and mark model canceled")
	}
}

func TestTruncateAndRenderBar(t *testing.T) {
	if got := truncate("hello world", 5); got != "hell…" {
		t.Fatalf("truncate = %q, want %q", got, "hell…")
	}
	if got := truncate("short", 10); got != "short" {
		t.Fatalf("truncate = %q, want %q", got, "short")
	}
	if bar := renderBar(5, 10, 10); bar == "" {
		t.Fatal("expected non-empty progress bar")
	}
}

func TestActiveDetailAtPicksNewestAndAppendsAge(t *testing.T) {
	base := time.Now().Add(-20 * time.Second)
	ms := &ModuleState{
		Key:    "dnf",
		Label:  "DNF Packages",
		Status: StatusRunning,
		Recipes: []*RecipeState{
			{
				Slug:         "older",
				Title:        "Older",
				Status:       StatusRunning,
				LastMsg:      "Old message",
				LastUpdateAt: base,
			},
			{
				Slug:         "newer",
				Title:        "Newer",
				Status:       StatusRunning,
				LastMsg:      "Running transaction",
				LastUpdateAt: base.Add(12 * time.Second),
			},
		},
	}

	got := ms.ActiveDetailAt(base.Add(20 * time.Second))
	if got != "Running transaction (8s)" {
		t.Fatalf("ActiveDetailAt = %q, want %q", got, "Running transaction (8s)")
	}
	if noAge := ms.ActiveDetailAt(base.Add(14 * time.Second)); noAge != "Running transaction" {
		t.Fatalf("ActiveDetailAt (<5s) = %q, want %q", noAge, "Running transaction")
	}
}
