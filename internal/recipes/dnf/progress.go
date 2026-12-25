package dnf

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jaygz316/fedora-update/internal/recipes/util"
	"github.com/jaygz316/fedora-update/internal/ui"
)

type dnfPhase int

const (
	phaseInit dnfPhase = iota
	phaseRepos
	phaseSummary
	phaseDownload
	phaseTransaction
	phaseDone
)

var (
	reDNFTableRow    = regexp.MustCompile(`^\s*(.+?)\s+(\d+%)\s*\|(.*)$`)
	reDNFBracketRow  = regexp.MustCompile(`^\s*\[\s*(\d+)/(\d+)\]\s+(.+?)\s+(\d+%)\s*\|(.*)$`)
	reDNFBracketText = regexp.MustCompile(`^\s*\[\s*(\d+)/(\d+)\]\s+(.+?)\s*$`)
	reDNF4Download   = regexp.MustCompile(`^\s*\((\d+)/(\d+)\):\s+(.+?)\s*$`)
	reDNFSummaryCnt  = regexp.MustCompile(`^\s*(Installing|Upgrading|Removing|Replacing|Downgrading):\s+(\d+)\s+packages?\s*$`)
)

type dnfProgress struct {
	log            *ui.Logger
	phase          dnfPhase
	reposLoaded    int
	seenRepos      map[string]bool
	installCount   int
	upgradeCount   int
	removeCount    int
	downgradeCount int
	downloadSize   string
	changed        bool
	nothingToDo    bool
}

func newDNFProgress(log *ui.Logger) *dnfProgress {
	return &dnfProgress{
		log:       log,
		seenRepos: make(map[string]bool),
	}
}

func (p *dnfProgress) Changed() bool     { return p.changed }
func (p *dnfProgress) NothingToDo() bool { return p.nothingToDo }

func (p *dnfProgress) Summary() string {
	if p.nothingToDo && !p.changed {
		return "All DNF packages up to date."
	}
	plan := p.planSummary(true)
	if plan != "" {
		return fmt.Sprintf("DNF upgrade complete (%s).", plan)
	}
	if p.changed {
		return "DNF upgrade complete."
	}
	return "All DNF packages up to date."
}

func (p *dnfProgress) planSummary(pastTense bool) string {
	var parts []string
	add := func(n int, present, past string) {
		if n <= 0 {
			return
		}
		if pastTense {
			parts = append(parts, fmt.Sprintf("%d %s", n, past))
		} else {
			parts = append(parts, fmt.Sprintf("%d %s", n, present))
		}
	}
	add(p.upgradeCount, "upgrading", "upgraded")
	add(p.installCount, "installing", "installed")
	add(p.removeCount, "removing", "removed")
	add(p.downgradeCount, "downgrading", "downgraded")
	return strings.Join(parts, ", ")
}

func (p *dnfProgress) Feed(line string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}
	printed := p.handleLine(line, trimmed)
	if !printed {
		p.log.LogOnly(line + "\n")
	}
}

func (p *dnfProgress) handleLine(raw, trimmed string) bool {
	// 1. Real errors first (do not match bare "Error" inside package names like perl-Error).
	if isDNFErrorLine(trimmed) {
		p.log.Printf("  %s%s%s\n", ui.Red, trimmed, ui.Reset)
		p.log.Progress("DNF error: " + trimmed)
		return true
	}

	// 2. Completion and no-op markers.
	if strings.Contains(trimmed, "Nothing to do") {
		p.nothingToDo = true
		p.phase = phaseDone
		p.log.Printf("  %s%s%s\n", ui.Green, trimmed, ui.Reset)
		p.log.Progress("Nothing to do — packages up to date")
		return true
	}
	if strings.Contains(trimmed, "Complete!") {
		p.phase = phaseDone
		p.log.Printf("  %s%s%s\n", ui.Green, trimmed, ui.Reset)
		p.log.Progress("DNF transaction complete")
		return true
	}
	if strings.Contains(trimmed, "Dependencies resolved") {
		p.log.Printf("  %s%s%s\n", ui.Green, trimmed, ui.Reset)
		p.log.Progress("Dependencies resolved")
		return true
	}

	// 3. Phase headers.
	switch {
	case strings.HasPrefix(trimmed, "Updating and loading repositories"):
		p.phase = phaseRepos
		p.log.Action("Updating and loading DNF repositories...")
		return true
	case strings.HasPrefix(trimmed, "Last metadata expiration check:"):
		p.log.Progress(trimmed)
		return false
	case strings.HasPrefix(trimmed, "Repositories loaded"):
		p.phase = phaseSummary
		if p.reposLoaded > 0 {
			p.log.Action(fmt.Sprintf("Repositories loaded (%d refreshed); resolving updates...", p.reposLoaded))
		} else {
			p.log.Action("Repositories loaded; resolving updates...")
		}
		return true
	case strings.HasPrefix(trimmed, "Transaction Summary"):
		p.phase = phaseSummary
		p.log.Printf("  %s%s%s\n", ui.Bold+ui.Cyan, trimmed, ui.Reset)
		return true
	case strings.HasPrefix(trimmed, "Total size of inbound packages") || strings.HasPrefix(trimmed, "Total download size"):
		p.downloadSize = trimmed
		p.changed = true
		p.log.Printf("  %s%s%s\n", ui.Bold, trimmed, ui.Reset)
		p.log.Progress(trimmed)
		return true
	case strings.HasPrefix(trimmed, "Downloading Packages"):
		p.phase = phaseDownload
		p.log.Action("Downloading packages...")
		return true
	case strings.Contains(trimmed, "Running transaction"):
		p.phase = phaseTransaction
		p.changed = true
		p.log.Action("Applying package updates (running RPM transaction)...")
		return true
	}

	// 4. Scriptlets and system hooks.
	if isDNFHookLine(trimmed) {
		cleanHook := strings.TrimPrefix(trimmed, ">>> ")
		p.log.Printf("  %s--> [system hook] %s%s\n", ui.Yellow, cleanHook, ui.Reset)
		p.log.Progress("Hook: " + cleanHook)
		return true
	}

	// 5. Repository metadata progress.
	if p.phase == phaseRepos {
		if m := reDNFTableRow.FindStringSubmatch(raw); len(m) == 4 {
			repo := strings.TrimSpace(m[1])
			pct := m[2]
			if !p.seenRepos[repo] {
				p.seenRepos[repo] = true
				p.reposLoaded++
			}
			p.log.Progress(fmt.Sprintf("Repo (%d): %s", p.reposLoaded, repo))
			if pct == "100%" {
				p.log.Printf("  %s... [repo %d] %s%s\n", ui.Cyan, p.reposLoaded, repo, ui.Reset)
				return true
			}
			return false
		}
	}

	// 6. Transaction summary package counts.
	if m := reDNFSummaryCnt.FindStringSubmatch(raw); len(m) == 3 {
		action := m[1]
		n, _ := strconv.Atoi(m[2])
		p.changed = true
		switch action {
		case "Installing":
			p.installCount = n
		case "Upgrading":
			p.upgradeCount = n
		case "Removing":
			p.removeCount = n
		case "Downgrading":
			p.downgradeCount = n
		}
		p.log.Printf("  %s%s%s\n", ui.Cyan, trimmed, ui.Reset)
		if action != "Replacing" {
			if plan := p.planSummary(false); plan != "" {
				p.log.Progress("Plan: " + plan)
			}
		}
		return true
	}

	// 6b. Unbracketed download summary row (e.g. "Total  100% | 40.0 MiB/s | 485.0 MiB | 00m12s").
	if p.phase == phaseDownload {
		if m := reDNFTableRow.FindStringSubmatch(raw); len(m) == 4 && strings.EqualFold(strings.TrimSpace(m[1]), "Total") {
			stats := compactPipeStats(m[3])
			p.changed = true
			p.log.Printf("  %s%s%s\n", ui.Bold, trimmed, ui.Reset)
			if stats != "" {
				p.log.Action(fmt.Sprintf("Downloads complete (%s); preparing transaction...", stats))
			} else {
				p.log.Action("Downloads complete; preparing transaction...")
			}
			return true
		}
	}

	// 7. Bracketed DNF5 rows: downloads before phaseTransaction, RPM steps during phaseTransaction.
	if m := reDNFBracketRow.FindStringSubmatch(raw); len(m) == 6 {
		cur, tot, target, pct, rest := m[1], m[2], strings.TrimSpace(m[3]), m[4], m[5]
		stats := compactPipeStats(rest)
		p.changed = true
		if p.phase < phaseTransaction {
			p.phase = phaseDownload
			if strings.EqualFold(target, "Total") {
				p.log.Printf("  %s%s%s\n", ui.Bold, trimmed, ui.Reset)
				if stats != "" {
					p.log.Action(fmt.Sprintf("Downloads complete (%s); preparing transaction...", stats))
				} else {
					p.log.Action("Downloads complete; preparing transaction...")
				}
				return true
			}
			if stats != "" {
				p.log.Progress(fmt.Sprintf("Downloading [%s/%s] %s (%s)", cur, tot, target, stats))
			} else {
				p.log.Progress(fmt.Sprintf("Downloading [%s/%s] %s", cur, tot, target))
			}
			if pct == "100%" {
				if stats != "" {
					p.log.Printf("  %s-->%s [%s/%s] Downloaded %s (%s)\n", ui.Cyan, ui.Reset, cur, tot, target, stats)
				} else {
					p.log.Printf("  %s-->%s [%s/%s] Downloaded %s\n", ui.Cyan, ui.Reset, cur, tot, target)
				}
				return true
			}
			return false
		}
		p.log.Progress(fmt.Sprintf("[%s/%s] %s", cur, tot, target))
		if pct == "100%" {
			p.log.Printf("  %s-->%s [%s/%s] %s\n", ui.Cyan, ui.Reset, cur, tot, target)
			return true
		}
		return false
	}

	if p.phase == phaseTransaction {
		if m := reDNFBracketText.FindStringSubmatch(raw); len(m) == 4 {
			cur, tot, desc := m[1], m[2], strings.TrimSpace(m[3])
			p.log.Progress(fmt.Sprintf("[%s/%s] %s", cur, tot, desc))
			p.log.Printf("  %s-->%s [%s/%s] %s\n", ui.Cyan, ui.Reset, cur, tot, desc)
			return true
		}
	}

	// 8. DNF4 download lines: "(1/5): pkg.rpm  1.2 MB/s | 3.4 MB  00:02"
	if p.phase < phaseTransaction {
		if m := reDNF4Download.FindStringSubmatch(raw); len(m) == 4 {
			cur, tot, rest := m[1], m[2], m[3]
			p.changed = true
			p.phase = phaseDownload
			p.log.Progress(fmt.Sprintf("Downloading (%s/%s): %s", cur, tot, rest))
			p.log.Printf("  %s-->%s (%s/%s) %s\n", ui.Cyan, ui.Reset, cur, tot, rest)
			return true
		}
	}

	// 9. DNF4 transaction lines.
	if util.ContainsAny(trimmed, "Preparing        :", "Upgrading        :", "Installing       :", "Cleanup          :", "Erasing          :", "Reinstalling     :") {
		p.changed = true
		p.phase = phaseTransaction
		p.log.Progress(trimmed)
		p.log.Printf("  %s-->%s %s\n", ui.Cyan, ui.Reset, trimmed)
		return true
	}

	// 10. Section headers from the transaction table (Upgrading:, Installing:, Removing:, etc.).
	switch trimmed {
	case "Upgrading:", "Installing:", "Removing:", "Replacing:", "Downgrading:", "Removing dependent packages:", "Removing unused dependencies:":
		p.changed = true
		p.log.Printf("  %s%s%s\n", ui.Cyan, trimmed, ui.Reset)
		return true
	}

	return false
}

func compactPipeStats(rest string) string {
	var parts []string
	for _, seg := range strings.Split(rest, "|") {
		s := strings.TrimSpace(seg)
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) >= 2 {
		return parts[0] + ", " + parts[1]
	}
	return strings.Join(parts, ", ")
}

func isDNFHookLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, ">>> Running ") || strings.HasPrefix(trimmed, ">>> Finished ") {
		return true
	}
	return util.ContainsAny(trimmed, "Running scriptlet", "akmods", "dracut", "dkms", "kernel-install", "grub2-mkconfig")
}

func isDNFErrorLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "Error") || strings.Contains(trimmed, "Error:") {
		return true
	}
	if strings.HasPrefix(trimmed, "Problem ") || strings.HasPrefix(trimmed, "Problem:") {
		return true
	}
	return util.ContainsAny(trimmed, "Transaction failed", "conflicts with", "wrong key", "Failed to download", "GPG check FAILED")
}
