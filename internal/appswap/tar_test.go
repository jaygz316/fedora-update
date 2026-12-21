package appswap

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/jaygz316/fedora-update/internal/ui"
)

func buildTestTarGz(t *testing.T, topDir, fileName, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	name := fileName
	if topDir != "" {
		name = topDir + "/" + fileName
		if err := tw.WriteHeader(&tar.Header{Name: topDir + "/", Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSyncTarAppAtomicSwap(t *testing.T) {
	payload := buildTestTarGz(t, "App-v2", "hello.txt", "world-v2")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	base := t.TempDir()
	target := filepath.Join(base, "my-app")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "hello.txt"), []byte("world-v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	var termBuf, logBuf bytes.Buffer
	launched := false
	err := SyncTarApp(context.Background(), TarParams{
		AppName:     "TestApp",
		TargetDir:   target,
		DownloadURL: srv.URL,
		LatestVer:   "2.0.0",
		CurrentVer:  "1.0.0",
		LauncherFn:  func() { launched = true },
		Log:         ui.NewLogger(&termBuf, &logBuf),
	})
	if err != nil {
		t.Fatalf("SyncTarApp failed: %v", err)
	}
	if !launched {
		t.Error("expected LauncherFn to be invoked")
	}
	got, err := os.ReadFile(filepath.Join(target, "hello.txt"))
	if err != nil || string(got) != "world-v2" {
		t.Fatalf("hello.txt = %q (err=%v), want world-v2", string(got), err)
	}
	ver, err := os.ReadFile(filepath.Join(target, ".version"))
	if err != nil || string(ver) != "2.0.0\n" {
		t.Fatalf(".version = %q (err=%v), want 2.0.0\\n", string(ver), err)
	}
}
