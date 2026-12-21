// Package netx provides pooled HTTP requests, accelerated downloads, and GitHub release queries.
package netx

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const defaultUserAgent = "fedora-update/1.0"

var sharedClient = &http.Client{
	Transport: &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
	},
}

// HTTPClient returns the shared connection-pooled HTTP client.
func HTTPClient() *http.Client {
	return sharedClient
}

// FastDownload downloads url to dest using aria2c (16 connections) when available,
// falling back to pooled Go net/http streaming. Subprocess output goes to logW (or io.Discard if nil).
func FastDownload(ctx context.Context, logW io.Writer, url, dest string) error {
	if logW == nil {
		logW = io.Discard
	}
	if _, err := exec.LookPath("aria2c"); err == nil {
		cmd := exec.CommandContext(ctx, "aria2c",
			"-x", "16", "-s", "16", "-k", "1M",
			"--file-allocation=none",
			"--console-log-level=error",
			"--summary-interval=0",
			"--allow-overwrite=true",
			"-d", filepath.Dir(dest),
			"-o", filepath.Base(dest),
			url,
		)
		cmd.Stdout = logW
		cmd.Stderr = logW
		if err := cmd.Run(); err == nil {
			if info, serr := os.Stat(dest); serr == nil && info.Size() > 0 {
				return nil
			}
		}
	}

	return HTTPDownload(ctx, url, dest)
}

// HTTPDownload streams url directly to dest using the shared pooled HTTP client.
func HTTPDownload(ctx context.Context, url, dest string) error {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build download request %s: %w", url, err)
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	resp, err := sharedClient.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download %s: unexpected HTTP %d", url, resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("create dir for %s: %w", dest, err)
	}
	out, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("create %s: %w", dest, err)
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		_ = os.Remove(dest)
		return fmt.Errorf("write %s: %w", dest, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close %s: %w", dest, err)
	}
	return nil
}

// HTTPGetBytes fetches url with timeout using the shared pooled client and returns response body bytes on 2xx.
func HTTPGetBytes(ctx context.Context, url string, timeout time.Duration, headers map[string]string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build GET %s: %w", url, err)
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := sharedClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	return body, nil
}
