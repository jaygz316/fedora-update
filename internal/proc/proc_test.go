package proc

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseStatWithSpacesAndParens(t *testing.T) {
	raw := "12345 (my (weird) proc) S 999 100 100"
	comm, ppid, ok := parseStat(raw)
	if !ok {
		t.Fatal("expected parseStat to succeed")
	}
	if comm != "my (weird) proc" || ppid != 999 {
		t.Fatalf("got comm=%q ppid=%d, want %q and 999", comm, ppid, "my (weird) proc")
	}
}

func TestReadRSSKB(t *testing.T) {
	dir := t.TempDir()
	pdir := filepath.Join(dir, "42")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	status := "Name:\tplasmashell\nVmRSS:\t  512000 kB\n"
	if err := os.WriteFile(filepath.Join(pdir, "status"), []byte(status), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadRSSKB(dir, 42); got != 512000 {
		t.Fatalf("ReadRSSKB = %d, want 512000", got)
	}
}

func TestAppMatchers(t *testing.T) {
	procs := []Info{
		{PID: 1001, Comm: "antigravity", Cmdline: "/home/jay/.local/opt/antigravity/antigravity --no-sandbox"},
		{PID: 1002, Comm: "antigravity", Cmdline: "/home/jay/.local/opt/antigravity/antigravity-ide"},
		{PID: 1003, Comm: "rustdesk", Cmdline: "/usr/bin/rustdesk --service"},
		{PID: 1004, Comm: "rustdesk", Cmdline: "/usr/bin/rustdesk"},
		{PID: 1005, Comm: "herdr", Cmdline: "herdr server"},
		{PID: 1006, Comm: "herdr", Cmdline: "herdr chat"},
		{PID: 1007, Comm: "java", Cmdline: "/opt/android-studio-preview/jbr/bin/java com.intellij.idea.Main"},
		{PID: 1008, Comm: "bash", Cmdline: "/opt/android-studio-preview/bin/studio.sh"},
		{PID: 1009, Comm: "hostlink-linux", Cmdline: "/home/jay/.local/bin/hostlink-linux"},
		{PID: 1010, Comm: "openlogi-deskto", Cmdline: "openlogi-desktop"},
		{PID: 1011, Comm: "openlogi-desktop", Cmdline: "openlogi-desktop"},
	}

	if got := matchAntigravityDesktop(procs); !reflect.DeepEqual(got, []int{1001}) {
		t.Errorf("matchAntigravityDesktop = %v, want [1001]", got)
	}
	if got := matchRustDeskSession(procs); !reflect.DeepEqual(got, []int{1004}) {
		t.Errorf("matchRustDeskSession = %v, want [1004]", got)
	}
	if got := matchCLI(procs, "herdr"); !reflect.DeepEqual(got, []int{1006}) {
		t.Errorf("matchCLI(herdr) = %v, want [1006]", got)
	}
	if got := matchAndroidStudio(procs); !reflect.DeepEqual(got, []int{1007}) {
		t.Errorf("matchAndroidStudio = %v, want [1007]", got)
	}
	if got := matchExactComm(procs, "hostlink-linux"); !reflect.DeepEqual(got, []int{1009}) {
		t.Errorf("matchExactComm(hostlink-linux) = %v, want [1009]", got)
	}
	if got := matchExactComm(procs, "openlogi-desktop"); !reflect.DeepEqual(got, []int{1011}) {
		t.Errorf("matchExactComm(openlogi-desktop) = %v, want [1011]", got)
	}
}
