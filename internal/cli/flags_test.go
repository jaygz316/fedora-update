package cli

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		want Options
	}{
		{
			name: "default update",
			argv: []string{"update"},
			want: Options{},
		},
		{
			name: "update-all implies trim",
			argv: []string{"/home/jay/.local/bin/update-all", "--dry-run"},
			want: Options{DoTrim: true, DryRun: true, OrigArgs: []string{"--dry-run"}},
		},
		{
			name: "install subcommand",
			argv: []string{"update", "install"},
			want: Options{Command: "install", OrigArgs: []string{"install"}},
		},
		{
			name: "sync-agents with watcher",
			argv: []string{"update", "sync-agents", "--install-watcher"},
			want: Options{Command: "sync-agents", InstallWatcher: true, OrigArgs: []string{"sync-agents", "--install-watcher"}},
		},
		{
			name: "app menu bare",
			argv: []string{"update", "--app", "--dry-run"},
			want: Options{AppMenu: true, DryRun: true, OrigArgs: []string{"--app", "--dry-run"}},
		},
		{
			name: "app query csv",
			argv: []string{"update", "-a", "rustdesk,bambu-studio"},
			want: Options{AppQueries: []string{"rustdesk", "bambu-studio"}, OrigArgs: []string{"-a", "rustdesk,bambu-studio"}},
		},
		{
			name: "app equals empty opens menu",
			argv: []string{"update", "--app="},
			want: Options{AppMenu: true, OrigArgs: []string{"--app="}},
		},
		{
			name: "app equals value",
			argv: []string{"update", "--app=hostlink"},
			want: Options{AppQueries: []string{"hostlink"}, OrigArgs: []string{"--app=hostlink"}},
		},
		{
			name: "force bare",
			argv: []string{"update", "--force"},
			want: Options{ForceUpdate: true, OrigArgs: []string{"--force"}},
		},
		{
			name: "force targets equals",
			argv: []string{"update", "--force=rustdesk,vscode"},
			want: Options{ForceTargets: []string{"rustdesk", "vscode"}, OrigArgs: []string{"--force=rustdesk,vscode"}},
		},
		{
			name: "force targets next arg",
			argv: []string{"update", "-f", "openlogi"},
			want: Options{ForceTargets: []string{"openlogi"}, OrigArgs: []string{"-f", "openlogi"}},
		},
		{
			name: "restart implies force and firmware",
			argv: []string{"update", "-r", "--only=self", "-n"},
			want: Options{AutoRestart: true, FirmwareUpdate: true, ForceUpdate: true, OnlyModule: "self", DryRun: true, OrigArgs: []string{"-r", "--only=self", "-n"}},
		},
		{
			name: "only and skip repeated",
			argv: []string{"update", "--only", "core", "--skip=dnf,flatpak", "--skip", "snap"},
			want: Options{OnlyModule: "core", SkipModules: []string{"dnf", "flatpak", "snap"}, OrigArgs: []string{"--only", "core", "--skip=dnf,flatpak", "--skip", "snap"}},
		},
		{
			name: "plain flag",
			argv: []string{"update", "--plain", "--dry-run"},
			want: Options{Plain: true, DryRun: true, OrigArgs: []string{"--plain", "--dry-run"}},
		},
		{
			name: "no-tui flag",
			argv: []string{"update", "--no-tui"},
			want: Options{Plain: true, OrigArgs: []string{"--no-tui"}},
		},
		{
			name: "help flag",
			argv: []string{"update", "--help"},
			want: Options{ShowHelp: true, OrigArgs: []string{"--help"}},
		},
		{
			name: "version flag long",
			argv: []string{"update", "--version"},
			want: Options{ShowVersion: true, OrigArgs: []string{"--version"}},
		},
		{
			name: "version flag short",
			argv: []string{"update", "-v"},
			want: Options{ShowVersion: true, OrigArgs: []string{"-v"}},
		},
		{
			name: "version subcommand",
			argv: []string{"update", "version"},
			want: Options{ShowVersion: true, OrigArgs: []string{"version"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Parse(tc.argv)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Parse(%v)\n got: %+v\nwant: %+v", tc.argv, got, tc.want)
			}
		})
	}
}
