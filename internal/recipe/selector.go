package recipe

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/ui"
)

var queryAliases = map[string]string{
	"studio":          "android-studio-canary",
	"android-studio":  "android-studio-canary",
	"vscode":          "vscode-extensions",
	"code":            "vscode-extensions",
	"rust":            "rust-toolchain",
	"claude-cli":      "claude-code",
	"ollama":          "ollama-models",
	"agy":             "agy-cli",
	"herdr":           "herdr-cli",
	"hostlink-linux":  "hostlink",
	"hostlink-client": "hostlink",
	"hostlink-server": "hostlink",
}

func normalizeQuery(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}

// MatchByQuery finds matching recipes by alias, exact slug/id, or normalized substring.
func MatchByQuery(recipes []Recipe, q string) []Recipe {
	qLow := strings.ToLower(strings.TrimSpace(q))
	if qLow == "" {
		return nil
	}
	if alias, ok := queryAliases[qLow]; ok {
		qLow = alias
	}
	qNorm := normalizeQuery(qLow)

	// Pass 1: exact match on slug, normalized slug, or module/slug.
	for _, mod := range ModuleOrder {
		for _, r := range recipes {
			if r.Module != mod.Key {
				continue
			}
			slugLow := strings.ToLower(r.Slug)
			if slugLow == qLow || normalizeQuery(slugLow) == qNorm || strings.ToLower(r.ID()) == qLow {
				return []Recipe{r}
			}
		}
	}

	// Pass 2: substring match against normalized slug or title.
	var matches []Recipe
	for _, mod := range ModuleOrder {
		for _, r := range recipes {
			if r.Module != mod.Key {
				continue
			}
			if strings.Contains(normalizeQuery(r.Slug), qNorm) || strings.Contains(normalizeQuery(r.Title), qNorm) {
				matches = append(matches, r)
			}
		}
	}
	return matches
}

// ResolveAppQueries resolves --app queries into a deduplicated set of recipe IDs.
func ResolveAppQueries(recipes []Recipe, queries []string) (map[string]bool, error) {
	selected := make(map[string]bool)
	for _, q := range queries {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		matches := MatchByQuery(recipes, q)
		if len(matches) == 0 {
			return nil, fmt.Errorf("no app or recipe matching '%s'. Run 'update --app' to browse available targets", q)
		}
		for _, m := range matches {
			selected[m.ID()] = true
		}
	}
	return selected, nil
}

// ResolveForceTargets resolves --force=APPS queries into a deduplicated set of recipe IDs.
func ResolveForceTargets(recipes []Recipe, targets []string) map[string]bool {
	out := make(map[string]bool)
	for _, q := range targets {
		for _, m := range MatchByQuery(recipes, q) {
			out[m.ID()] = true
		}
	}
	return out
}

// SelectInteractively displays a tiered list ([RUNNING], [idle], [recipe]) using fzf or numbered prompt.
func SelectInteractively(recipes []Recipe, in io.Reader, out io.Writer) (map[string]bool, error) {
	type entry struct {
		recipe Recipe
		badge  string
	}
	snap := proc.TakeSnapshot()
	var running, idle, other []entry
	for _, mod := range ModuleOrder {
		for _, r := range recipes {
			if r.Module != mod.Key {
				continue
			}
			if r.RunningCheck != nil {
				if r.RunningCheck(snap) {
					running = append(running, entry{recipe: r, badge: ui.Yellow + "[RUNNING]" + ui.Reset})
				} else {
					idle = append(idle, entry{recipe: r, badge: ui.Green + "[idle]   " + ui.Reset})
				}
			} else {
				other = append(other, entry{recipe: r, badge: ui.Cyan + "[recipe] " + ui.Reset})
			}
		}
	}

	all := make([]entry, 0, len(running)+len(idle)+len(other))
	all = append(all, running...)
	all = append(all, idle...)
	all = append(all, other...)

	lines := make([]string, len(all))
	for i, e := range all {
		lines[i] = fmt.Sprintf("%2d) %-44s %s  (%s)", i+1, e.recipe.Title, e.badge, e.recipe.ID())
	}

	selected := make(map[string]bool)
	useFZF := os.Getenv("UPDATE_NO_FZF") != "1" &&
		term.IsTerminal(int(os.Stdin.Fd())) &&
		term.IsTerminal(int(os.Stdout.Fd()))
	if useFZF {
		if _, err := exec.LookPath("fzf"); err == nil {
			cmd := exec.Command("fzf",
				"--multi",
				"--ansi",
				"--height=~70%",
				"--layout=reverse",
				"--border=rounded",
				"--prompt=Force-Update App > ",
				"--header=↑/↓: Navigate  |  TAB: Select multiple  |  ENTER: Force-update  |  ESC: Cancel",
			)
			cmd.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
			cmd.Stderr = os.Stderr
			picked, err := cmd.Output()
			if err != nil {
				return nil, nil
			}
			for _, line := range strings.Split(string(picked), "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				idxStr, _, ok := strings.Cut(line, ")")
				if !ok {
					continue
				}
				n, err := strconv.Atoi(strings.TrimSpace(idxStr))
				if err == nil && n >= 1 && n <= len(all) {
					selected[all[n-1].recipe.ID()] = true
				}
			}
			return selected, nil
		}
	}

	_, _ = fmt.Fprintf(out, "\n%s%s============================================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
	_, _ = fmt.Fprintf(out, "%s%s       Select Application(s) / Recipe(s) to Force-Update    %s\n", ui.Bold, ui.Cyan, ui.Reset)
	_, _ = fmt.Fprintf(out, "%s%s============================================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
	for _, line := range lines {
		_, _ = fmt.Fprintln(out, line)
	}
	_, _ = fmt.Fprintf(out, "%s------------------------------------------------------------%s\n", ui.Cyan, ui.Reset)
	_, _ = fmt.Fprintf(out, "%sEnter number(s) or name(s) (e.g. 1, 1,3, rustdesk) [q to quit]: %s", ui.Bold, ui.Reset)

	reader := bufio.NewReader(in)
	reply, err := reader.ReadString('\n')
	if err != nil && len(reply) == 0 {
		return nil, nil
	}
	reply = strings.TrimSpace(reply)
	low := strings.ToLower(reply)
	if reply == "" || low == "q" || low == "quit" {
		return nil, nil
	}

	var queries []string
	tokens := strings.FieldsFunc(reply, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if n, err := strconv.Atoi(tok); err == nil && n >= 1 && n <= len(all) {
			selected[all[n-1].recipe.ID()] = true
		} else {
			queries = append(queries, tok)
		}
	}
	if len(queries) > 0 {
		more, err := ResolveAppQueries(recipes, queries)
		if err != nil {
			return nil, err
		}
		for id := range more {
			selected[id] = true
		}
	}
	return selected, nil
}

// ShouldRunModule reports whether module key k should execute under opts and selected.
func ShouldRunModule(k string, opts cli.Options, selected map[string]bool, recipes []Recipe) bool {
	if len(selected) > 0 {
		for _, r := range recipes {
			if r.Module == k && selected[r.ID()] {
				return true
			}
		}
		return false
	}
	if opts.OnlyModule != "" && opts.OnlyModule != k {
		return false
	}
	for _, sk := range opts.SkipModules {
		if sk == k {
			return false
		}
	}
	return true
}

// ActiveRecipes returns the ordered recipes belonging to mod that will run.
func ActiveRecipes(recipes []Recipe, mod string, opts cli.Options, selected map[string]bool, includeBootstrap bool) []Recipe {
	if !ShouldRunModule(mod, opts, selected, recipes) {
		return nil
	}
	var out []Recipe
	for _, r := range recipes {
		if r.Module != mod {
			continue
		}
		if len(selected) > 0 {
			if !selected[r.ID()] {
				continue
			}
		} else if r.RequireTrim && !opts.DoTrim {
			continue
		}
		if mod == "core" && !includeBootstrap && r.Bootstrap {
			continue
		}
		out = append(out, r)
	}
	return out
}

// ComputeTotalSteps counts the total number of steps that will execute in this run.
func ComputeTotalSteps(recipes []Recipe, opts cli.Options, selected map[string]bool) int {
	total := 0
	for _, mod := range ModuleOrder {
		total += len(ActiveRecipes(recipes, mod.Key, opts, selected, true))
	}
	return total
}
