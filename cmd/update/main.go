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

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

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
	"github.com/jaygz316/fedora-update/internal/tui"
	"github.com/jaygz316/fedora-update/internal/ui"
	"github.com/jaygz316/fedora-update/internal/version"
)

func main() {
	os.Exit(run(os.Args))
}

func shouldUseTUI(opts cli.Options) bool {
	if opts.Plain || os.Getenv("UPDATE_PLAIN") == "1" || os.Getenv("CI") != "" {
		return false
	}
	return term.IsTerminal(int(os.Stdout.Fd())) && term.IsTerminal(int(os.Stdin.Fd()))
}

func buildModeBadges(opts cli.Options, selected map[string]bool) []string {
	var badges []string
	if opts.DryRun {
		badges = append(badges, "DRY-RUN")
	}
	switch {
	case len(selected) > 0:
		badges = append(badges, "TARGETED")
	case len(opts.ForceTargets) > 0:
		badges = append(badges, "SELECTIVE")
	case opts.ForceUpdate:
		badges = append(badges, "FORCE")
	}
	if opts.DoTrim {
		badges = append(badges, "TRIM")
	}
	if opts.FirmwareUpdate {
		badges = append(badges, "FIRMWARE")
	}
	return badges
}

func run(argv []string) int {
	opts := cli.Parse(argv)
	if opts.ShowVersion {
		_, _ = fmt.Fprintln(os.Stdout, version.Long())
		return 0
	}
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
	preflight := gitsync.SelfUpdatePreflight(ctx, opts, repoDir, bootLog)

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
	if preflight.LogText != "" {
		logger.LogOnly("--- Pre-flight self-update output ---\n" + preflight.LogText + "\n")
	}
	startTime := time.Now()
	logDisplay := logPath
	if logDisplay == "" {
		logDisplay = "(dry-run)"
	}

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
	state := recipe.NewSharedState(preflight.Done)
	state.PreflightSummary = preflight.Summary
	state.PreflightWarnings = preflight.Warnings

	var (
		durations     []recipe.ModuleDuration
		totalDuration time.Duration
	)

	if shouldUseTUI(opts) {
		fileOnlyLog := ui.NewLogger(io.Discard, logW)
		fileOnlyLog.Printf("============================================================\n")
		fileOnlyLog.Printf("          Starting Fedora Fleet Maintenance Suite           \n")
		fileOnlyLog.Printf("  Version: %s\n", version.Short())
		fileOnlyLog.Printf("  Log: %s\n", logDisplay)
		fileOnlyLog.Printf("============================================================\n\n")

		runCtx, cancelRun := context.WithCancel(ctx)
		defer cancelRun()

		tuiModel := tui.NewModel(tui.Config{
			Title:      "Fedora Fleet Maintenance Suite",
			Version:    version.Short(),
			ModeBadges: buildModeBadges(opts, selected),
			LogDisplay: logDisplay,
			DryRun:     opts.DryRun,
			CancelRun:  cancelRun,
		})
		prog := tea.NewProgram(tuiModel, tea.WithAltScreen())
		obs := tui.NewProgramObserver(prog)

		runner := &recipe.Runner{
			Recipes:      allRecipes,
			Opts:         opts,
			Selected:     selected,
			ForceTargets: forceTargets,
			RepoDir:      repoDir,
			HomeDir:      homeDir,
			Arch:         runtime.GOARCH,
			Log:          fileOnlyLog,
			LogFilePath:  logPath,
			TermW:        io.Discard,
			LogW:         logW,
			Locks:        locks,
			State:        state,
			TTY:          nil,
			Observer:     obs,
		}

		runnerDone := make(chan struct{})
		go func() {
			defer close(runnerDone)
			durs := runner.RunAll(runCtx)
			elapsed := time.Since(startTime)
			prog.Send(tui.RunFinishedMsg{Durations: durs, TotalElapsed: elapsed})
			durations = durs
			totalDuration = elapsed
		}()

		finalModel, perr := prog.Run()
		obs.Stop()
		if perr != nil {
			cancelRun()
		}
		if fm, ok := finalModel.(tui.Model); ok && fm.Canceled() {
			cancelRun()
		}
		<-runnerDone
		ttyGuard.Restore()

		if totalDuration == 0 {
			totalDuration = time.Since(startTime)
		}

		writePlainSummary(fileOnlyLog, durations, totalDuration, logDisplay)
		rebootReq := state.RebootCheckRC.Load() == 1 || state.FirmwareReboot.Load()
		if fm, ok := finalModel.(tui.Model); ok {
			_, _ = fmt.Fprint(os.Stdout, tui.RenderFinalSummary(fm, logDisplay, rebootReq, state.FirmwareReboot.Load()))
		} else {
			writePlainSummary(logger, durations, totalDuration, logDisplay)
		}
		if fm, ok := finalModel.(tui.Model); ok && fm.Canceled() {
			return 130
		}
	} else {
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

		logger.Printf("%s%s============================================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
		logger.Printf("%s%s          Starting Fedora Fleet Maintenance Suite           %s\n", ui.Bold, ui.Cyan, ui.Reset)
		logger.Printf("%s%s  Version: %s%s\n", ui.Bold, ui.Cyan, version.Short(), ui.Reset)
		logger.Printf("%s%s  Log: %s%s\n", ui.Bold, ui.Cyan, logDisplay, ui.Reset)
		logger.Printf("%s%s============================================================%s\n\n", ui.Bold, ui.Cyan, ui.Reset)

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

		durations = runner.RunAll(ctx)
		totalDuration = time.Since(startTime)
		writePlainSummary(logger, durations, totalDuration, logDisplay)
	}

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
	restart.HandlePostUpdate(ctx, opts, execRunner, logger, logPath, int(state.RebootCheckRC.Load()), state.FirmwareReboot.Load())
	return 0
}

func writePlainSummary(log *ui.Logger, durations []recipe.ModuleDuration, totalDuration time.Duration, logDisplay string) {
	log.Printf("\n%s%s============================================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
	log.Printf("%s%s                     Execution Summary                      %s\n", ui.Bold, ui.Cyan, ui.Reset)
	log.Printf("%s%s============================================================%s\n", ui.Bold, ui.Cyan, ui.Reset)
	for _, d := range durations {
		log.Printf("  %-24s %s\n", d.Label+":", ui.FormatDuration(d.Duration))
	}
	log.Printf("%s------------------------------------------------------------%s\n", ui.Cyan, ui.Reset)
	log.Printf("  %s%-24s %s%s\n", ui.Bold, "Total Time:", ui.FormatDuration(totalDuration), ui.Reset)
	log.Printf("%s  Log File:                %s%s\n", ui.Cyan, logDisplay, ui.Reset)
	log.Printf("%s%s============================================================%s\n\n", ui.Bold, ui.Cyan, ui.Reset)
}
