// Package netx provides accelerated downloads and GitHub release queries.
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

// FastDownload downloads url to dest using aria2c (16 connections) when available,
// falling back to Go net/http streaming.
func FastDownload(ctx context.Context, logFilePath, url, dest string) error {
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
		if logFilePath != "" {
			if lf, err := os.OpenFile(logFilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
				cmd.Stdout = lf
				cmd.Stderr = lf
				err = cmd.Run()
				_ = lf.Close()
				if err == nil {
					if info, serr := os.Stat(dest); serr == nil && info.Size() > 0 {
						return nil
					}
				}
			}
		} else if err := cmd.Run(); err == nil {
			if info, serr := os.Stat(dest); serr == nil && info.Size() > 0 {
				return nil
			}
		}
	}

	return HTTPDownload(ctx, url, dest)
}

// HTTPDownload streams url directly to dest using net/http.
func HTTPDownload(ctx context.Context, url, dest string) error {
	client := &http.Client{Timeout: 30 * time.Minute}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("build download request %s: %w", url, err)
	}
	resp, err := client.Do(req)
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

// HTTPGetBytes fetches url with timeout and returns response body bytes on 2xx.
func HTTPGetBytes(ctx context.Context, url string, timeout time.Duration, headers map[string]string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build GET %s: %w", url, err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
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
