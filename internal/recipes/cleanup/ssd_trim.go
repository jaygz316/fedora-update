package cleanup

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/recipe"
)

// SSDTrim runs fstrim -av when --trim / update-all is active (or explicitly targeted).
func SSDTrim() recipe.Recipe {
	return recipe.Recipe{
		Module:      "cleanup",
		Slug:        "ssd-trim",
		Title:       "SSD TRIM (fstrim -av)",
		RequireTrim: true,
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if !rc.Opts.DoTrim && !rc.ExplicitTarget {
				return nil
			}
			rc.Log.Step("Storage: SSD TRIM (fstrim -av)")
			rc.Log.Info("(Note: TRIM on large Btrfs pools may take several minutes)")
			if err := rc.Exec.RunOrDry(ctx, "sudo", "fstrim", "-av"); err != nil {
				rc.Log.Warn("fstrim had issues, continuing...")
			}
			rc.Log.Ok("SSD trimmed.")
			return nil
		},
	}
}
