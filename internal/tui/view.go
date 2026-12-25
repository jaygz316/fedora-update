package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/jaygz316/fedora-update/internal/ui"
)

// View renders the live Bubble Tea maintenance dashboard fitted to m.width x m.height.
func (m Model) View() string {
	w := m.width
	if w < 60 {
		w = 60
	}
	innerW := w - 4

	var b strings.Builder

	// 1. Header box
	b.WriteString(m.renderHeader(innerW))
	b.WriteString("\n")

	// Compute available height for module list, optional activity feed, and optional warnings drawer.
	warnBlock := ""
	warnLines := 0
	if m.showWarnings && len(m.warnings) > 0 {
		warnBlock = m.renderWarnings(innerW, 5)
		warnLines = strings.Count(warnBlock, "\n") + 2
	}
	footer := m.renderFooter(w)
	headerLines := strings.Count(b.String(), "\n")
	maxBodyLines := m.height - headerLines - warnLines - 2
	if maxBodyLines < 4 {
		maxBodyLines = 4
	}

	minModLines := len(m.modules)
	if minModLines < 4 {
		minModLines = 4
	}
	activityBlock := ""
	if m.showActivity && len(m.activity) > 0 {
		if spare := maxBodyLines - minModLines; spare >= 4 {
			actItems := spare - 3
			if actItems > 5 {
				actItems = 5
			}
			if actItems > len(m.activity) {
				actItems = len(m.activity)
			}
			if actItems > 0 {
				activityBlock = m.renderActivity(innerW, actItems)
				actLines := strings.Count(activityBlock, "\n") + 1
				maxBodyLines -= actLines
				if maxBodyLines < 4 {
					maxBodyLines = 4
				}
			}
		}
	}

	// 2. Module rows (with expanded recipe rows)
	body := m.renderModules(w, maxBodyLines)
	b.WriteString(body)
	b.WriteString("\n")

	// 3. Live activity feed
	if activityBlock != "" {
		b.WriteString(activityBlock)
		b.WriteString("\n")
	}

	// 4. Warnings drawer
	if warnBlock != "" {
		b.WriteString(warnBlock)
		b.WriteString("\n")
	}

	// 5. Footer
	b.WriteString(footer)
	return b.String()
}

func (m Model) renderHeader(innerW int) string {
	titleLine := styleTitle.Render(m.cfg.Title)
	if m.cfg.Version != "" {
		titleLine += " " + styleDim.Render(m.cfg.Version)
	}
	for _, badge := range m.cfg.ModeBadges {
		switch badge {
		case "DRY-RUN":
			titleLine += " " + styleBadgeDryRun.Render(badge)
		case "TRIM":
			titleLine += " " + styleBadgeTrim.Render(badge)
		default:
			titleLine += " " + styleBadgeMode.Render(badge)
		}
	}

	done := m.CompletedSteps()
	total := m.totalSteps
	pct := 0
	if total > 0 {
		pct = done * 100 / total
		if pct > 100 {
			pct = 100
		}
	}
	elapsed := ui.FormatDuration(m.TotalElapsed())
	active := m.ActiveWorkers()

	stats := fmt.Sprintf("  %s  │  %d active  │  %d/%d (%d%%)", elapsed, active, done, total, pct)
	barW := innerW - lipgloss.Width(stats)
	if barW < 10 {
		barW = 10
	}
	if barW > 56 {
		barW = 56
	}
	progressLine := renderBar(done, total, barW) + styleDim.Render(stats)

	content := titleLine + "\n" + progressLine
	return styleHeaderBox.Width(innerW + 2).Render(content)
}

func (m Model) renderModules(totalW, maxLines int) string {
	if len(m.modules) == 0 {
		return styleDim.Render("  Preparing maintenance plan...")
	}

	var lines []string
	for i, ms := range m.modules {
		icon := m.statusIcon(ms.Status)
		done := ms.DoneCount()
		total := len(ms.Recipes)
		countStr := fmt.Sprintf("%2d/%-2d", done, total)
		bar := renderBar(done, total, 10)
		dur := m.moduleDuration(ms)
		durStr := fmt.Sprintf("%6s", ui.FormatDuration(dur))

		prefix := "  "
		if i == m.selectedIdx {
			prefix = styleRun.Render("▸ ")
		}

		label := fmt.Sprintf("%-18s", truncate(ms.Label, 18))
		warnBadge := ""
		if wc := ms.WarnCount(); wc > 0 {
			warnBadge = styleWarn.Render(fmt.Sprintf(" ⚠%d", wc))
		}

		fixedW := 2 + 2 + 18 + 1 + 5 + 1 + 10 + 1 + 6 + 2 + lipgloss.Width(warnBadge)
		detailW := totalW - fixedW
		detail := ""
		if detailW >= 8 {
			detail = styleDim.Render(truncate(ms.ActiveDetailAt(m.now), detailW))
		}

		row := fmt.Sprintf("%s%s %s %s %s %s  %s%s",
			prefix, icon, styleBold.Render(label), styleDim.Render(countStr), bar, styleText.Render(durStr), detail, warnBadge)
		if i == m.selectedIdx {
			row = styleSelectedRow.Width(totalW).Render(row)
		}
		lines = append(lines, row)

		if m.expandAll || m.expanded[ms.Key] {
			for _, rs := range ms.Recipes {
				rIcon := m.statusIcon(rs.Status)
				rDur := ""
				if rs.Status == StatusRunning && !rs.StartedAt.IsZero() {
					rDur = ui.FormatDuration(m.now.Sub(rs.StartedAt))
				} else if rs.Duration >= time.Second {
					rDur = ui.FormatDuration(rs.Duration)
				}
				rFixed := 6 + 2 + 26 + 8
				rMsgW := totalW - rFixed
				rMsg := rs.LastMsg
				if rMsg == "" {
					rMsg = rs.Title
				}
				if rs.Status == StatusRunning && !rs.LastUpdateAt.IsZero() {
					if age := m.now.Sub(rs.LastUpdateAt); age >= 5*time.Second {
						rMsg += " (" + ui.FormatDuration(age) + ")"
					}
				}
				rLine := fmt.Sprintf("     %s %-26s %6s  %s",
					rIcon,
					styleText.Render(truncate(rs.Slug, 26)),
					styleDim.Render(rDur),
					styleDim.Render(truncate(rMsg, rMsgW)),
				)
				lines = append(lines, rLine)
			}
		}
	}

	if len(lines) > maxLines {
		// Keep viewport centered around the selected line if scrolled.
		start := 0
		if m.selectedIdx >= maxLines {
			start = m.selectedIdx - maxLines + 2
		}
		if start+maxLines > len(lines) {
			start = len(lines) - maxLines
		}
		if start < 0 {
			start = 0
		}
		end := start + maxLines
		if end > len(lines) {
			end = len(lines)
		}
		hidden := len(lines) - (end - start)
		lines = lines[start:end]
		if hidden > 0 && len(lines) > 0 {
			lines[len(lines)-1] = styleMuted.Render(fmt.Sprintf("  … %d more lines (j/k scroll, enter expand, a all)", hidden))
		}
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderWarnings(innerW, maxItems int) string {
	start := 0
	if len(m.warnings) > maxItems {
		start = len(m.warnings) - maxItems
	}
	var lines []string
	lines = append(lines, styleWarn.Bold(true).Render(fmt.Sprintf("Warnings & Errors (%d)", len(m.warnings))))
	for _, w := range m.warnings[start:] {
		tag := styleWarn.Render("⚠")
		if w.IsErr {
			tag = styleErr.Render("✗")
		}
		msg := fmt.Sprintf("%s %s/%s: %s", tag, w.ModKey, w.Slug, w.Msg)
		lines = append(lines, truncate(msg, innerW))
	}
	return styleWarnBox.Width(innerW + 2).Render(strings.Join(lines, "\n"))
}

func (m Model) renderActivity(innerW, maxItems int) string {
	start := 0
	if len(m.activity) > maxItems {
		start = len(m.activity) - maxItems
	}
	var lines []string
	lines = append(lines, styleDim.Bold(true).Render("Live Activity"))
	for _, e := range m.activity[start:] {
		rel := e.At.Sub(m.startedAt)
		if rel < 0 {
			rel = 0
		}
		stamp := fmt.Sprintf("[%s]", ui.FormatDuration(rel))
		src := e.ModKey + "/" + e.Slug
		line := fmt.Sprintf("%s %s  %s", styleMuted.Render(stamp), styleText.Render(src), styleDim.Render(e.Msg))
		plain := fmt.Sprintf("%s %s  %s", stamp, src, e.Msg)
		if len([]rune(plain)) > innerW {
			msgW := innerW - len([]rune(stamp)) - len([]rune(src)) - 3
			if msgW > 0 {
				line = fmt.Sprintf("%s %s  %s", styleMuted.Render(stamp), styleText.Render(src), styleDim.Render(truncate(e.Msg, msgW)))
			} else {
				line = truncate(plain, innerW)
			}
		}
		lines = append(lines, line)
	}
	return styleActivityBox.Width(innerW + 2).Render(strings.Join(lines, "\n"))
}

func (m Model) renderFooter(totalW int) string {
	keys := "↑/↓ select  •  enter expand  •  a all  •  l activity  •  w warnings  •  q quit"
	logInfo := "Log: " + m.cfg.LogDisplay
	avail := totalW - lipgloss.Width(keys) - 4
	if avail < 12 {
		return styleMuted.Render(" " + truncate(keys, totalW-2))
	}
	gap := totalW - lipgloss.Width(keys) - lipgloss.Width(truncate(logInfo, avail)) - 2
	if gap < 2 {
		gap = 2
	}
	return styleMuted.Render(" " + truncate(logInfo, avail) + strings.Repeat(" ", gap) + keys)
}

func (m Model) statusIcon(s RecipeStatus) string {
	switch s {
	case StatusRunning:
		return styleRun.Render(spinnerFrame(m.spinnerIdx))
	case StatusOK:
		return styleOK.Render("✓")
	case StatusSkipped:
		return styleMuted.Render("–")
	case StatusWarning:
		return styleWarn.Render("⚠")
	case StatusFailed:
		return styleErr.Render("✗")
	default:
		return styleMuted.Render("·")
	}
}

func (m Model) moduleDuration(ms *ModuleState) time.Duration {
	if ms.Status == StatusRunning && !ms.StartedAt.IsZero() {
		return m.now.Sub(ms.StartedAt)
	}
	return ms.Duration
}

// RenderFinalSummary formats the persistent Lip Gloss summary card printed after alt-screen exit.
func RenderFinalSummary(m Model, logDisplay string, rebootRequired, firmwareReboot bool) string {
	var lines []string
	title := "Execution Summary"
	if m.Canceled() {
		title = "Execution Summary (Canceled)"
	}
	titleLine := styleTitle.Render(title)
	if m.cfg.Version != "" {
		titleLine += "  " + styleDim.Render(m.cfg.Version)
	}
	lines = append(lines, titleLine)
	lines = append(lines, styleMuted.Render(strings.Repeat("─", 56)))

	durByKey := make(map[string]time.Duration, len(m.durations))
	for _, d := range m.durations {
		durByKey[d.Key] = d.Duration
	}

	if len(m.modules) > 0 {
		for _, ms := range m.modules {
			icon := m.statusIcon(ms.Status)
			dur := ms.Duration
			if d, ok := durByKey[ms.Key]; ok && d > 0 {
				dur = d
			}
			warnNote := ""
			if wc := ms.WarnCount(); wc > 0 {
				warnNote = styleWarn.Render(fmt.Sprintf("  (%d warning(s))", wc))
			}
			lines = append(lines, fmt.Sprintf("  %s %-22s %2d/%-2d  %8s%s",
				icon, ms.Label, ms.DoneCount(), len(ms.Recipes), ui.FormatDuration(dur), warnNote))
		}
	} else {
		for _, d := range m.durations {
			lines = append(lines, fmt.Sprintf("  %s %-22s        %8s",
				styleOK.Render("✓"), d.Label, ui.FormatDuration(d.Duration)))
		}
	}

	lines = append(lines, styleMuted.Render(strings.Repeat("─", 56)))
	lines = append(lines, fmt.Sprintf("  %s%-24s%s %s", styleBold.Render(""), "Total Time:", styleBold.Render(""), styleBold.Render(ui.FormatDuration(m.TotalElapsed()))))
	lines = append(lines, fmt.Sprintf("  %-24s %s", "Log File:", styleDim.Render(logDisplay)))

	if len(m.warnings) > 0 {
		lines = append(lines, "")
		lines = append(lines, styleWarn.Bold(true).Render(fmt.Sprintf("  Warnings (%d):", len(m.warnings))))
		limit := len(m.warnings)
		if limit > 8 {
			limit = 8
		}
		for _, w := range m.warnings[:limit] {
			lines = append(lines, "    "+styleWarn.Render("⚠")+" "+w.ModKey+"/"+w.Slug+": "+truncate(w.Msg, 72))
		}
		if len(m.warnings) > limit {
			lines = append(lines, styleDim.Render(fmt.Sprintf("    … and %d more in %s", len(m.warnings)-limit, logDisplay)))
		}
	}

	if rebootRequired {
		lines = append(lines, "")
		reason := "kernel or core libraries updated"
		if firmwareReboot {
			reason = "kernel/core libs or staged firmware update pending"
		}
		lines = append(lines, styleErr.Bold(true).Render("  ⚠ Reboot required ("+reason+")"))
	}

	return styleSummaryBox.Render(strings.Join(lines, "\n")) + "\n"
}
