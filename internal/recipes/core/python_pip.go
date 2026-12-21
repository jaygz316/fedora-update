package core

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/recipe"
)

// PythonPip ensures python3-pip is installed and upgraded.
func PythonPip() recipe.Recipe {
	return recipe.Recipe{
		Module:    "core",
		Slug:      "python-pip",
		Title:     "Python 3 & pip",
		Bootstrap: true,
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Python 3 & pip")
			hasPip := func() bool {
				vers, err := installedPythonVersions(ctx, rc, []string{"pip"})
				return err == nil && vers["pip"] != ""
			}
			pipOK := hasPip()
			if !pipOK {
				rc.Log.Bootstrap("Installing python3-pip...")
				if err := rc.Exec.RunOrDry(ctx, "sudo", "dnf", "install", "-y", "python3-pip"); err != nil {
					_ = rc.Exec.RunOrDry(ctx, "python3", "-m", "ensurepip", "--user")
				}
				pipOK = hasPip()
			}
			if pipOK {
				if rc.Opts.DryRun {
					_ = rc.Exec.RunSilentLog(ctx, "python3", "-m", "pip", "install", "--user", "--upgrade", "pip")
					rc.Log.Ok("pip up to date.")
					return nil
				}
				needUpgrade, installed := pythonPackagesNeedUpgrade(ctx, rc, []string{"pip"})
				if !needUpgrade {
					rc.Log.Ok("pip up to date (" + installed["pip"] + ").")
					return nil
				}
				_ = rc.Exec.RunSilentLog(ctx, "python3", "-m", "pip", "install", "--user", "--upgrade", "pip")
				rc.Log.Ok("pip up to date.")
			} else {
				rc.Log.Warn("pip installation could not be completed.")
			}
			return nil
		},
	}
}
