package cleanup

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/recipe"
)

// JournalVacuum trims systemd journal logs to 14 days / 500MB.
func JournalVacuum() recipe.Recipe {
	return recipe.Recipe{
		Module: "cleanup",
		Slug:   "journal-vacuum",
		Title:  "System journal vacuum (14d / 500MB)",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Cleanup: System journal vacuum (14d / 500MB)")
			if rc.Opts.DryRun {
				_ = rc.Exec.RunOrDry(ctx, "sudo", "journalctl", "--vacuum-time=14d", "--vacuum-size=500M")
			} else {
				_, err := rc.Exec.StreamLines(ctx, "sudo", []string{"journalctl", "--vacuum-time=14d", "--vacuum-size=500M"}, nil, func(line string) {
					rc.Log.Print("  " + line + "\n")
				})
				if err != nil {
					rc.Log.Warn("Journal vacuum had issues, continuing...")
				}
			}
			rc.Log.Ok("System logs vacuumed.")
			return nil
		},
	}
}
