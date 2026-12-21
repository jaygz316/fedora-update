// Command update is the Fedora Multi-Node Update & Maintenance Suite CLI.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/jaygz316/fedora-update/internal/agentsync"
	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/env"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/gitsync"
	"github.com/jaygz316/fedora-update/internal/install"
	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes"
	"github.com/jaygz316/fedora-update/internal/restart"
	"github.com/jaygz316/fedora-update/internal/ui"
)

func main() {
	os.Exit(run(os.Args))
}

func run(argv []string) int {
	opts := cli.Parse(argv)
	if opts.ShowHelp {
		cli.PrintUsage(os.Stdout, argv[0])
		return 0
	}

	env.EnrichPATH()

	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = os.Getenv("HOME")
	}

	exePath, _ := os.Executable()
	if resolved, rerr := filepath.EvalSymlinks(exePath); rerr == nil {
		exePath = resolved
	}

	bootLog := ui.NewStdLogger()

	switch opts.Command {
	case "install":
		if err := install.Run(ctx, homeDir, exePath, opts.DryRun, bootLog); err != nil {
			bootLog.Err(err.Error())
			return 1
		}
		return 0
	case "sync-agents":
		targetExe := filepath.Join(homeDir, ".local", "bin", "update")
		if _, serr := os.Stat(targetExe); serr != nil {
			targetExe = exePath
		}
		if err := agentsync.Run(ctx, homeDir, targetExe, opts.InstallWatcher); err != nil {
			bootLog.Err(err.Error())
			return 1
		}
		return 0
	}

	ttyGuard := ui.NewTTYGuard()
	defer ttyGuard.Restore()

	repoDir := gitsync.ResolveRepoDir()
	preflightDone := gitsync.SelfUpdatePreflight(ctx, opts, repoDir, bootLog)

	allRecipes := recipes.All()
	var selected map[string]bool

	if len(opts.AppQueries) > 0 {
		sel, qerr := recipe.ResolveAppQueries(allRecipes, opts.AppQueries)
		if qerr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "%s^ ERROR: %s%s\n", ui.Red, qerr.Error(), ui.Reset)
			return 1
		}
		selected = sel
		opts.ForceUpdate = true
	}

	if opts.AppMenu {
		sel, serr := recipe.SelectInteractively(allRecipes, os.Stdin, os.Stdout)
		if serr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "%s^ ERROR: %s%s\n", ui.Red, serr.Error(), ui.Reset)
			return 1
		}
		if len(sel) == 0 {
			_, _ = fmt.Fprintf(os.Stdout, "%sSelection cancelled.%s\n", ui.Yellow, ui.Reset)
			return 0
		}
		if selected == nil {
			selected = sel
		} else {
			for id := range sel {
				selected[id] = true
			}
		}
		opts.ForceUpdate = true
	}

	forceTargets := recipe.ResolveForceTargets(allRecipes, opts.ForceTargets)

	var (
		logFile *os.File
		logPath string
		logW    = io.Discard
	)
	if !opts.DryRun {
		lf, lp, lerr := ui.InitLogFile()
		if lerr != nil {
			bootLog.Warn("Could not initialize log file: " + lerr.Error())
		} else {
			logFile = lf
			logPath = lp
			logW = lf
			defer func() { _ = logFile.Close() }()
		}
	}

	logger := ui.NewLogger(os.Stdout, logW)
	startTime := time.Now()

	if opts.DryRun {
		logger.Printf("%s%s============================================================\n   DRY-RUN MODE — No system changes will be made\n============================================================%s\n\n", ui.Bold, ui.Yellow, ui.Reset)
	}
	switch {
	case len(selected) > 0:
		logger.Printf("%s%s============================================================\n   TARGETED FORCE MODE — Updating %d selected application(s)\n============================================================%s\n\n", ui.Bold, ui.Magenta, len(selected), ui.Reset)
	case len(opts.ForceTargets) > 0:
		logger.Printf("%s%s============================================================\n   SELECTIVE FORCE MODE — Force-restarting: %s\n============================================================%s\n\n", ui.Bold, ui.Magenta, strings.Join(opts.ForceTargets, " "), ui.Reset)
	case opts.ForceUpdate:
		logger.Printf("%s%s============================================================\n   FORCE MODE — Running apps will be closed for updates & restarted\n============================================================%s\n\n", ui.Bold, ui.Magenta, ui.Reset)
	}

	logDisplay := logPath
	if logDisplay == "" {
		logDisplay = "(dry-run)"
	}
	logger.Printf("%s%s============================================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
	logger.Printf("%s%s          Starting Fedora Fleet Maintenance Suite           %s\n", ui.Bold, ui.Cyan, ui.Reset)
	logger.Printf("%s%s  Log: %s%s\n", ui.Bold, ui.Cyan, logDisplay, ui.Reset)
	logger.Printf("%s%s============================================================%s\n\n", ui.Bold, ui.Cyan, ui.Reset)

	if !opts.DryRun && exePath != "" {
		localBin := filepath.Join(homeDir, ".local", "bin")
		if filepath.Dir(exePath) != localBin {
			_ = os.MkdirAll(localBin, 0o755)
			_ = install.EnsureSymlinks(localBin, exePath, false)
		}
	}

	stopKeepalive := env.EnsurePasswordlessSudo(ctx, logger, opts.DryRun)
	defer stopKeepalive()

	locks := lock.NewManager()
	state := recipe.NewSharedState(preflightDone)

	runner := &recipe.Runner{
		Recipes:      allRecipes,
		Opts:         opts,
		Selected:     selected,
		ForceTargets: forceTargets,
		RepoDir:      repoDir,
		HomeDir:      homeDir,
		Arch:         runtime.GOARCH,
		Log:          logger,
		LogFilePath:  logPath,
		TermW:        os.Stdout,
		LogW:         logW,
		Locks:        locks,
		State:        state,
		TTY:          ttyGuard,
	}

	durations := runner.RunAll(ctx)
	totalDuration := time.Since(startTime)

	logger.Printf("\n%s%s============================================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
	logger.Printf("%s%s                     Execution Summary                      %s\n", ui.Bold, ui.Cyan, ui.Reset)
	logger.Printf("%s%s============================================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
	for _, d := range durations {
		logger.Printf("  %-24s %s\n", d.Label+":", ui.FormatDuration(d.Duration))
	}
	logger.Printf("%s------------------------------------------------------------%s\n", ui.Cyan, ui.Reset)
	logger.Printf("  %s%-24s %s%s\n", ui.Bold, "Total Time:", ui.FormatDuration(totalDuration), ui.Reset)
	logger.Printf("%s  Log File:                %s%s\n", ui.Cyan, logDisplay, ui.Reset)
	logger.Printf("%s%s============================================================%s\n\n", ui.Bold, ui.Cyan, ui.Reset)

	if !opts.DryRun && (os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "") {
		if _, ok := execx.LookPath("notify-send"); ok {
			_ = exec.CommandContext(ctx, "notify-send",
				"--icon=software-update-available",
				"--urgency=normal",
				"Fedora Update Complete",
				fmt.Sprintf("Done in %s. Log: %s", ui.FormatDuration(totalDuration), logDisplay),
			).Run()
		}
	}

	execRunner := &execx.Runner{DryRun: opts.DryRun, Log: logger, Locks: locks}
	restart.MaybeAutoRestart(ctx, opts, execRunner, logger, logPath, int(state.RebootCheckRC.Load()))
	return 0
}
