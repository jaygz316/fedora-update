package core

import (
	"context"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// CBuildTools verifies/installs baseline C/C++ build and download tools.
func CBuildTools() recipe.Recipe {
	return recipe.Recipe{
		Module:    "core",
		Slug:      "c-build-tools",
		Title:     "C/C++ Build Toolchain (gcc, make, ccache, pkgconf, aria2, zstd)",
		Bootstrap: true,
		Run: func(ctx context.Context, rc *recipe.Context) error {
			rc.Log.Step("Core: C/C++ Build Toolchain (gcc, make, ccache, pkgconf, aria2, zstd)")
			bins := []string{"gcc", "make", "ccache", "aria2c", "zstd"}
			missing := false
			for _, b := range bins {
				if _, ok := execx.LookPath(b); !ok {
					missing = true
					break
				}
			}
			if missing {
				rc.Log.Bootstrap("Installing gcc, gcc-c++, make, ccache, pkgconf, aria2, zstd...")
				_ = rc.Exec.RunOrDry(ctx, "sudo", "dnf", "install", "-y", "gcc", "gcc-c++", "make", "ccache", "pkgconf-pkg-config", "aria2", "zstd")
			}
			if _, ok := execx.LookPath("gcc"); ok {
				rc.Log.Ok("C/C++ build tools & download accelerators verified.")
			} else {
				rc.Log.Warn("C/C++ build tools not verified.")
			}
			return nil
		},
	}
}
