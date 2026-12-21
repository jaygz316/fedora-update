// Package androidcanary resolves the latest Android Studio Canary Linux tarball metadata.
package androidcanary

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jaygz316/fedora-update/internal/netx"
)

// Metadata holds the resolved Android Studio Canary release info.
type Metadata struct {
	Version     string
	Build       string
	DownloadURL string
}

// Config allows overriding upstream URLs in tests.
type Config struct {
	PreviewURL  string
	UpdatesXML  string
	CDNBaseURL  string
	HTTPTimeout time.Duration
	Client      *http.Client
}

var (
	reURL1      = regexp.MustCompile(`data-category=["']canary_linux_bundle_download["'][^>]*href=["'](https?://[^\s"']+)["']`)
	reURL2      = regexp.MustCompile(`href=["'](https?://[^\s"']+android-studio[^\s"']*-linux\.tar\.gz)["'][^>]*data-category=["']canary_linux_bundle_download["']`)
	reTitle     = regexp.MustCompile(`data-text=["']Download (Android Studio [^\s"'][^"']*)["']`)
	reBuildName = regexp.MustCompile(`([A-Za-z]+)\s*(\d+)?\s*\|\s*([\d\.]+)\s+Canary\s+(\d+)`)
)

type updatesDoc struct {
	Channels []updatesChannel `xml:"product>channel"`
}

type updatesChannel struct {
	ID     string         `xml:"id,attr"`
	Builds []updatesBuild `xml:"build"`
}

type updatesBuild struct {
	Version string `xml:"version,attr"`
	Number  string `xml:"number,attr"`
}

// DefaultConfig returns Google's production Android Studio Canary endpoints.
func DefaultConfig() Config {
	return Config{
		PreviewURL:  "https://developer.android.com/studio/preview",
		UpdatesXML:  "https://dl.google.com/android/studio/patches/updates.xml",
		CDNBaseURL:  "https://edgedl.me.gvt1.com/android/studio/ide-zips",
		HTTPTimeout: 5 * time.Second,
		Client:      netx.HTTPClient(),
	}
}

// Resolve queries Google's preview page and AI-1-eap updates.xml channel.
func Resolve(ctx context.Context, cfg Config) (Metadata, error) {
	if cfg.Client == nil {
		cfg.Client = http.DefaultClient
	}
	if cfg.HTTPTimeout <= 0 {
		cfg.HTTPTimeout = 5 * time.Second
	}

	var meta Metadata

	// 1. Inspect developer.android.com preview page HTML
	if htmlBytes, err := fetch(ctx, cfg.Client, cfg.PreviewURL, cfg.HTTPTimeout); err == nil {
		html := string(htmlBytes)
		m := reURL1.FindStringSubmatch(html)
		if m == nil {
			m = reURL2.FindStringSubmatch(html)
		}
		if m != nil && checkURL(ctx, cfg.Client, m[1], 4*time.Second) {
			meta.DownloadURL = m[1]
			if mt := reTitle.FindStringSubmatch(html); mt != nil {
				meta.Version = mt[1]
			}
		}
	}

	// 2. Inspect updates.xml channel AI-1-eap
	if xmlBytes, err := fetch(ctx, cfg.Client, cfg.UpdatesXML, cfg.HTTPTimeout); err == nil {
		var doc updatesDoc
		if xml.Unmarshal(xmlBytes, &doc) == nil {
			var ch *updatesChannel
			for i := range doc.Channels {
				if doc.Channels[i].ID == "AI-1-eap" {
					ch = &doc.Channels[i]
					break
				}
			}
			if ch != nil {
				if meta.DownloadURL != "" {
					for _, b := range ch.Builds {
						if meta.Version != "" && (strings.Contains(meta.Version, b.Version) || strings.Contains(b.Version, meta.Version)) {
							meta.Build = b.Number
							break
						}
					}
					if meta.Build == "" && len(ch.Builds) > 0 {
						meta.Build = ch.Builds[0].Number
					}
				} else {
					limit := len(ch.Builds)
					if limit > 6 {
						limit = 6
					}
					for _, b := range ch.Builds[:limit] {
						m := reBuildName.FindStringSubmatch(b.Version)
						if m == nil {
							continue
						}
						codename := strings.ToLower(m[1])
						major := m[2]
						rel := m[3]
						canary := m[4]
						candURL := fmt.Sprintf("%s/%s.%s/android-studio-%s%s-canary%s-linux.tar.gz",
							strings.TrimRight(cfg.CDNBaseURL, "/"), rel, canary, codename, major, canary)
						if checkURL(ctx, cfg.Client, candURL, 4*time.Second) {
							meta.DownloadURL = candURL
							meta.Version = "Android Studio " + b.Version
							meta.Build = b.Number
							break
						}
					}
				}
			}
		}
	}

	if meta.DownloadURL == "" || meta.Version == "" {
		return Metadata{}, fmt.Errorf("canary metadata unavailable")
	}
	if meta.Build == "" {
		meta.Build = "none"
	}
	return meta, nil
}

func fetch(ctx context.Context, client *http.Client, url string, timeout time.Duration) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func checkURL(ctx context.Context, client *http.Client, url string, timeout time.Duration) bool {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Range", "bytes=0-10")
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent
}
