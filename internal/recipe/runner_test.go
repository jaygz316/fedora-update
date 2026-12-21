package recipe

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/lock"
	"github.com/jaygz316/fedora-update/internal/ui"
)

func TestRunnerDeterministicStepOrdering(t *testing.T) {
	mk := func(mod, slug string, boot, runLast bool, delay time.Duration) Recipe {
		return Recipe{
			Module:    mod,
			Slug:      slug,
			Title:     mod + "/" + slug,
			Bootstrap: boot,
			RunLast:   runLast,
			Run: func(ctx context.Context, rc *Context) error {
				time.Sleep(delay)
				rc.Log.Step(mod + "/" + slug)
				rc.Log.Ok("ok")
				return nil
			},
		}
	}

	recs := []Recipe{
		mk("core", "b1", true, false, 0),
		mk("core", "p1", false, false, 30*time.Millisecond),
		mk("core", "p2", false, false, 5*time.Millisecond),
		mk("dnf", "d1", false, false, 20*time.Millisecond),
		mk("ai", "a1", false, false, 15*time.Millisecond),
		mk("ai", "a2", false, false, 2*time.Millisecond),
		mk("cleanup", "c1", false, false, 10*time.Millisecond),
		mk("cleanup", "c2", false, true, 0),
	}

	var termBuf, logBuf bytes.Buffer
	rn := &Runner{
		Recipes: recs,
		Opts:    cli.Options{},
		Log:     ui.NewLogger(&termBuf, &logBuf),
		TermW:   &termBuf,
		LogW:    &logBuf,
		Locks:   lock.NewManager(),
		State:   NewSharedState(false),
	}

	rn.RunAll(context.Background())

	re := regexp.MustCompile(`\[\+\] \[(\d+)/(\d+)\]`)
	matches := re.FindAllStringSubmatch(termBuf.String(), -1)
	if len(matches) != len(recs) {
		t.Fatalf("got %d steps, want %d\noutput:\n%s", len(matches), len(recs), termBuf.String())
	}
	for i, m := range matches {
		wantStep := fmt.Sprintf("%d", i+1)
		wantTotal := fmt.Sprintf("%d", len(recs))
		if m[1] != wantStep || m[2] != wantTotal {
			t.Fatalf("step %d got [%s/%s], want [%s/%s]", i, m[1], m[2], wantStep, wantTotal)
		}
	}
}

func TestRunnerBootstrapConcurrencyAndAfterGating(t *testing.T) {
	var b1Done atomic.Bool
	var b2RanWhileB1Running atomic.Bool
	var depSawB1Done atomic.Bool
	var b1Started = make(chan struct{})

	recs := []Recipe{
		{
			Module: "core", Slug: "b1", Title: "b1", Bootstrap: true,
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("b1")
				close(b1Started)
				time.Sleep(40 * time.Millisecond)
				b1Done.Store(true)
				return nil
			},
		},
		{
			Module: "core", Slug: "b2", Title: "b2", Bootstrap: true,
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("b2")
				<-b1Started
				if !b1Done.Load() {
					b2RanWhileB1Running.Store(true)
				}
				return nil
			},
		},
		{
			Module: "core", Slug: "dep", Title: "dep", Bootstrap: true, After: "b1",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("dep")
				depSawB1Done.Store(b1Done.Load())
				return nil
			},
		},
	}

	var termBuf, logBuf bytes.Buffer
	rn := &Runner{
		Recipes: recs,
		Opts:    cli.Options{},
		Log:     ui.NewLogger(&termBuf, &logBuf),
		TermW:   &termBuf,
		LogW:    &logBuf,
		Locks:   lock.NewManager(),
		State:   NewSharedState(false),
	}

	rn.RunAll(context.Background())

	if !b2RanWhileB1Running.Load() {
		t.Error("expected independent bootstrap recipe b2 to run concurrently with b1")
	}
	if !depSawB1Done.Load() {
		t.Error("expected dependent bootstrap recipe dep to run strictly after b1 completed")
	}

	re := regexp.MustCompile(`\[\+\] \[(\d+)/(\d+)\]`)
	matches := re.FindAllStringSubmatch(termBuf.String(), -1)
	if len(matches) != 3 {
		t.Fatalf("got %d steps, want 3:\n%s", len(matches), termBuf.String())
	}
	for i, m := range matches {
		if m[1] != fmt.Sprintf("%d", i+1) || m[2] != "3" {
			t.Fatalf("step %d got [%s/%s], want [%d/3]", i, m[1], m[2], i+1)
		}
	}
}

func TestRunnerIndependentWaveOverlapsBootstrap(t *testing.T) {
	bootStarted := make(chan struct{})
	dnfStarted := make(chan struct{})
	var bootDone atomic.Bool
	var coreSawBootDone atomic.Bool
	var devSawBootDone atomic.Bool

	recs := []Recipe{
		{
			Module: "core", Slug: "b1", Title: "b1", Bootstrap: true,
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("b1")
				close(bootStarted)
				select {
				case <-dnfStarted:
				case <-time.After(2 * time.Second):
					t.Error("expected independent dnf module to start while bootstrap is running")
				}
				time.Sleep(20 * time.Millisecond)
				bootDone.Store(true)
				return nil
			},
		},
		{
			Module: "core", Slug: "c1", Title: "c1",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("c1")
				coreSawBootDone.Store(bootDone.Load())
				return nil
			},
		},
		{
			Module: "dnf", Slug: "d1", Title: "d1",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("d1")
				<-bootStarted
				close(dnfStarted)
				return nil
			},
		},
		{
			Module: "dev", Slug: "v1", Title: "v1",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("v1")
				devSawBootDone.Store(bootDone.Load())
				return nil
			},
		},
	}

	var termBuf, logBuf bytes.Buffer
	rn := &Runner{
		Recipes: recs,
		Opts:    cli.Options{},
		Log:     ui.NewLogger(&termBuf, &logBuf),
		TermW:   &termBuf,
		LogW:    &logBuf,
		Locks:   lock.NewManager(),
		State:   NewSharedState(false),
	}
	rn.RunAll(context.Background())

	if !coreSawBootDone.Load() {
		t.Error("expected non-bootstrap core module to wait for bootstrap completion")
	}
	if !devSawBootDone.Load() {
		t.Error("expected dev module to wait for bootstrap completion")
	}
}

type recordingObserver struct {
	mu           sync.Mutex
	inited       bool
	totalSteps   int
	moduleStarts []string
	moduleDones  []string
	recipeStarts []string
	recipeLogs   int
	recipeDones  []string
}

func (o *recordingObserver) OnInit(plans []ModulePlan, totalSteps int) {
	o.mu.Lock()
	o.inited = true
	o.totalSteps = totalSteps
	o.mu.Unlock()
}

func (o *recordingObserver) OnModuleStart(modKey string) {
	o.mu.Lock()
	o.moduleStarts = append(o.moduleStarts, modKey)
	o.mu.Unlock()
}

func (o *recordingObserver) OnModuleDone(modKey string, _ time.Duration) {
	o.mu.Lock()
	o.moduleDones = append(o.moduleDones, modKey)
	o.mu.Unlock()
}

func (o *recordingObserver) OnRecipeStart(modKey, slug, _ string) {
	o.mu.Lock()
	o.recipeStarts = append(o.recipeStarts, modKey+"/"+slug)
	o.mu.Unlock()
}

func (o *recordingObserver) OnRecipeLog(_, _ string, _ ui.LogEventKind, _ string) {
	o.mu.Lock()
	o.recipeLogs++
	o.mu.Unlock()
}

func (o *recordingObserver) OnRecipeDone(modKey, slug string, _ time.Duration, _ error) {
	o.mu.Lock()
	o.recipeDones = append(o.recipeDones, modKey+"/"+slug)
	o.mu.Unlock()
}

func TestRunnerObserverEvents(t *testing.T) {
	obs := &recordingObserver{}
	recs := []Recipe{
		{
			Module: "core", Slug: "b1", Title: "b1", Bootstrap: true,
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("b1")
				rc.Log.Ok("ok")
				return nil
			},
		},
		{
			Module: "dnf", Slug: "d1", Title: "d1",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("d1")
				rc.Log.Action("checking")
				rc.Log.Ok("ok")
				return nil
			},
		},
	}

	var termBuf, logBuf bytes.Buffer
	rn := &Runner{
		Recipes:  recs,
		Opts:     cli.Options{},
		Log:      ui.NewLogger(&termBuf, &logBuf),
		TermW:    &termBuf,
		LogW:     &logBuf,
		Locks:    lock.NewManager(),
		State:    NewSharedState(false),
		Observer: obs,
	}
	rn.RunAll(context.Background())

	obs.mu.Lock()
	defer obs.mu.Unlock()
	if !obs.inited || obs.totalSteps != 2 {
		t.Fatalf("OnInit inited=%v totalSteps=%d, want true, 2", obs.inited, obs.totalSteps)
	}
	if len(obs.moduleStarts) != 2 || len(obs.moduleDones) != 2 {
		t.Fatalf("module starts/dones = %d/%d, want 2/2", len(obs.moduleStarts), len(obs.moduleDones))
	}
	if len(obs.recipeStarts) != 2 || len(obs.recipeDones) != 2 {
		t.Fatalf("recipe starts/dones = %d/%d, want 2/2", len(obs.recipeStarts), len(obs.recipeDones))
	}
	if obs.recipeLogs < 5 {
		t.Fatalf("recipeLogs = %d, want >= 5", obs.recipeLogs)
	}
}

func TestRunnerDNFBatchAfterChains(t *testing.T) {
	var upgradeDone, autoremoveDone atomic.Bool
	var autoSawUpgrade, cleanSawAuto, iaSawUpgrade atomic.Bool
	var iaRanWithAuto atomic.Bool
	autoStarted := make(chan struct{})

	recs := []Recipe{
		{
			Module: "dnf", Slug: "upgrade", Title: "upgrade",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("upgrade")
				time.Sleep(25 * time.Millisecond)
				upgradeDone.Store(true)
				return nil
			},
		},
		{
			Module: "dnf", Slug: "autoremove", Title: "autoremove", After: "upgrade",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("autoremove")
				autoSawUpgrade.Store(upgradeDone.Load())
				close(autoStarted)
				time.Sleep(40 * time.Millisecond)
				autoremoveDone.Store(true)
				return nil
			},
		},
		{
			Module: "dnf", Slug: "clean", Title: "clean", After: "autoremove",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("clean")
				cleanSawAuto.Store(autoremoveDone.Load())
				return nil
			},
		},
		{
			Module: "dnf", Slug: "inputactions", Title: "inputactions", After: "upgrade",
			Run: func(ctx context.Context, rc *Context) error {
				rc.Log.Step("inputactions")
				iaSawUpgrade.Store(upgradeDone.Load())
				<-autoStarted
				if !autoremoveDone.Load() {
					iaRanWithAuto.Store(true)
				}
				return nil
			},
		},
	}

	var termBuf, logBuf bytes.Buffer
	rn := &Runner{
		Recipes: recs,
		Opts:    cli.Options{},
		Log:     ui.NewLogger(&termBuf, &logBuf),
		TermW:   &termBuf,
		LogW:    &logBuf,
		Locks:   lock.NewManager(),
		State:   NewSharedState(false),
	}
	rn.RunAll(context.Background())

	if !autoSawUpgrade.Load() {
		t.Error("expected autoremove to wait for upgrade")
	}
	if !cleanSawAuto.Load() {
		t.Error("expected clean to wait for autoremove")
	}
	if !iaSawUpgrade.Load() {
		t.Error("expected inputactions to wait for upgrade")
	}
	if !iaRanWithAuto.Load() {
		t.Error("expected inputactions to overlap with autoremove")
	}

	re := regexp.MustCompile(`\[\+\] \[(\d+)/(\d+)\]`)
	matches := re.FindAllStringSubmatch(termBuf.String(), -1)
	if len(matches) != 4 {
		t.Fatalf("got %d steps, want 4:\n%s", len(matches), termBuf.String())
	}
	for i, m := range matches {
		if m[1] != fmt.Sprintf("%d", i+1) || m[2] != "4" {
			t.Fatalf("step %d got [%s/%s], want [%d/4]", i, m[1], m[2], i+1)
		}
	}
}
