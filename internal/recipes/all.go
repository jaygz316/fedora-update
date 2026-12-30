// Package recipes registers all 50 fedora-update recipes in canonical order.
package recipes

import (
	"github.com/jaygz316/fedora-update/internal/recipe"
	"github.com/jaygz316/fedora-update/internal/recipes/ai"
	"github.com/jaygz316/fedora-update/internal/recipes/cleanup"
	"github.com/jaygz316/fedora-update/internal/recipes/core"
	"github.com/jaygz316/fedora-update/internal/recipes/dev"
	"github.com/jaygz316/fedora-update/internal/recipes/dnf"
	"github.com/jaygz316/fedora-update/internal/recipes/firmware"
	"github.com/jaygz316/fedora-update/internal/recipes/flatpak"
	"github.com/jaygz316/fedora-update/internal/recipes/git"
	"github.com/jaygz316/fedora-update/internal/recipes/self"
	"github.com/jaygz316/fedora-update/internal/recipes/snap"
)

// All returns the complete ordered catalog of 50 maintenance recipes.
func All() []recipe.Recipe {
	return []recipe.Recipe{
		// Core baseline (23)
		core.CBuildTools(),
		core.PythonPip(),
		core.AstralUV(),
		core.NodeLTS(),
		core.NpmGlobal(),
		core.PythonCLISuite(),
		core.MicroEditor(),
		core.GitHubCLI(),
		core.RustToolchain(),
		core.BunRuntime(),
		core.GolangTooling(),
		core.DockerEngine(),
		core.AndroidSDK(),
		core.AndroidStudioCanary(),
		core.AntigravityDesktop(),
		core.AgyCLI(),
		core.HerdrCLI(),
		core.Syncthing(),
		core.AppManager(),
		core.RustDesk(),
		core.OpenLogi(),
		core.BambuStudio(),
		core.Hostlink(),

		// DNF packages (4)
		dnf.Upgrade(),
		dnf.Autoremove(),
		dnf.Clean(),
		dnf.InputActions(),

		// Flatpaks (2)
		flatpak.PruneUnused(),
		flatpak.Update(),

		// Snap (1)
		snap.Refresh(),

		// Firmware (1)
		firmware.LVFS(),

		// AI runtimes (4)
		ai.ClaudeCode(),
		ai.LMStudio(),
		ai.OllamaModels(),
		ai.NVBroadcast(),

		// Dev toolchains (6)
		dev.SDKMAN(),
		dev.GCloudSDK(),
		dev.VSCodeExtensions(),
		dev.AgentSkills(),
		dev.CustomPlugins(),
		dev.Distrobox(),

		// Git (2)
		git.Docs(),
		git.ProjectsSync(),

		// Self-update (1)
		self.SelfUpdate(),

		// Cleanup (6)
		cleanup.DockerPrune(),
		cleanup.Caches(),
		cleanup.JournalVacuum(),
		cleanup.SSDTrim(),
		cleanup.PodmanPrune(),
		cleanup.RebootCheck(),
	}
}
