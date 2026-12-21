package lock

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerMutualExclusion(t *testing.T) {
	mgr := NewManager()
	p := filepath.Join(t.TempDir(), "test.lock")

	var active atomic.Int32
	var maxActive atomic.Int32
	var wg sync.WaitGroup

	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			g, err := mgr.Acquire(context.Background(), p, 5*time.Second)
			if err != nil {
				t.Errorf("Acquire failed: %v", err)
				return
			}
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			active.Add(-1)
			g.Release()
			g.Release() // idempotent
		}()
	}
	wg.Wait()

	if maxActive.Load() != 1 {
		t.Fatalf("expected max concurrency 1, got %d", maxActive.Load())
	}
}

func TestManagerTimeout(t *testing.T) {
	mgr := NewManager()
	p := filepath.Join(t.TempDir(), "timeout.lock")
	g, err := mgr.Acquire(context.Background(), p, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Release()

	if _, err := mgr.Acquire(context.Background(), p, 100*time.Millisecond); err == nil {
		t.Fatal("expected timeout error when lock already held")
	}
}
