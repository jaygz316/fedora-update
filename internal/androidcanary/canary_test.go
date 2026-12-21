package androidcanary

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveFromPreviewPage(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/preview":
			_, _ = fmt.Fprintf(w, `<a data-category="canary_linux_bundle_download" href="%s/dl/studio.tar.gz" data-text="Download Android Studio Meerkat | 2024.3.1 Canary 2">x</a>`, srv.URL)
		case "/updates.xml":
			_, _ = w.Write([]byte(`<products><product name="Android Studio"><channel id="AI-1-eap"><build number="243.1234" version="Meerkat | 2024.3.1 Canary 2"/></channel></product></products>`))
		case "/dl/studio.tar.gz":
			w.WriteHeader(http.StatusPartialContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.PreviewURL = srv.URL + "/preview"
	cfg.UpdatesXML = srv.URL + "/updates.xml"
	cfg.CDNBaseURL = srv.URL + "/cdn"

	meta, err := Resolve(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if meta.Build != "243.1234" || meta.Version != "Android Studio Meerkat | 2024.3.1 Canary 2" {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
}

func TestResolveFromUpdatesXMLFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/preview":
			_, _ = w.Write([]byte(`<html>no links</html>`))
		case "/updates.xml":
			_, _ = w.Write([]byte(`<products><product name="Android Studio"><channel id="AI-1-eap"><build number="251.999" version="Narwhal 2 | 2025.1.1 Canary 3"/></channel></product></products>`))
		case "/cdn/2025.1.1.3/android-studio-narwhal2-canary3-linux.tar.gz":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := DefaultConfig()
	cfg.PreviewURL = srv.URL + "/preview"
	cfg.UpdatesXML = srv.URL + "/updates.xml"
	cfg.CDNBaseURL = srv.URL + "/cdn"

	meta, err := Resolve(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Resolve fallback failed: %v", err)
	}
	if meta.Build != "251.999" || meta.Version != "Android Studio Narwhal 2 | 2025.1.1 Canary 3" {
		t.Fatalf("unexpected fallback metadata: %+v", meta)
	}
}
