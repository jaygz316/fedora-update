package core

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/netx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

type pypiProjectResp struct {
	Info struct {
		Version string `json:"version"`
	} `json:"info"`
}

func parsePyPIVersion(body []byte) string {
	var resp pypiProjectResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return ""
	}
	return strings.TrimSpace(resp.Info.Version)
}

func installedPythonVersions(ctx context.Context, rc *recipe.Context, pkgs []string) (map[string]string, error) {
	const script = `import importlib.metadata as m, json, sys
out = {}
for p in sys.argv[1:]:
    try:
        out[p] = m.version(p)
    except m.PackageNotFoundError:
        out[p] = ""
print(json.dumps(out))`
	args := append([]string{"-c", script}, pkgs...)
	out, err := rc.Exec.Output(ctx, "python3", args...)
	if err != nil {
		return nil, err
	}
	versions := make(map[string]string, len(pkgs))
	if err := json.Unmarshal(out, &versions); err != nil {
		return nil, err
	}
	return versions, nil
}

func latestPyPIVersion(ctx context.Context, pkg string) string {
	body, err := netx.HTTPGetBytes(
		ctx,
		"https://pypi.org/pypi/"+pkg+"/json",
		3*time.Second,
		map[string]string{"User-Agent": "fedora-update/1.0"},
	)
	if err != nil {
		return ""
	}
	return parsePyPIVersion(body)
}

func pythonPackagesNeedUpgrade(ctx context.Context, rc *recipe.Context, pkgs []string) (bool, map[string]string) {
	if len(pkgs) == 0 {
		return false, map[string]string{}
	}
	var (
		installed map[string]string
		instErr   error
		latest    = make([]string, len(pkgs))
		wg        sync.WaitGroup
	)
	wg.Add(1 + len(pkgs))
	go func() {
		defer wg.Done()
		installed, instErr = installedPythonVersions(ctx, rc, pkgs)
	}()
	for i, pkg := range pkgs {
		go func(idx int, p string) {
			defer wg.Done()
			latest[idx] = latestPyPIVersion(ctx, p)
		}(i, pkg)
	}
	wg.Wait()

	if instErr != nil {
		return true, nil
	}
	for i, pkg := range pkgs {
		cur := installed[pkg]
		lat := latest[i]
		if cur == "" || lat == "" || cur != lat {
			return true, installed
		}
	}
	return false, installed
}
