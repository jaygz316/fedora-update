package recipe

import (
	"bytes"
	"context"
	"io"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/ui"
)

// OrderedStream captures a concurrent worker's output and allows the coordinator
// to drain bytes to the terminal in real time without interleaving or retaining consumed memory.
type OrderedStream struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    []byte
	closed bool
}

// NewOrderedStream creates an open OrderedStream.
func NewOrderedStream() *OrderedStream {
	s := &OrderedStream{}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *OrderedStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	s.buf = append(s.buf, p...)
	s.cond.Broadcast()
	s.mu.Unlock()
	return len(p), nil
}

// Close marks the stream finished and wakes any waiting reader.
func (s *OrderedStream) Close() {
	s.mu.Lock()
	s.closed = true
	s.cond.Broadcast()
	s.mu.Unlock()
}

// DrainTo writes all buffered and future bytes to dst until Close is called,
// swapping buffers so consumed bytes are immediately reused instead of retained.
func (s *OrderedStream) DrainTo(dst io.Writer) {
	var scratch []byte
	for {
		s.mu.Lock()
		for len(s.buf) == 0 && !s.closed {
			s.cond.Wait()
		}
		if len(s.buf) > 0 {
			scratch, s.buf = s.buf, scratch[:0]
			s.mu.Unlock()
			_, _ = dst.Write(scratch)
			continue
		}
		if s.closed {
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

// Runner orchestrates bootstrap, concurrent module waves, and cleanup.
type Runner struct {
	Recipes      []Recipe
	Opts         cli.Options
	Selected     map[string]bool
	ForceTargets map[string]bool
	RepoDir      string
	HomeDir      string
	Arch         string
	Log          *ui.Logger
	LogFilePath  string
	TermW        io.Writer
	LogW         io.Writer
	Locks        *lock.Manager
	State        *SharedState
	TTY          *ui.TTYGuard
	Observer     Observer
}

func (rn *Runner) arch() string {
	if rn.Arch != "" {
		return rn.Arch
	}
	return runtime.GOARCH
}

func (rn *Runner) resolveForce(r Recipe) bool {
	if len(rn.ForceTargets) > 0 {
		return rn.ForceTargets[r.ID()]
	}
	return rn.Opts.ForceUpdate
}

func (rn *Runner) explicitTarget(force bool) bool {
	return force && (len(rn.Selected) > 0 || len(rn.ForceTargets) > 0)
}

func (rn *Runner) restoreTTY() {
	if rn.TTY != nil {
		rn.TTY.Restore()
	}
}

func (rn *Runner) newContext(r Recipe, log *ui.Logger) *Context {
	force := rn.resolveForce(r)
	execRunner := &execx.Runner{
		DryRun: rn.Opts.DryRun,
		Log:    log,
		Locks:  rn.Locks,
	}
	return &Context{
		Opts:           rn.Opts,
		RepoDir:        rn.RepoDir,
		HomeDir:        rn.HomeDir,
		Arch:           rn.arch(),
		Log:            log,
		LogFilePath:    rn.LogFilePath,
		Exec:           execRunner,
		Locks:          rn.Locks,
		State:          rn.State,
		Force:          force,
		ExplicitTarget: rn.explicitTarget(force),
	}
}

func (rn *Runner) runSingle(ctx context.Context, modKey string, r Recipe, log *ui.Logger) {
	if rn.Observer != nil {
		rn.Observer.OnRecipeStart(modKey, r.Slug, r.Title)
		log.SetHook(func(kind ui.LogEventKind, msg string) {
			rn.Observer.OnRecipeLog(modKey, r.Slug, kind, msg)
		})
		defer log.SetHook(nil)
	}
	t0 := time.Now()
	rc := rn.newContext(r, log)
	err := r.Run(ctx, rc)
	if err != nil {
		log.Warn(r.Title + ": " + err.Error())
	}
	if rn.Observer != nil {
		rn.Observer.OnRecipeDone(modKey, r.Slug, time.Since(t0), err)
	}
	rn.restoreTTY()
}

func toSummaries(recs []Recipe) []RecipeSummary {
	out := make([]RecipeSummary, len(recs))
	for i, r := range recs {
		out[i] = RecipeSummary{Slug: r.Slug, Title: r.Title}
	}
	return out
}

func moduleNeedsBootstrap(modKey string) bool {
	return modKey == "core" || modKey == "dev"
}

// RunAll executes core bootstrap, the parallel module wave, and cleanup, returning module durations.
// When not sequential, independent wave modules (dnf, flatpak, snap, firmware, ai, git, self)
// start immediately alongside core-bootstrap while core (non-bootstrap) and dev wait for bootstrap.
func (rn *Runner) RunAll(ctx context.Context) []ModuleDuration {
	totalSteps := ComputeTotalSteps(rn.Recipes, rn.Opts, rn.Selected)
	rn.Log.SetTotalSteps(totalSteps)

	termW := rn.TermW
	if termW == nil {
		termW = io.Discard
	}
	logW := rn.LogW
	if logW == nil {
		logW = io.Discard
	}

	sequential := os.Getenv("UPDATE_SEQUENTIAL") == "1"
	stepCursor := 0

	// Build complete execution plan upfront with canonical step offsets.
	var boot []Recipe
	for _, r := range ActiveRecipes(rn.Recipes, "core", rn.Opts, rn.Selected, true) {
		if r.Bootstrap {
			boot = append(boot, r)
		}
	}
	bootStart := stepCursor
	stepCursor += len(boot)

	type waveItem struct {
		meta      ModuleMeta
		recipes   []Recipe
		stepStart int
	}
	var wave []waveItem
	for _, mod := range ModuleOrder {
		if mod.Key == "cleanup" {
			continue
		}
		recs := ActiveRecipes(rn.Recipes, mod.Key, rn.Opts, rn.Selected, false)
		if len(recs) == 0 {
			continue
		}
		wave = append(wave, waveItem{meta: mod, recipes: recs, stepStart: stepCursor})
		stepCursor += len(recs)
	}

	cleanupRecs := ActiveRecipes(rn.Recipes, "cleanup", rn.Opts, rn.Selected, false)
	cleanupStart := stepCursor

	if rn.Observer != nil {
		var plans []ModulePlan
		if len(boot) > 0 {
			plans = append(plans, ModulePlan{Key: "core-bootstrap", Label: "Core Bootstrap", Recipes: toSummaries(boot)})
		}
		for _, w := range wave {
			plans = append(plans, ModulePlan{Key: w.meta.Key, Label: w.meta.Label, Recipes: toSummaries(w.recipes)})
		}
		if len(cleanupRecs) > 0 {
			plans = append(plans, ModulePlan{Key: "cleanup", Label: "System Cleanup", Recipes: toSummaries(cleanupRecs)})
		}
		rn.Observer.OnInit(plans, totalSteps)
	}

	var durations []ModuleDuration

	if sequential {
		if len(boot) > 0 {
			dur := rn.runBootstrap(ctx, boot, bootStart, totalSteps, termW, logW, true)
			durations = append(durations, ModuleDuration{Key: "core-bootstrap", Label: "Core Bootstrap", Duration: dur})
		}
		for _, w := range wave {
			dur := rn.runModule(ctx, w.meta.Key, w.recipes, w.stepStart, totalSteps, termW, logW, true)
			durations = append(durations, ModuleDuration{Key: w.meta.Key, Label: w.meta.Label, Duration: dur})
		}
		if len(cleanupRecs) > 0 {
			dur := rn.runModule(ctx, "cleanup", cleanupRecs, cleanupStart, totalSteps, termW, logW, true)
			durations = append(durations, ModuleDuration{Key: "cleanup", Label: "System Cleanup", Duration: dur})
		}
		return durations
	}

	// Parallel mode: overlap core-bootstrap with independent wave modules at t=0.
	type jobRes struct {
		termStream *OrderedStream
		fullBuf    bytes.Buffer
		dur        time.Duration
		done       chan struct{}
	}

	var bootJob *jobRes
	bootDone := make(chan struct{})
	if len(boot) > 0 {
		bootJob = &jobRes{
			termStream: NewOrderedStream(),
			done:       bootDone,
		}
		go func(j *jobRes) {
			defer close(j.done)
			defer j.termStream.Close()
			j.dur = rn.runBootstrap(ctx, boot, bootStart, totalSteps, j.termStream, &j.fullBuf, false)
		}(bootJob)
	} else {
		close(bootDone)
	}

	waveJobs := make([]*jobRes, len(wave))
	for i, w := range wave {
		j := &jobRes{
			termStream: NewOrderedStream(),
			done:       make(chan struct{}),
		}
		waveJobs[i] = j
		waitBoot := moduleNeedsBootstrap(w.meta.Key) && len(boot) > 0
		go func(w waveItem, j *jobRes, waitBoot bool) {
			defer close(j.done)
			defer j.termStream.Close()
			if waitBoot {
				select {
				case <-bootDone:
				case <-ctx.Done():
					return
				}
			}
			j.dur = rn.runModule(ctx, w.meta.Key, w.recipes, w.stepStart, totalSteps, j.termStream, &j.fullBuf, false)
		}(w, j, waitBoot)
	}

	if bootJob != nil {
		bootJob.termStream.DrainTo(termW)
		<-bootJob.done
		_, _ = logW.Write(bootJob.fullBuf.Bytes())
		rn.restoreTTY()
		durations = append(durations, ModuleDuration{Key: "core-bootstrap", Label: "Core Bootstrap", Duration: bootJob.dur})
	}
	for i, j := range waveJobs {
		j.termStream.DrainTo(termW)
		<-j.done
		_, _ = logW.Write(j.fullBuf.Bytes())
		rn.restoreTTY()
		durations = append(durations, ModuleDuration{Key: wave[i].meta.Key, Label: wave[i].meta.Label, Duration: j.dur})
	}

	if len(cleanupRecs) > 0 {
		dur := rn.runModule(ctx, "cleanup", cleanupRecs, cleanupStart, totalSteps, termW, logW, false)
		durations = append(durations, ModuleDuration{Key: "cleanup", Label: "System Cleanup", Duration: dur})
	}

	return durations
}

func (rn *Runner) runBootstrap(ctx context.Context, boot []Recipe, stepStart, totalSteps int, termW, logW io.Writer, sequential bool) time.Duration {
	if rn.Observer != nil {
		rn.Observer.OnModuleStart("core-bootstrap")
	}
	t0 := time.Now()
	rn.runBatch(ctx, "core-bootstrap", boot, stepStart, totalSteps, termW, logW, sequential)
	elapsed := time.Since(t0)
	modLog := ui.NewLogger(termW, logW)
	modLog.Printf("  %s[core bootstrap time: %s]%s\n", ui.Cyan, ui.FormatDuration(elapsed), ui.Reset)
	if rn.Observer != nil {
		rn.Observer.OnModuleDone("core-bootstrap", elapsed)
	}
	return elapsed
}

func (rn *Runner) runModule(ctx context.Context, modKey string, recs []Recipe, stepStart, totalSteps int, termW, logW io.Writer, sequential bool) time.Duration {
	if rn.Observer != nil {
		rn.Observer.OnModuleStart(modKey)
	}
	t0 := time.Now()
	modLog := ui.NewLogger(termW, logW)

	switch modKey {
	case "core", "dnf", "ai", "dev", "git":
		rn.runBatch(ctx, modKey, recs, stepStart, totalSteps, termW, logW, sequential)
	case "cleanup":
		var par, last []Recipe
		for _, r := range recs {
			if r.RunLast {
				last = append(last, r)
			} else {
				par = append(par, r)
			}
		}
		ordered := make([]Recipe, 0, len(recs))
		ordered = append(ordered, par...)
		ordered = append(ordered, last...)
		rn.runBatch(ctx, modKey, ordered, stepStart, totalSteps, termW, logW, sequential)
	default:
		for i, r := range recs {
			child := modLog.NewChild(termW, logW, stepStart+i, totalSteps)
			rn.runSingle(ctx, modKey, r, child)
		}
	}

	elapsed := time.Since(t0)
	modLog.Printf("  %s[%s time: %s]%s\n", ui.Cyan, modKey, ui.FormatDuration(elapsed), ui.Reset)
	if rn.Observer != nil {
		rn.Observer.OnModuleDone(modKey, elapsed)
	}
	return elapsed
}

func (rn *Runner) runBatch(ctx context.Context, modKey string, recs []Recipe, stepStart, totalSteps int, termW, logW io.Writer, sequential bool) {
	if len(recs) == 0 {
		return
	}
	if len(recs) == 1 || sequential {
		for i, r := range recs {
			child := rn.Log.NewChild(termW, logW, stepStart+i, totalSteps)
			rn.runSingle(ctx, modKey, r, child)
		}
		return
	}

	type job struct {
		termStream *OrderedStream
		fullBuf    bytes.Buffer
		done       chan struct{}
	}
	jobs := make([]*job, len(recs))
	doneBySlug := make(map[string]chan struct{}, len(recs))
	for i, r := range recs {
		j := &job{
			termStream: NewOrderedStream(),
			done:       make(chan struct{}),
		}
		jobs[i] = j
		doneBySlug[r.Slug] = j.done
	}

	for i, r := range recs {
		j := jobs[i]
		assigned := stepStart + i
		var waitCh <-chan struct{}
		if r.After != "" && r.After != r.Slug {
			if dep, ok := doneBySlug[r.After]; ok {
				waitCh = dep
			}
		}
		go func(r Recipe, j *job, assigned int, waitCh <-chan struct{}) {
			defer close(j.done)
			defer j.termStream.Close()
			if waitCh != nil {
				select {
				case <-waitCh:
				case <-ctx.Done():
					return
				}
			}
			child := rn.Log.NewChild(j.termStream, &j.fullBuf, assigned, totalSteps)
			rn.runSingle(ctx, modKey, r, child)
		}(r, j, assigned, waitCh)
	}

	for _, j := range jobs {
		j.termStream.DrainTo(termW)
		<-j.done
		_, _ = logW.Write(j.fullBuf.Bytes())
		rn.restoreTTY()
	}
}
