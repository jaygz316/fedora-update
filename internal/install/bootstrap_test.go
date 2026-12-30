package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureSymlinksAndSyncthingRewrite(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	_ = os.MkdirAll(bin, 0o755)
	exe := filepath.Join(home, "repo", "bin", "update")
	_ = os.MkdirAll(filepath.Dir(exe), 0o755)
	_ = os.WriteFile(exe, []byte("bin"), 0o755)

	if err := EnsureSymlinks(bin, exe, false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"update", "update-all"} {
		got, err := os.Readlink(filepath.Join(bin, name))
		if err != nil || got != exe {
			t.Fatalf("%s symlink = %q (err=%v), want %q", name, got, err, exe)
		}
	}

	cfg := filepath.Join(home, "config.xml")
	_ = os.WriteFile(cfg, []byte(`<gui><address>127.0.0.1:8384</address></gui>`), 0o600)
	if !RewriteSyncthingAddr(cfg) {
		t.Fatal("expected RewriteSyncthingAddr to return true")
	}
	out, _ := os.ReadFile(cfg)
	if !strings.Contains(string(out), "<address>0.0.0.0:8384</address>") {
		t.Fatalf("unexpected config.xml: %s", string(out))
	}
	if RewriteSyncthingAddr(cfg) {
		t.Fatal("expected second RewriteSyncthingAddr to return false")
	}
}

func TestPluginsSyncServiceUnit(t *testing.T) {
	unit := PluginsSyncServiceUnit("/home/jay/.local/bin/update")
	for _, want := range []string{
		"After=network-online.target",
		"ExecStart=/home/jay/.local/bin/update --app custom-plugins --plain",
		"WantedBy=default.target",
	} {
		if !strings.Contains(unit, want) {
			t.Fatalf("unit missing %q:\n%s", want, unit)
		}
	}
}
