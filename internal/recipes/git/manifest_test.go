package git

import (
	"strings"
	"testing"
)

func TestCanonicalProjects(t *testing.T) {
	projects := CanonicalProjects()
	if len(projects) != 39 {
		t.Fatalf("len(CanonicalProjects()) = %d, want 39", len(projects))
	}
	seen := make(map[string]bool, len(projects))
	for _, p := range projects {
		if p.Dir == "" {
			t.Fatal("empty Dir in CanonicalProjects")
		}
		if p.Dir == "update" {
			t.Fatal("CanonicalProjects must not contain update self-repo")
		}
		if seen[p.Dir] {
			t.Fatalf("duplicate Dir %q", p.Dir)
		}
		seen[p.Dir] = true
		if !strings.HasPrefix(p.URL, "https://github.com/jaygz316/") {
			t.Fatalf("%s: URL %q must use https://github.com/jaygz316/", p.Dir, p.URL)
		}
		if p.Branch == "" {
			t.Fatalf("%s: empty Branch", p.Dir)
		}
		hasUpName := p.UpstreamName != ""
		hasUpURL := p.UpstreamURL != ""
		if hasUpName != hasUpURL {
			t.Fatalf("%s: UpstreamName (%q) and UpstreamURL (%q) must both be set or both empty", p.Dir, p.UpstreamName, p.UpstreamURL)
		}
		if hasUpURL && !strings.HasPrefix(p.UpstreamURL, "https://") {
			t.Fatalf("%s: UpstreamURL %q must use https://", p.Dir, p.UpstreamURL)
		}
		if hasUpName && p.PrimaryRemote() == p.UpstreamName {
			t.Fatalf("%s: PrimaryRemote() %q must not equal UpstreamName", p.Dir, p.PrimaryRemote())
		}
	}
}
