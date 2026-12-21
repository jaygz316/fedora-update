package core

import (
	"context"
	"os"
	"path/filepath"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// AndroidSDK installs Android commandlinetools if missing or updates via android CLI.
func AndroidSDK() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "android-sdk",
		Title:  "Android CLI & SDK Tools",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Android CLI & SDK Tools")
			androidSDKDir := filepath.Join(rc.HomeDir, "Android", "Sdk")
			_, hasAndroid := execx.LookPath("android")
			cmdlineDir := filepath.Join(androidSDKDir, "cmdline-tools")
			_, hasCmdline := os.Stat(cmdlineDir)

			if !hasAndroid && hasCmdline != nil {
				rc.Log.Bootstrap("Installing Android SDK Command-line Tools...")
				if rc.Opts.DryRun {
					rc.Log.DryRun("Would download and install Android SDK commandlinetools.")
					return nil
				}
				_ = os.MkdirAll(cmdlineDir, 0o755)
				tmpDir, err := os.MkdirTemp("", "android-cmdline-*")
				if err != nil {
					return err
				}
				defer func() { _ = os.RemoveAll(tmpDir) }()
				zipPath := filepath.Join(tmpDir, "cmdline.zip")
				const url = "https://dl.google.com/android/repository/commandlinetools-linux-11076708_latest.zip"
				if err := netx.FastDownload(ctx, rc.Log.LogWriter(), url, zipPath); err != nil {
					rc.Log.Warn("Failed to download Android commandlinetools.")
					return nil
				}
				if err := rc.Exec.RunSilentLog(ctx, "unzip", "-q", zipPath, "-d", tmpDir); err != nil {
					rc.Log.Warn("Failed to extract Android commandlinetools.")
					return nil
				}
				latestDir := filepath.Join(cmdlineDir, "latest")
				_ = os.RemoveAll(latestDir)
				if err := os.Rename(filepath.Join(tmpDir, "cmdline-tools"), latestDir); err != nil {
					rc.Log.Warn("Failed to move Android commandlinetools into place.")
					return nil
				}
				localBin := filepath.Join(rc.HomeDir, ".local", "bin")
				_ = os.MkdirAll(localBin, 0o755)
				wrapper := `#!/usr/bin/env bash
export ANDROID_HOME="$HOME/Android/Sdk"
export ANDROID_SDK_ROOT="$HOME/Android/Sdk"
exec "$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager" "$@"
`
				_ = os.WriteFile(filepath.Join(localBin, "android"), []byte(wrapper), 0o755)
				rc.Log.Ok("Android SDK Command-line Tools installed.")
				return nil
			}

			if hasAndroid {
				_ = rc.Exec.RunSilentLog(ctx, "android", "update")
				rc.Log.Ok("Android CLI up to date.")
			}
			return nil
		},
	}
}
