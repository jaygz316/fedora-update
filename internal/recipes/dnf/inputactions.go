package dnf

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/util"
	"github.com/jaygz316/fedora-update/internal/ui"
)

var reKWinABI = regexp.MustCompile(`org\.kde\.kwin\.EffectPluginFactory([0-9.]+)`)

// InputActions checks KWin ABI & upstream commits for ctl/kwin/overlay, rebuilds when needed,
// enables kwin_gestures in kwinrc, and reloads the live KWin effect.
func InputActions() recipe.Recipe {
	return recipe.Recipe{
		Module: "dnf",
		Slug:   "inputactions",
		Title:  "Updating & enabling InputActions (KWin)",
		After:  "upgrade",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			dataHome := os.Getenv("XDG_DATA_HOME")
			if dataHome == "" {
				dataHome = filepath.Join(rc.HomeDir, ".local", "share")
			}
			installerDir := filepath.Join(dataHome, "inputactions-installer")
			const pluginSO = "/usr/lib64/qt6/plugins/kwin/effects/plugins/kwin_gestures.so"
			const effectName = "kwin_gestures"
			const installerURL = "https://raw.githubusercontent.com/InputActions/installer/refs/heads/main/install.sh"

			if _, ok := execx.LookPath("kwin_wayland"); !ok {
				rc.Log.SkipStep("InputActions (KWin)", "KWin not installed")
				return nil
			}
			_, instErr := os.Stat(installerDir)
			_, soErr := os.Stat(pluginSO)
			if instErr != nil && soErr != nil && !rc.ExplicitTarget {
				rc.Log.SkipStep("InputActions (KWin)", "not installed")
				return nil
			}

			rc.Log.Step("System: Updating & enabling InputActions (KWin)")
			if rc.Opts.DryRun {
				rc.Log.Info("[DRY-RUN] Would check KWin ABI & InputActions upstream commits, run install.sh --ctl --kwin --overlay --latest if needed, and enable " + effectName + " in KWin.")
				return nil
			}

			kwinBytes, _ := rc.Exec.Output(ctx, "rpm", "-q", "--qf", "%{VERSION}", "kwin")
			kwinVer := strings.TrimSpace(string(kwinBytes))
			pluginVer := scanKWinABI(pluginSO)

			needRebuild := false
			reason := ""
			switch {
			case rc.ExplicitTarget:
				needRebuild = true
				reason = "explicitly targeted force rebuild"
			case soErr != nil:
				needRebuild = true
				reason = "plugin missing"
			case kwinVer != "" && pluginVer != kwinVer:
				needRebuild = true
				pDisp := pluginVer
				if pDisp == "" {
					pDisp = "unknown"
				}
				reason = fmt.Sprintf("KWin ABI mismatch (plugin=%s, kwin=%s)", pDisp, kwinVer)
			default:
				repos := []string{"ctl", "kwin", "overlay"}
				for _, r := range repos {
					if fi, err := os.Stat(filepath.Join(installerDir, r, ".git")); err != nil || !fi.IsDir() {
						needRebuild = true
						reason = "missing " + r + " checkout"
						break
					}
				}
				if !needRebuild {
					remoteSHAs := make([]string, len(repos))
					var wg sync.WaitGroup
					for i, r := range repos {
						wg.Add(1)
						go func(idx int, repo string) {
							defer wg.Done()
							cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
							defer cancel()
							out, err := rc.Exec.Output(cctx, "git", "-C", filepath.Join(installerDir, repo), "ls-remote", "origin", "refs/heads/main")
							if err == nil {
								fields := strings.Fields(string(out))
								if len(fields) > 0 {
									remoteSHAs[idx] = fields[0]
								}
							}
						}(i, r)
					}
					wg.Wait()

					for i, r := range repos {
						localOut, _ := rc.Exec.Output(ctx, "git", "-C", filepath.Join(installerDir, r), "rev-parse", "HEAD")
						localSHA := strings.TrimSpace(string(localOut))
						remoteSHA := remoteSHAs[i]
						if remoteSHA != "" && localSHA != remoteSHA {
							needRebuild = true
							reason = fmt.Sprintf("upstream update in %s (%s -> %s)", r, util.ShortSHA(localSHA), util.ShortSHA(remoteSHA))
							break
						}
					}
				}
			}

			rebuilt := false
			kwinDisp := kwinVer
			if kwinDisp == "" {
				kwinDisp = "unknown"
			}
			if needRebuild {
				rc.Log.Action("Rebuilding InputActions (" + reason + ")...")
				ensureInputActionsDeps(ctx, rc)
				tmpFile, err := os.CreateTemp("", "inputactions-installer-*.sh")
				if err != nil {
					return err
				}
				tmpPath := tmpFile.Name()
				_ = tmpFile.Close()
				defer func() { _ = os.Remove(tmpPath) }()

				if err := netx.HTTPDownload(ctx, installerURL, tmpPath); err != nil {
					rc.Log.Warn("Failed to download InputActions installer script.")
					return nil
				}
				_ = os.Chmod(tmpPath, 0o755)

				env := os.Environ()
				if _, ok := execx.LookPath("ccache"); ok {
					env = append(env, "CMAKE_C_COMPILER_LAUNCHER=ccache", "CMAKE_CXX_COMPILER_LAUNCHER=ccache")
				}
				code, _ := rc.Exec.StreamLines(ctx, tmpPath, []string{"--ctl", "--kwin", "--overlay", "--latest"}, env, func(line string) {
					rc.Log.LogOnly(line + "\n")
					trimmed := strings.TrimSpace(line)
					switch {
					case util.ContainsAny(line, "Built target ", "-- Installing:", "Install the project"):
						rc.Log.Progress(trimmed)
						rc.Log.Printf("  %s-->%s %s\n", ui.Cyan, ui.Reset, line)
					case reDNFBracketText.MatchString(line):
						rc.Log.Progress(trimmed)
					case util.ContainsAny(line, "CMake Error", "error:", "fatal:", "FAILED:"):
						rc.Log.Printf("  %s%s%s\n", ui.Red, line, ui.Reset)
					}
				})
				if code == 0 {
					rebuilt = true
					rc.Log.Ok("InputActions built and installed for KWin " + kwinDisp + ".")
				} else {
					rc.Log.Warn(fmt.Sprintf("InputActions installer failed (exit %d); see %s for details.", code, rc.LogFilePath))
					return nil
				}
			} else {
				rc.Log.Ok("InputActions already up to date (KWin ABI " + kwinDisp + ").")
			}

			if _, ok := execx.LookPath("kwriteconfig6"); ok && (rebuilt || !kwinPluginEnabled(rc.HomeDir, effectName)) {
				_, _ = rc.Exec.Output(ctx, "kwriteconfig6", "--file", "kwinrc", "--group", "Plugins", "--key", effectName+"Enabled", "true")
			}

			if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
				xdg := os.Getenv("XDG_RUNTIME_DIR")
				if xdg == "" {
					xdg = fmt.Sprintf("/run/user/%d", os.Getuid())
				}
				busPath := filepath.Join(xdg, "bus")
				if _, err := os.Stat(busPath); err == nil {
					_ = os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+busPath)
				}
			}

			qdbus := ""
			for _, bin := range []string{"qdbus-qt6", "qdbus6", "qdbus"} {
				if p, ok := execx.LookPath(bin); ok {
					qdbus = p
					break
				}
			}
			if qdbus == "" {
				rc.Log.Ok("InputActions enabled in kwinrc (qdbus not available for live reload).")
				return nil
			}

			out, err := rc.Exec.Output(ctx, qdbus, "org.kde.KWin", "/Effects", "org.kde.kwin.Effects.isEffectLoaded", effectName)
			if err != nil {
				rc.Log.Ok("InputActions enabled in kwinrc (no active KWin session to reload).")
				return nil
			}
			loaded := strings.TrimSpace(string(out))
			if rebuilt && loaded == "true" {
				_, _ = rc.Exec.Output(ctx, qdbus, "org.kde.KWin", "/Effects", "org.kde.kwin.Effects.unloadEffect", effectName)
				loaded = "false"
			}
			if loaded != "true" {
				_, _ = rc.Exec.Output(ctx, qdbus, "org.kde.KWin", "/Effects", "org.kde.kwin.Effects.loadEffect", effectName)
				lo, _ := rc.Exec.Output(ctx, qdbus, "org.kde.KWin", "/Effects", "org.kde.kwin.Effects.isEffectLoaded", effectName)
				loaded = strings.TrimSpace(string(lo))
			}
			if loaded == "true" {
				rc.Log.Ok("InputActions KWin effect (" + effectName + ") enabled and active.")
			} else {
				rc.Log.Warn("InputActions enabled in kwinrc, but live KWin could not load it yet (if KWin was just upgraded to " + kwinDisp + ", relogin or reboot to activate).")
			}
			return nil
		},
	}
}

func ensureInputActionsDeps(ctx context.Context, rc *recipe.Context) {
	if _, hasRPM := execx.LookPath("rpm"); !hasRPM {
		return
	}
	if _, hasDNF := execx.LookPath("dnf"); !hasDNF {
		return
	}
	deps := []string{
		"cmake",
		"extra-cmake-modules",
		"gcc-c++",
		"qt6-qtbase-devel",
		"qt6-qtdeclarative-devel",
		"cli11-devel",
		"kwin-devel",
		"layer-shell-qt-devel",
		"kf6-ki18n-devel",
		"kf6-kguiaddons-devel",
		"kf6-kcmutils-devel",
		"kf6-kconfigwidgets-devel",
		"wayland-devel",
		"yaml-cpp-devel",
		"libepoxy-devel",
		"libevdev-devel",
		"libdrm-devel",
	}
	out, err := rc.Exec.CombinedOutput(ctx, "rpm", append([]string{"-q"}, deps...)...)
	if err == nil {
		return
	}
	var missing []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") && strings.HasSuffix(line, " is not installed") {
			pkg := strings.TrimPrefix(line, "package ")
			pkg = strings.TrimSuffix(pkg, " is not installed")
			if pkg != "" {
				missing = append(missing, pkg)
			}
		}
	}
	if len(missing) == 0 {
		return
	}
	rc.Log.Action("Installing missing InputActions build dependencies (" + strings.Join(missing, " ") + ")...")
	if err := rc.Exec.RunSilentLog(ctx, "sudo", append([]string{"dnf", "install", "-y"}, missing...)...); err != nil {
		rc.Log.Warn("Failed to install some InputActions build dependencies; see " + rc.LogFilePath + " for details.")
	}
}

func kwinPluginEnabled(home, effectName string) bool {
	cfgHome := os.Getenv("XDG_CONFIG_HOME")
	if cfgHome == "" {
		cfgHome = filepath.Join(home, ".config")
	}
	b, err := os.ReadFile(filepath.Join(cfgHome, "kwinrc"))
	if err != nil {
		return false
	}
	targetKey := effectName + "Enabled="
	inPlugins := false
	for _, line := range strings.Split(string(b), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inPlugins = trimmed == "[Plugins]"
			continue
		}
		if inPlugins && strings.HasPrefix(trimmed, targetKey) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, targetKey)) == "true"
		}
	}
	return false
}

func scanKWinABI(soPath string) string {
	b, err := os.ReadFile(soPath)
	if err != nil {
		return ""
	}
	m := reKWinABI.FindSubmatch(b)
	if len(m) < 2 {
		return ""
	}
	return string(m[1])
}
