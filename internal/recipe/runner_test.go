package recipe

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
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
