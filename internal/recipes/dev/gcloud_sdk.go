package dev

import (
	"context"
	"os"
	"path/filepath"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// GCloudSDK updates Google Cloud SDK components when installed under ~/google-cloud-sdk.
func GCloudSDK() recipe.Recipe {
	return recipe.Recipe{
		Module: "dev",
		Slug:   "gcloud-sdk",
		Title:  "Google Cloud SDK components",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			info, err := os.Stat(filepath.Join(rc.HomeDir, "google-cloud-sdk"))
			_, hasBin := execx.LookPath("gcloud")
			if err != nil || !info.IsDir() || !hasBin {
				rc.Log.SkipStep("Google Cloud SDK", "not installed")
				return nil
			}
			rc.Log.Step("Dev: Google Cloud SDK components")
			rc.Log.Action("Checking Google Cloud SDK components...")
			if err := rc.Exec.RunSilentLog(ctx, "gcloud", "components", "update", "--quiet"); err != nil {
				rc.Log.Warn("gcloud update had issues, continuing...")
			}
			rc.Log.Ok("Google Cloud SDK updated.")
			return nil
		},
	}
}
