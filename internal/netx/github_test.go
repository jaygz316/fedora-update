package netx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHTTPDownloadAndGetBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test") == "1" {
			_, _ = w.Write([]byte("header-ok"))
			return
		}
		_, _ = w.Write([]byte("payload-bytes"))
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "sub", "file.bin")
	if err := HTTPDownload(context.Background(), srv.URL, dest); err != nil {
		t.Fatalf("HTTPDownload failed: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "payload-bytes" {
		t.Fatalf("got %q (err=%v), want %q", string(got), err, "payload-bytes")
	}

	b, err := HTTPGetBytes(context.Background(), srv.URL, 2*time.Second, map[string]string{"X-Test": "1"})
	if err != nil || string(b) != "header-ok" {
		t.Fatalf("HTTPGetBytes = %q (err=%v), want header-ok", string(b), err)
	}
}

func TestGitHubReleaseHelpers(t *testing.T) {
	r := GitHubRelease{TagNameAlt: "v1.2.3", Assets: []GitHubAsset{{URL: "https://example/a.rpm"}}}
	if r.Tag() != "v1.2.3" {
		t.Fatalf("Tag() = %q", r.Tag())
	}
	if r.Assets[0].DownloadURL() != "https://example/a.rpm" {
		t.Fatalf("DownloadURL() = %q", r.Assets[0].DownloadURL())
	}
}
