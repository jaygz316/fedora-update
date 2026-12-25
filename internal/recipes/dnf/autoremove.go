package dnf

import (
	"context"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
)

// Autoremove removes unused DNF dependencies.
func Autoremove() recipe.Recipe {
	return recipe.Recipe{
		Module: "dnf",
		Slug:   "autoremove",
		Title:  "Removing unused DNF dependencies",
		After:  "upgrade",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("dnf"); !ok {
				rc.Log.SkipStep("DNF Autoremove", "dnf not found")
				return nil
			}
			rc.Log.Step("System: Removing unused DNF dependencies")
			if rc.Opts.DryRun {
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "autoremove", "-y")
				return nil
			}
			rc.Log.Action("Checking for unused DNF dependencies...")
			matched := false
			nothingToDo := false
			_, err := rc.Exec.StreamLines(ctx, "sudo", []string{"dnf", "autoremove", "-y"}, nil, func(line string) {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" {
					return
				}
				isBracketRemove := reDNFBracketRow.MatchString(line) && strings.Contains(trimmed, "Removing ")
				if isBracketRemove || util.ContainsAny(trimmed, "Removing:", "Freed space", "Nothing to do", "Complete") {
					matched = true
					if strings.Contains(trimmed, "Nothing to do") {
						nothingToDo = true
					}
					if m := reDNFBracketRow.FindStringSubmatch(line); len(m) == 6 {
						desc := strings.TrimSpace(m[3])
						rc.Log.Progress("[" + m[1] + "/" + m[2] + "] " + desc)
						if m[4] == "100%" {
							rc.Log.Print("  [" + m[1] + "/" + m[2] + "] " + desc + "\n")
							return
						}
						rc.Log.LogOnly(line + "\n")
						return
					}
					rc.Log.Progress(trimmed)
					rc.Log.Print("  " + trimmed + "\n")
					return
				}
				rc.Log.LogOnly(line + "\n")
			})
			if err != nil && !matched {
				rc.Log.Warn("DNF autoremove had issues, continuing...")
				return nil
			}
			if err == nil {
				if nothingToDo {
					rc.Log.Ok("No unused DNF dependencies.")
				} else {
					rc.Log.Ok("DNF autoremove complete.")
				}
			}
			return nil
		},
	}
}
