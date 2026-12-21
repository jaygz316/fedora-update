package ai

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// LMStudio updates LM Studio runtime extensions when lms is installed.
func LMStudio() recipe.Recipe {
	return recipe.Recipe{
		Module: "ai",
		Slug:   "lm-studio",
		Title:  "LM Studio Runtime Extensions",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("lms"); !ok {
				rc.Log.SkipStep("LM Studio", "not installed")
				return nil
			}
			rc.Log.Step("AI: LM Studio Runtime Extensions")
			rc.Log.Action("Checking LM Studio runtimes...")
			if err := rc.Exec.RunSilentLog(ctx, "lms", "runtime", "update", "-y", "--all"); err != nil {
				rc.Log.Warn("LM Studio update had issues, continuing...")
			}
			return nil
		},
	}
}
