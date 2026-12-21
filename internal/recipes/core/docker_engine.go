package core

import (
	"context"
	"os"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// DockerEngine installs Docker CE + Compose plugin if missing and ensures the daemon is active.
func DockerEngine() recipe.Recipe {
	return recipe.Recipe{
		Module: "core",
		Slug:   "docker-engine",
		Title:  "Docker Engine & Docker Compose",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: Docker Engine & Docker Compose")
			if _, ok := execx.LookPath("docker"); !ok {
				rc.Log.Bootstrap("Installing Docker CE + Compose plugin...")
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "-y", "install", "dnf-plugins-core")
				if err := rc.Exec.RunOrDry(ctx, "sudo", "dnf", "config-manager", "--add-repo", "https://download.docker.com/linux/fedora/docker-ce.repo"); err != nil {
					_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "config-manager", "addrepo", "--from-repofile=https://download.docker.com/linux/fedora/docker-ce.repo")
				}
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "install", "-y", "docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin", "docker-compose-plugin")
				_ = rc.Exec.RunOrDry(ctx, "sudo", "systemctl", "enable", "--now", "docker")
				_ = rc.Exec.RunOrDry(ctx, "sudo", "usermod", "-aG", "docker", os.Getenv("USER"))
				rc.Log.Ok("Docker installed and service activated.")
				return nil
			}
			if !rc.Opts.DryRun {
				if _, err := rc.Exec.Output(ctx, "systemctl", "is-active", "--quiet", "docker"); err != nil {
					_ = rc.Exec.RunSilentLog(ctx, "sudo", "systemctl", "enable", "--now", "docker")
				}
			}
			rc.Log.Ok("Docker Engine active.")
			return nil
		},
	}
}
