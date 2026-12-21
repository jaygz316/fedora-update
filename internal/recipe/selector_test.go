package recipe

import (
	"context"
	"strings"
	"testing"

	"github.com/jaygz316/fedora-update/internal/cli"
	"github.com/jaygz316/fedora-update/internal/proc"
)

func sampleRecipes() []Recipe {
	noop := func(context.Context, *Context) error { return nil }
	return []Recipe{
		{Module: "core", Slug: "c-build-tools", Title: "C/C++ Build Toolchain", Bootstrap: true, Run: noop},
		{Module: "core", Slug: "android-studio-canary", Title: "Android Studio Latest Preview (Canary)", Run: noop},
		{Module: "core", Slug: "rustdesk", Title: "RustDesk Remote Desktop", RunningCheck: func(proc.Snapshot) bool { return true }, Run: noop},
		{Module: "core", Slug: "hostlink", Title: "Hostlink (Remote Desktop Client & Server)", Run: noop},
		{Module: "dev", Slug: "vscode-extensions", Title: "Visual Studio Code extensions", Run: noop},
		{Module: "cleanup", Slug: "ssd-trim", Title: "SSD TRIM", RequireTrim: true, Run: noop},
		{Module: "cleanup", Slug: "reboot-check", Title: "Reboot Check", RunLast: true, Run: noop},
	}
}

func TestMatchAndResolveQueries(t *testing.T) {
	recs := sampleRecipes()
	tests := []struct {
		query string
		want  string
	}{
		{"rustdesk", "core/rustdesk"},
		{"studio", "core/android-studio-canary"},
		{"vscode", "dev/vscode-extensions"},
		{"hostlink-linux", "core/hostlink"},
		{"core/rustdesk", "core/rustdesk"},
	}
	for _, tc := range tests {
		got := MatchByQuery(recs, tc.query)
		if len(got) != 1 || got[0].ID() != tc.want {
			t.Errorf("MatchByQuery(%q) = %+v, want [%s]", tc.query, got, tc.want)
		}
	}
	if _, err := ResolveAppQueries(recs, []string{"antigravity-ide"}); err == nil {
		t.Error("expected unknown query antigravity-ide to return error")
	}
}

func TestSelectInteractivelyNumbered(t *testing.T) {
	t.Setenv("UPDATE_NO_FZF", "1")
	recs := sampleRecipes()
	var out strings.Builder
	sel, err := SelectInteractively(recs, strings.NewReader("1\n"), &out)
	if err != nil {
		t.Fatal(err)
	}
	if !sel["core/rustdesk"] {
		t.Fatalf("expected running app core/rustdesk to be item 1, got %v\noutput:\n%s", sel, out.String())
	}
}

func TestComputeTotalStepsTrim(t *testing.T) {
	recs := sampleRecipes()
	noTrim := ComputeTotalSteps(recs, cli.Options{}, nil)
	withTrim := ComputeTotalSteps(recs, cli.Options{DoTrim: true}, nil)
	if withTrim != noTrim+1 {
		t.Fatalf("expected DoTrim to add 1 step: noTrim=%d withTrim=%d", noTrim, withTrim)
	}
}
