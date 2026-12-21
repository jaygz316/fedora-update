package dnf

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

var errFoundRPM = errors.New("found cached rpm")

func hasCachedRPMs() bool {
	for _, root := range []string{"/var/cache/libdnf5", "/var/cache/dnf"} {
		err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".rpm") {
				return errFoundRPM
			}
			return nil
		})
		if errors.Is(err, errFoundRPM) {
			return true
		}
	}
	return false
}

// Clean clears cached DNF RPM packages.
func Clean() recipe.Recipe {
	return recipe.Recipe{
		Module: "dnf",
		Slug:   "clean",
		Title:  "Cleaning DNF package cache",
		After:  "autoremove",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("dnf"); !ok {
				rc.Log.SkipStep("DNF Cache Clean", "dnf not found")
				return nil
			}
			rc.Log.Step("System: Cleaning DNF package cache")
			if !rc.Opts.DryRun && !rc.State.DNFChanged.Load() && !rc.ExplicitTarget && !hasCachedRPMs() {
				rc.Log.Ok("DNF complete (package cache already clean).")
				return nil
			}
			_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "clean", "packages", "-y")
			rc.Log.Ok("DNF complete.")
			return nil
		},
	}
}
