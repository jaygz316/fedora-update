package appswap

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/proc"
	"github.com/jaygz316/fedora-update/internal/ui"
)

var semverRe = regexp.MustCompile(`[0-9]+\.[0-9]+\.[0-9]+`)

// GitHubRPMConfig configures SyncGitHubRPM for a GitHub-distributed RPM desktop app.
type GitHubRPMConfig struct {
	AppName         string
	StepTitle       string
	BinName         string
	RPMName         string
	Repo            string
	RunningSkipVerb string // e.g., "has an active window or session"
	Matcher         proc.Matcher
	DesktopID       string
	FallbackCmd     string
	ArchMap         func(goArch string) (string, bool)
	AssetPattern    func(pkgArch string) *regexp.Regexp
	FallbackURL     func(tag, ver, pkgArch string) string
	TempPrefix      string
	FileName        func(ver, pkgArch string) string
	PostInstallFn   func()
	AlwaysRunPostFn bool
	Force           bool
	DryRun          bool
	Arch            string
	LogFilePath     string
	Log             *ui.Logger
	Exec            *execx.Runner
	Locks           *lock.Manager
	// LatestReleaseFn optionally overrides netx.LatestGitHubRelease in tests.
	LatestReleaseFn func(ctx context.Context, repo string) (netx.GitHubRelease, error)
}

// SyncGitHubRPM handles install detection, version lookup, running guard, download, and minimal-downtime RPM swap.
func SyncGitHubRPM(ctx context.Context, cfg GitHubRPMConfig) error {
	log := cfg.Log
	_, hasBin := execx.LookPath(cfg.BinName)
	_, rpmErr := cfg.Exec.Output(ctx, "rpm", "-q", cfg.RPMName)
	if !hasBin && rpmErr != nil {
		log.SkipStep(cfg.AppName, "not installed")
		return nil
	}

	log.Step(cfg.StepTitle)
	log.Action("Checking " + cfg.AppName + " version...")

	runPostAlways := func() {
		if cfg.AlwaysRunPostFn && cfg.PostInstallFn != nil {
			cfg.PostInstallFn()
		}
	}

	if cfg.DryRun {
		log.Info("[DRY-RUN] Would check " + cfg.AppName + " latest GitHub release and update RPM if newer.")
		return nil
	}

	curBytes, _ := cfg.Exec.Output(ctx, "rpm", "-q", "--qf", "%{VERSION}", cfg.RPMName)
	currentVer := strings.TrimSpace(string(curBytes))
	if currentVer == "" && hasBin && cfg.BinName != "" {
		vo, _ := cfg.Exec.Output(ctx, cfg.BinName, "--version")
		currentVer = semverRe.FindString(string(vo))
	}

	latestFn := cfg.LatestReleaseFn
	if latestFn == nil {
		latestFn = netx.LatestGitHubRelease
	}
	rel, err := latestFn(ctx, cfg.Repo)
	if err != nil || rel.Tag() == "" {
		log.Warn("Unable to query latest " + cfg.AppName + " release from GitHub; continuing...")
		runPostAlways()
		return nil
	}

	latestTag := rel.Tag()
	latestVer := strings.TrimPrefix(latestTag, "v")
	if currentVer != "" && currentVer == latestVer {
		log.Ok(cfg.AppName + " up to date (" + currentVer + ").")
		runPostAlways()
		return nil
	}

	if proc.IsRunning(cfg.Matcher) && !cfg.Force {
		verb := cfg.RunningSkipVerb
		if verb == "" {
			verb = "is running"
		}
		log.Skip(cfg.AppName + " " + verb + "; update (" + currentVer + " -> " + latestVer + ") is available (use --force to update).")
		return nil
	}

	pkgArch := cfg.Arch
	if cfg.ArchMap != nil {
		var ok bool
		pkgArch, ok = cfg.ArchMap(cfg.Arch)
		if !ok {
			log.Warn("Unsupported architecture for " + cfg.AppName + " RPM: " + cfg.Arch)
			return nil
		}
	}

	reAsset := cfg.AssetPattern(pkgArch)
	rpmURL := ""
	for _, a := range rel.Assets {
		if reAsset.MatchString(a.Name) && a.DownloadURL() != "" {
			rpmURL = a.DownloadURL()
			break
		}
	}
	if rpmURL == "" && cfg.FallbackURL != nil {
		rpmURL = cfg.FallbackURL(latestTag, latestVer, pkgArch)
	}

	curDisp := currentVer
	if curDisp == "" {
		curDisp = "none"
	}
	log.Info("Updating " + cfg.AppName + " (" + curDisp + " -> " + latestVer + ")...")
	log.Action("Downloading " + cfg.AppName + " RPM (" + cfg.AppName + " keeps running)...")

	tmpPrefix := cfg.TempPrefix
	if tmpPrefix == "" {
		tmpPrefix = cfg.RPMName + "-update-*"
	}
	tmpDir, err := os.MkdirTemp("", tmpPrefix)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	fileName := cfg.RPMName + "-" + latestVer + ".rpm"
	if cfg.FileName != nil {
		fileName = cfg.FileName(latestVer, pkgArch)
	}
	rpmFile := filepath.Join(tmpDir, fileName)
	if err := netx.FastDownload(ctx, log.LogWriter(), rpmURL, rpmFile); err != nil {
		log.Warn("Failed to download " + cfg.AppName + " RPM from " + rpmURL + "; continuing...")
		return err
	}

	if SwapRPMApp(ctx, RPMParams{
		AppName:       cfg.AppName,
		RPMFile:       rpmFile,
		Matcher:       cfg.Matcher,
		DesktopID:     cfg.DesktopID,
		FallbackCmd:   cfg.FallbackCmd,
		PostInstallFn: cfg.PostInstallFn,
		Force:         cfg.Force,
		DryRun:        cfg.DryRun,
		LogFilePath:   cfg.LogFilePath,
		Log:           log,
		Exec:          cfg.Exec,
		Locks:         cfg.Locks,
	}) {
		log.Ok(cfg.AppName + " updated to " + latestVer + ".")
	}
	return nil
}
