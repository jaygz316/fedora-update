package netx

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/env"
)

var (
	ghLookOnce sync.Once
	ghPath     string
)

func hasGH() bool {
	ghLookOnce.Do(func() {
		if p, err := exec.LookPath("gh"); err == nil {
			ghPath = p
		}
	})
	return ghPath != ""
}

// GitHubAsset represents a single release asset returned by GitHub or gh CLI.
type GitHubAsset struct {
	Name               string `json:"name"`
	URL                string `json:"url"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// DownloadURL returns the asset's browser download URL, falling back to URL (gh release view schema).
func (a GitHubAsset) DownloadURL() string {
	if a.BrowserDownloadURL != "" {
		return a.BrowserDownloadURL
	}
	return a.URL
}

// GitHubRelease models the subset of GitHub Release fields used by update recipes.
type GitHubRelease struct {
	TagName    string        `json:"tag_name"`
	TagNameAlt string        `json:"tagName"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	Assets     []GitHubAsset `json:"assets"`
}

// Tag returns TagName or TagNameAlt depending on whether gh CLI or REST API decoded the payload.
func (r GitHubRelease) Tag() string {
	if r.TagName != "" {
		return r.TagName
	}
	return r.TagNameAlt
}

// LatestGitHubRelease queries the latest release for repo (owner/name) via gh CLI first,
// falling back to GitHub's REST API.
func LatestGitHubRelease(ctx context.Context, repo string) (GitHubRelease, error) {
	if hasGH() {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		cmd := exec.CommandContext(cctx, ghPath, "release", "view", "-R", repo, "--json", "tagName,assets")
		cmd.Env = env.CleanColorEnv()
		out, err := cmd.Output()
		cancel()
		if err == nil {
			var rel GitHubRelease
			if json.Unmarshal(out, &rel) == nil && rel.Tag() != "" {
				return rel, nil
			}
		}
	}

	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	body, err := HTTPGetBytes(ctx, url, 10*time.Second, map[string]string{
		"Accept": "application/vnd.github+json",
	})
	if err != nil {
		return GitHubRelease{}, err
	}
	var rel GitHubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return GitHubRelease{}, fmt.Errorf("decode GitHub release for %s: %w", repo, err)
	}
	return rel, nil
}

// ListGitHubReleases fetches up to perPage recent releases via gh api, falling back to REST API.
func ListGitHubReleases(ctx context.Context, repo string, perPage int) ([]GitHubRelease, error) {
	endpoint := fmt.Sprintf("repos/%s/releases?per_page=%d", repo, perPage)
	if hasGH() {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		cmd := exec.CommandContext(cctx, ghPath, "api", endpoint)
		cmd.Env = env.CleanColorEnv()
		out, err := cmd.Output()
		cancel()
		if err == nil {
			var rels []GitHubRelease
			if json.Unmarshal(out, &rels) == nil && len(rels) > 0 {
				return rels, nil
			}
		}
	}

	url := "https://api.github.com/" + endpoint
	body, err := HTTPGetBytes(ctx, url, 15*time.Second, map[string]string{
		"Accept": "application/vnd.github+json",
	})
	if err != nil {
		return nil, err
	}
	var rels []GitHubRelease
	if err := json.Unmarshal(body, &rels); err != nil {
		return nil, fmt.Errorf("decode GitHub releases for %s: %w", repo, err)
	}
	return rels, nil
}
