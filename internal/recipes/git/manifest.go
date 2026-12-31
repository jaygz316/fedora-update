package git

// ProjectSpec describes a canonical repository expected in ~/projects.
type ProjectSpec struct {
	Dir          string
	URL          string
	Branch       string
	Remote       string // Primary remote name; defaults to "origin" when empty.
	UpstreamName string // Optional secondary upstream remote name ("upstream" or "origin").
	UpstreamURL  string // Optional secondary upstream remote URL.
}

// PrimaryRemote returns the remote name that tracks Jay's fork/repo.
func (p ProjectSpec) PrimaryRemote() string {
	if p.Remote != "" {
		return p.Remote
	}
	return "origin"
}

// CanonicalProjects returns the 39 non-update repositories mirrored from the main Fedora workstation.
func CanonicalProjects() []ProjectSpec {
	return []ProjectSpec{
		{Dir: "agent-config", URL: "https://github.com/jaygz316/agent-config.git", Branch: "main"},
		{Dir: "agy-plugins", URL: "https://github.com/jaygz316/agy-plugins.git", Branch: "main"},
		{Dir: "agy-tools", URL: "https://github.com/jaygz316/agy-tools.git", Branch: "main"},
		{Dir: "android-agy", URL: "https://github.com/jaygz316/android-agy.git", Branch: "main"},
		{Dir: "angler", URL: "https://github.com/jaygz316/angler.git", Branch: "main"},
		{Dir: "antigravity-docker", URL: "https://github.com/jaygz316/antigravity-docker.git", Branch: "main"},
		{
			Dir:          "avbookshelf",
			URL:          "https://github.com/jaygz316/avbookshelf.git",
			Branch:       "master",
			UpstreamName: "upstream",
			UpstreamURL:  "https://github.com/advplyr/audiobookshelf.git",
		},
		{
			Dir:          "bookorbit",
			URL:          "https://github.com/jaygz316/bookorbit.git",
			Branch:       "main",
			Remote:       "jay",
			UpstreamName: "origin",
			UpstreamURL:  "https://github.com/bookorbit/bookorbit.git",
		},
		{Dir: "bound", URL: "https://github.com/jaygz316/bound.git", Branch: "main"},
		{Dir: "cb-radio", URL: "https://github.com/jaygz316/cb-radio.git", Branch: "master"},
		{Dir: "cielo-launcher", URL: "https://github.com/jaygz316/cielo.git", Branch: "master"},
		{Dir: "civail", URL: "https://github.com/jaygz316/civail.git", Branch: "main"},
		{Dir: "clip-sync", URL: "https://github.com/jaygz316/clip-sync.git", Branch: "main"},
		{Dir: "company", URL: "https://github.com/jaygz316/company.git", Branch: "main"},
		{
			Dir:          "detached",
			URL:          "https://github.com/jaygz316/detached.git",
			Branch:       "main",
			Remote:       "jay",
			UpstreamName: "origin",
			UpstreamURL:  "https://github.com/moezakura/mux-pod.git",
		},
		{Dir: "discord-roxy", URL: "https://github.com/jaygz316/discord-roxy.git", Branch: "main"},
		{Dir: "divinity-copilot", URL: "https://github.com/jaygz316/divinity-copilot.git", Branch: "main"},
		{Dir: "dockerPulse", URL: "https://github.com/jaygz316/dockerPulse.git", Branch: "main"},
		{Dir: "fedora_cac_setup", URL: "https://github.com/jaygz316/fedora-cac-setup.git", Branch: "main"},
		{Dir: "google-docs-signature", URL: "https://github.com/jaygz316/google-docs-signature.git", Branch: "main"},
		{Dir: "herdr", URL: "https://github.com/jaygz316/herdr.git", Branch: "main"},
		{Dir: "homeassistant", URL: "https://github.com/jaygz316/homeassistant.git", Branch: "main"},
		{Dir: "homelab", URL: "https://github.com/jaygz316/homelab.git", Branch: "main"},
		{Dir: "homepage", URL: "https://github.com/jaygz316/homepage.git", Branch: "main"},
		{Dir: "hostlink", URL: "https://github.com/jaygz316/hostlink.git", Branch: "main"},
		{Dir: "jev-audit", URL: "https://github.com/jaygz316/jev-audit.git", Branch: "main"},
		{Dir: "lattice", URL: "https://github.com/jaygz316/lattice.git", Branch: "master"},
		{Dir: "localtube", URL: "https://github.com/jaygz316/localtube.git", Branch: "master"},
		{Dir: "mailroom", URL: "https://github.com/jaygz316/mailroom.git", Branch: "main"},
		{Dir: "milaccess", URL: "https://github.com/jaygz316/milaccess.git", Branch: "master"},
		{Dir: "milapps", URL: "https://github.com/jaygz316/milapps.git", Branch: "main"},
		{Dir: "project-triage", URL: "https://github.com/jaygz316/project-triage.git", Branch: "main"},
		{Dir: "respawn-agent", URL: "https://github.com/jaygz316/respawn-agent.git", Branch: "main"},
		{Dir: "rodmonster", URL: "https://github.com/jaygz316/rodmonster.git", Branch: "main"},
		{Dir: "sideDeck", URL: "https://github.com/jaygz316/SideDeck.git", Branch: "master"},
		{Dir: "snacko", URL: "https://github.com/jaygz316/snacko.git", Branch: "main"},
		{
			Dir:          "streamController-nvtop-plugin",
			URL:          "https://github.com/jaygz316/stream-controller-nvtop.git",
			Branch:       "main",
			UpstreamName: "upstream",
			UpstreamURL:  "https://github.com/StreamController/PluginTemplate.git",
		},
		{Dir: "train-problem", URL: "https://github.com/jaygz316/train-problem.git", Branch: "master"},
		{Dir: "youtube-ai-speed", URL: "https://github.com/jaygz316/smartspeed-ai.git", Branch: "main"},
	}
}
