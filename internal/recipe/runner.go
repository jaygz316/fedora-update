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

func (rn *Runner) runSingle(ctx context.Context, r Recipe, log *ui.Logger) {
	rc := rn.newContext(r, log)
	if err := r.Run(ctx, rc); err != nil {
		log.Warn(r.Title + ": " + err.Error())
	}
	rn.TTY.Restore()
}

// RunAll executes core bootstrap, the parallel module wave, and cleanup, returning module durations.
func (rn *Runner) RunAll(ctx context.Context) []ModuleDuration {
	totalSteps := ComputeTotalSteps(rn.Recipes, rn.Opts, rn.Selected)
	rn.Log.SetTotalSteps(totalSteps)

	var durations []ModuleDuration
	stepCursor := 0
	sequential := os.Getenv("UPDATE_SEQUENTIAL") == "1"

	// 1. Core Bootstrap (concurrent with optional After dependency gating)
	var boot []Recipe
	for _, r := range ActiveRecipes(rn.Recipes, "core", rn.Opts, rn.Selected, true) {
		if r.Bootstrap {
			boot = append(boot, r)
		}
	}
	if len(boot) > 0 {
		t0 := time.Now()
		rn.runBatch(ctx, boot, stepCursor, totalSteps, rn.TermW, rn.LogW, sequential)
		stepCursor += len(boot)
		elapsed := time.Since(t0)
		durations = append(durations, ModuleDuration{Key: "core-bootstrap", Label: "Core Bootstrap", Duration: elapsed})
		rn.Log.Printf("  %s[core bootstrap time: %s]%s\n", ui.Cyan, ui.FormatDuration(elapsed), ui.Reset)
	}

	// 2. Parallel module wave (everything except cleanup)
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

	if len(wave) == 1 || sequential {
		for _, w := range wave {
			dur := rn.runModule(ctx, w.meta.Key, w.recipes, w.stepStart, totalSteps, rn.TermW, rn.LogW, sequential)
			durations = append(durations, ModuleDuration{Key: w.meta.Key, Label: w.meta.Label, Duration: dur})
		}
	} else if len(wave) > 1 {
		type jobRes struct {
			termStream *OrderedStream
			fullBuf    bytes.Buffer
			dur        time.Duration
			done       chan struct{}
		}
		jobs := make([]*jobRes, len(wave))
		for i, w := range wave {
			j := &jobRes{
				termStream: NewOrderedStream(),
				done:       make(chan struct{}),
			}
			jobs[i] = j
			go func(w waveItem, j *jobRes) {
				defer close(j.done)
				defer j.termStream.Close()
				j.dur = rn.runModule(ctx, w.meta.Key, w.recipes, w.stepStart, totalSteps, j.termStream, &j.fullBuf, sequential)
			}(w, j)
		}
		for i, j := range jobs {
			j.termStream.DrainTo(rn.TermW)
			<-j.done
			_, _ = rn.LogW.Write(j.fullBuf.Bytes())
			rn.TTY.Restore()
			durations = append(durations, ModuleDuration{Key: wave[i].meta.Key, Label: wave[i].meta.Label, Duration: j.dur})
		}
	}

	// 3. Cleanup module (parallel except RunLast)
	cleanupRecs := ActiveRecipes(rn.Recipes, "cleanup", rn.Opts, rn.Selected, false)
	if len(cleanupRecs) > 0 {
		dur := rn.runModule(ctx, "cleanup", cleanupRecs, stepCursor, totalSteps, rn.TermW, rn.LogW, sequential)
		durations = append(durations, ModuleDuration{Key: "cleanup", Label: "System Cleanup", Duration: dur})
	}

	return durations
}

func (rn *Runner) runModule(ctx context.Context, modKey string, recs []Recipe, stepStart, totalSteps int, termW, logW io.Writer, sequential bool) time.Duration {
	t0 := time.Now()
	modLog := ui.NewLogger(termW, logW)

	switch modKey {
	case "core", "ai", "dev":
		rn.runBatch(ctx, recs, stepStart, totalSteps, termW, logW, sequential)
	case "cleanup":
		var par, last []Recipe
		for _, r := range recs {
			if r.RunLast {
				last = append(last, r)
			} else {
				par = append(par, r)
			}
		}
		rn.runBatch(ctx, par, stepStart, totalSteps, termW, logW, sequential)
		for i, r := range last {
			child := modLog.NewChild(termW, logW, stepStart+len(par)+i, totalSteps)
			rn.runSingle(ctx, r, child)
		}
	default:
		for i, r := range recs {
			child := modLog.NewChild(termW, logW, stepStart+i, totalSteps)
			rn.runSingle(ctx, r, child)
		}
	}

	elapsed := time.Since(t0)
	modLog.Printf("  %s[%s time: %s]%s\n", ui.Cyan, modKey, ui.FormatDuration(elapsed), ui.Reset)
	return elapsed
}

func (rn *Runner) runBatch(ctx context.Context, recs []Recipe, stepStart, totalSteps int, termW, logW io.Writer, sequential bool) {
	if len(recs) == 0 {
		return
	}
	if len(recs) == 1 || sequential {
		for i, r := range recs {
			child := rn.Log.NewChild(termW, logW, stepStart+i, totalSteps)
			rn.runSingle(ctx, r, child)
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
			rn.runSingle(ctx, r, child)
		}(r, j, assigned, waitCh)
	}

	for _, j := range jobs {
		j.termStream.DrainTo(termW)
		<-j.done
		_, _ = logW.Write(j.fullBuf.Bytes())
		rn.TTY.Restore()
	}
}
