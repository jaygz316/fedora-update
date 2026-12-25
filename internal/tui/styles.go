// Package tui renders the live Bubble Tea dashboard and final summary card for fedora-update.
package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

var (
	colorCyan    = lipgloss.Color("39")
	colorGreen   = lipgloss.Color("42")
	colorYellow  = lipgloss.Color("214")
	colorRed     = lipgloss.Color("203")
	colorMagenta = lipgloss.Color("171")
	colorDim     = lipgloss.Color("244")
	colorMuted   = lipgloss.Color("240")
	colorText    = lipgloss.Color("252")
	colorBgSel   = lipgloss.Color("236")

	styleTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorCyan)

	styleBadgeDryRun = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("232")).
				Background(colorYellow).
				Padding(0, 1)

	styleBadgeMode = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("255")).
			Background(colorMagenta).
			Padding(0, 1)

	styleBadgeTrim = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("232")).
			Background(colorCyan).
			Padding(0, 1)

	styleHeaderBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorCyan).
			Padding(0, 1)

	styleWarnBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorYellow).
			Padding(0, 1)

	styleActivityBox = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorDim).
				Padding(0, 1)

	styleSummaryBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorCyan).
			Padding(0, 1)

	styleSelectedRow = lipgloss.NewStyle().
				Background(colorBgSel).
				Bold(true)

	styleOK      = lipgloss.NewStyle().Foreground(colorGreen)
	styleWarn    = lipgloss.NewStyle().Foreground(colorYellow)
	styleErr     = lipgloss.NewStyle().Foreground(colorRed)
	styleRun     = lipgloss.NewStyle().Foreground(colorCyan).Bold(true)
	styleDim     = lipgloss.NewStyle().Foreground(colorDim)
	styleMuted   = lipgloss.NewStyle().Foreground(colorMuted)
	styleText    = lipgloss.NewStyle().Foreground(colorText)
	styleBold    = lipgloss.NewStyle().Bold(true)
	styleBarFill = lipgloss.NewStyle().Foreground(colorCyan)
	styleBarDone = lipgloss.NewStyle().Foreground(colorGreen)
	styleBarBg   = lipgloss.NewStyle().Foreground(colorMuted)
)

func renderBar(done, total, width int) string {
	if width <= 0 {
		return ""
	}
	if total <= 0 {
		return styleBarBg.Render(strings.Repeat("░", width))
	}
	ratio := float64(done) / float64(total)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio * float64(width))
	if done >= total {
		filled = width
		return styleBarDone.Render(strings.Repeat("█", filled))
	}
	empty := width - filled
	return styleBarFill.Render(strings.Repeat("█", filled)) + styleBarBg.Render(strings.Repeat("░", empty))
}

func truncate(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxWidth {
		return s
	}
	if maxWidth <= 1 {
		return "…"
	}
	return string(runes[:maxWidth-1]) + "…"
}

func spinnerFrame(idx int) string {
	if idx < 0 {
		idx = -idx
	}
	return spinnerFrames[idx%len(spinnerFrames)]
}
