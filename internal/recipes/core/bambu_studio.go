package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

var reUbuntu24 = regexp.MustCompile(`(ubuntu|ubu)24`)

// BambuStudio tracks beta & stable AppImage releases (preferring Fedora over Ubuntu 24.04) via AppManager.
func BambuStudio() recipe.Recipe {
	return recipe.Recipe{
		Module:       "core",
		Slug:         "bambu-studio",
		Title:        "Bambu Studio (Beta/Latest AppImage)",
		RunningCheck: func(s proc.Snapshot) bool { return len(proc.BambuStudioPIDsFrom(s)) > 0 },
		Run: func(ctx context.Context, rc *recipe.Context) error {
			appPath := filepath.Join(rc.HomeDir, "Applications", "BambuStudio")
			desktopFile := filepath.Join(rc.HomeDir, ".local", "share", "applications", "BambuStudio.desktop")
			appMgrDB := filepath.Join(rc.HomeDir, ".local", "share", "app-manager", "installations.json")

			fi, statErr := os.Stat(appPath)
			isExec := statErr == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
			_, hasBin := execx.LookPath("bambustudio")
			if !isExec && !hasBin {
				rc.Log.SkipStep("Bambu Studio", "not installed")
				return nil
			}

			rc.Log.Step("Core: Bambu Studio (Beta/Latest AppImage)")
			rc.Log.Action("Checking Bambu Studio version (including prereleases)...")

			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would check Bambu Studio prereleases/releases and update AppImage if newer.")
				return nil
			}

			currentVer := readDesktopKey(desktopFile, "X-AppImage-Version")
			currentSrc := ""
			if dbVer, dbSrc := readAppMgrBambu(appMgrDB); dbVer != "" || dbSrc != "" {
				if currentVer == "" {
					currentVer = dbVer
				}
				currentSrc = dbSrc
			}

			releases, err := netx.ListGitHubReleases(ctx, "bambulab/BambuStudio", 10)
			if err != nil || len(releases) == 0 {
				rc.Log.Warn("Unable to query Bambu Studio releases from GitHub; continuing...")
				return nil
			}

			var latestTag, latestChannel, assetName, assetURL string
			for _, rel := range releases {
				if rel.Draft {
					continue
				}
				var fedoraName, fedoraURL, ubuName, ubuURL string
				for _, a := range rel.Assets {
					low := strings.ToLower(a.Name)
					dl := a.DownloadURL()
					if !strings.HasSuffix(low, ".appimage") || dl == "" {
						continue
					}
					if strings.Contains(low, "fedora") && fedoraName == "" {
						fedoraName, fedoraURL = a.Name, dl
					} else if reUbuntu24.MatchString(low) && ubuName == "" {
						ubuName, ubuURL = a.Name, dl
					}
				}
				if fedoraName != "" {
					assetName, assetURL = fedoraName, fedoraURL
				} else if ubuName != "" {
					assetName, assetURL = ubuName, ubuURL
				}
				if assetName != "" {
					latestTag = rel.Tag()
					if rel.Prerelease {
						latestChannel = "beta"
					} else {
						latestChannel = "stable"
					}
					break
				}
			}

			if assetName == "" {
				rc.Log.Warn("No compatible Fedora/Ubuntu 24.04 AppImage found in recent Bambu Studio releases; continuing...")
				return nil
			}

			latestVer := strings.TrimPrefix(latestTag, "v")
			lowSrc := strings.ToLower(currentSrc)
			needsVariantFix := strings.Contains(lowSrc, "ubuntu22") || strings.Contains(lowSrc, "ubu22")

			if currentVer != "" && currentVer == latestVer && !needsVariantFix {
				rc.Log.Ok("Bambu Studio up to date (" + currentVer + ", " + latestChannel + ").")
				return nil
			}

			curDisp := currentVer
			if curDisp == "" {
				curDisp = "none"
			}
			desc := curDisp + " -> " + latestVer + " (" + latestChannel + ")"
			if needsVariantFix {
				desc = curDisp + " [ubuntu22] -> " + latestVer + " (" + assetName + ")"
			}

			if proc.IsRunning(proc.BambuStudioPIDs) && !rc.Force {
				rc.Log.Skip("Bambu Studio is running; update (" + desc + ") is available (use --force to update).")
				return nil
			}

			rc.Log.Info("Updating Bambu Studio (" + desc + ")...")
			rc.Log.Action("Downloading " + assetName + "...")
			tmpDir, err := os.MkdirTemp("", "bambu-studio-update-*")
			if err != nil {
				return err
			}
			defer func() { _ = os.RemoveAll(tmpDir) }()
			appimageFile := filepath.Join(tmpDir, assetName)
			if err := netx.FastDownload(ctx, rc.Log.LogWriter(), assetURL, appimageFile); err != nil {
				rc.Log.Warn("Failed to download Bambu Studio AppImage from " + assetURL + "; continuing...")
				return err
			}
			_ = os.Chmod(appimageFile, 0o755)

			wasRunning := false
			if proc.IsRunning(proc.BambuStudioPIDs) {
				wasRunning = true
				stopped, serr := proc.SafeStop(ctx, rc.Log, rc.Opts.DryRun, "Bambu Studio", proc.BambuStudioPIDs)
				if serr != nil || !stopped {
					return nil
				}
			}

			installedOK := false
			if appMgr := findAppManager(rc.HomeDir); appMgr != "" {
				rc.Log.Action("Installing via AppManager...")
				if err := rc.Exec.Run(ctx, appMgr, "install", appimageFile); err == nil {
					installedOK = true
					disableAppMgrBambuUpdates(appMgrDB)
					stripDesktopKey(desktopFile, "X-AppImage-UpdateURL=")
				} else {
					rc.Log.Warn("AppManager install returned non-zero; falling back to direct AppImage swap...")
				}
			}

			if !installedOK {
				_ = os.MkdirAll(filepath.Dir(appPath), 0o755)
				if err := os.Rename(appimageFile, appPath); err != nil {
					if data, rerr := os.ReadFile(appimageFile); rerr == nil {
						_ = os.WriteFile(appPath, data, 0o755)
					}
				}
				_ = os.Chmod(appPath, 0o755)
				upsertDesktopKey(desktopFile, "X-AppImage-Version", latestVer)
			}

			rc.Log.Ok("Bambu Studio updated to " + latestVer + " (" + latestChannel + ").")
			if wasRunning {
				proc.Restart(ctx, rc.Log, rc.Opts.DryRun, rc.LogFilePath, "Bambu Studio", "BambuStudio", appPath, proc.BambuStudioPIDs)
			}
			return nil
		},
	}
}

func readDesktopKey(path, key string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	prefix := key + "="
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

func stripDesktopKey(path, prefix string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var kept []string
	changed := false
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, prefix) {
			changed = true
			continue
		}
		kept = append(kept, line)
	}
	if changed {
		_ = os.WriteFile(path, []byte(strings.Join(kept, "\n")), 0o644)
	}
}

func upsertDesktopKey(path, key, value string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	prefix := key + "="
	lines := strings.Split(string(b), "\n")
	found := false
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) {
			lines[i] = prefix + value
			found = true
			break
		}
	}
	if !found {
		lines = append(lines, prefix+value)
	}
	_ = os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
}

func readAppMgrBambu(dbPath string) (version, sourcePath string) {
	b, err := os.ReadFile(dbPath)
	if err != nil {
		return "", ""
	}
	var doc struct {
		Installations []struct {
			Name       string `json:"name"`
			Version    string `json:"version"`
			SourcePath string `json:"source_path"`
		} `json:"installations"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return "", ""
	}
	for _, item := range doc.Installations {
		if item.Name == "BambuStudio" {
			return item.Version, item.SourcePath
		}
	}
	return "", ""
}

func disableAppMgrBambuUpdates(dbPath string) {
	b, err := os.ReadFile(dbPath)
	if err != nil {
		return
	}
	var doc map[string]any
	if json.Unmarshal(b, &doc) != nil {
		return
	}
	list, ok := doc["installations"].([]any)
	if !ok {
		return
	}
	changed := false
	for _, raw := range list {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if name, _ := item["name"].(string); name == "BambuStudio" {
			item["updates_enabled"] = false
			item["original_update_link"] = ""
			changed = true
		}
	}
	if changed {
		if out, err := json.MarshalIndent(doc, "", "  "); err == nil {
			_ = os.WriteFile(dbPath, out, 0o644)
		}
	}
}
