package recipe

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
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
