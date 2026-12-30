package dev

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/ui"
)

func TestCustomPluginsDryRun(t *testing.T) {
	r := CustomPlugins()
	if r.ID() != "dev/custom-plugins" {
		t.Fatalf("unexpected ID: %q", r.ID())
	}
	var buf strings.Builder
	log := ui.NewLogger(&buf, &buf)
	rc := &recipe.Context{
		Opts:    cli.Options{DryRun: true},
		HomeDir: t.TempDir(),
		Log:     log,
	}
	if err := r.Run(context.Background(), rc); err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if !strings.Contains(buf.String(), "[DRY-RUN]") {
		t.Fatalf("expected dry-run log output, got: %s", buf.String())
	}
}

func TestAgyPluginsStampPath(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "")
	got := agyPluginsStampPath("/home/tester")
	want := filepath.Join("/home/tester", ".cache", "fedora-update", "agy-plugins.sha")
	if got != want {
		t.Fatalf("agyPluginsStampPath() = %q, want %q", got, want)
	}

	t.Setenv("XDG_CACHE_HOME", "/tmp/custom-cache")
	got = agyPluginsStampPath("/home/tester")
	want = filepath.Join("/tmp/custom-cache", "fedora-update", "agy-plugins.sha")
	if got != want {
		t.Fatalf("agyPluginsStampPath() with XDG_CACHE_HOME = %q, want %q", got, want)
	}
}
