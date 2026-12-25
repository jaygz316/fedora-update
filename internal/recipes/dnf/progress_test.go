package dnf

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jaygz316/fedora-update/internal/ui"
)

func TestDNFProgressFullDNF5Transcript(t *testing.T) {
	var termBuf, logBuf bytes.Buffer
	log := ui.NewLogger(&termBuf, &logBuf)
	var progress []string
	log.SetHook(func(kind ui.LogEventKind, msg string) {
		if kind == ui.LogProgress || kind == ui.LogAction {
			progress = append(progress, msg)
		}
	})

	p := newDNFProgress(log)
	lines := []string{
		"Updating and loading repositories:",
		" Fedora 44 - x86_64 - Updates           100% |   6.0 KiB/s |   5.9 KiB |  00m01s",
		" RPM Fusion for Fedora 44 - Free - Upda 100% |   3.2 KiB/s |   3.2 KiB |  00m01s",
		"Last metadata expiration check: 0:00:56 ago on 2026-12-25 04:43:28.",
		"Repositories loaded.",
		"Package                                       Arch   Version            Repository        Size",
		"Upgrading:",
		" perl-Error                                   noarch 1:0.17032-1.fc44   updates        77.8 KiB",
		"   replacing perl-Error                       noarch 1:0.17030-3.fc44   updates        76.8 KiB",
		"Transaction Summary:",
		" Installing:         6 packages",
		" Upgrading:         28 packages",
		" Replacing:         28 packages",
		" Removing:           8 packages",
		"Total size of inbound packages is 485 MiB. Need to download 485 MiB.",
		"Downloading Packages:",
		"[1/34] perl-Error-1:0.17032-1.fc44.n  50% | 120.0 KiB/s |  20.0 KiB |  00m00s",
		"[1/34] perl-Error-1:0.17032-1.fc44.n 100% | 247.9 KiB/s |  41.2 KiB |  00m00s",
		"Total                                100% |  40.0 MiB/s | 485.0 MiB |  00m12s",
		"Running transaction",
		"[  3/340] Upgrading perl-Error-1:0.170 100% |  15.8 MiB/s |  81.0 KiB |  00m00s",
		"[  4/340] Verify package files",
		">>> Running post-transaction scriptlet: kernel-core-0:7.3.11-200.fc44.x86_64",
		"Complete!",
	}
	for _, line := range lines {
		p.Feed(line)
	}

	if !p.Changed() {
		t.Fatal("expected Changed() == true")
	}
	if p.NothingToDo() {
		t.Fatal("expected NothingToDo() == false")
	}
	wantSummary := "DNF upgrade complete (28 upgraded, 6 installed, 8 removed)."
	if got := p.Summary(); got != wantSummary {
		t.Fatalf("Summary() = %q, want %q", got, wantSummary)
	}

	termOut := termBuf.String()
	if strings.Contains(termOut, ui.Red) {
		t.Fatalf("did not expect perl-Error or normal lines to trigger red error styling:\n%s", termOut)
	}
	if !strings.Contains(logBuf.String(), "Last metadata expiration check:") {
		t.Fatalf("expected unmatched metadata line in log file:\n%s", logBuf.String())
	}

	joined := strings.Join(progress, "\n")
	for _, want := range []string{
		"Repo (1): Fedora 44 - x86_64 - Updates",
		"Repositories loaded (2 refreshed); resolving updates...",
		"Plan: 28 upgrading, 6 installing, 8 removing",
		"Downloading [1/34] perl-Error-1:0.17032-1.fc44.n (247.9 KiB/s, 41.2 KiB)",
		"Downloads complete (40.0 MiB/s, 485.0 MiB); preparing transaction...",
		"[3/340] Upgrading perl-Error-1:0.170",
		"[4/340] Verify package files",
		"Hook: Running post-transaction scriptlet: kernel-core-0:7.3.11-200.fc44.x86_64",
		"DNF transaction complete",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("progress events missing %q;\ngot:\n%s", want, joined)
		}
	}
}

func TestDNFProgressNothingToDoAndDNF4AndRealErrors(t *testing.T) {
	tests := []struct {
		name        string
		lines       []string
		wantChanged bool
		wantNoop    bool
		wantSummary string
		wantErrRed  bool
	}{
		{
			name:        "nothing to do",
			lines:       []string{"Updating and loading repositories:", "Repositories loaded.", "Nothing to do."},
			wantChanged: false,
			wantNoop:    true,
			wantSummary: "All DNF packages up to date.",
		},
		{
			name: "dnf4 download and transaction",
			lines: []string{
				"Dependencies resolved.",
				"Total download size: 12 M",
				"Downloading Packages:",
				"(1/2): foo-1.0.fc44.x86_64.rpm   10 MB/s | 6.0 MB  00:00",
				"Running transaction",
				"  Preparing        :                                                        1/1",
				"  Upgrading        : foo-1.0.fc44.x86_64                                    1/2",
				"Complete!",
			},
			wantChanged: true,
			wantNoop:    false,
			wantSummary: "DNF upgrade complete.",
		},
		{
			name:       "real error line",
			lines:      []string{"Error: Transaction failed due to missing dependency"},
			wantErrRed: true,
		},
		{
			name:       "perl-Error is not an error",
			lines:      []string{"  perl-Error  noarch 1:0.17032-1.fc44 updates 77.8 KiB"},
			wantErrRed: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var termBuf, logBuf bytes.Buffer
			log := ui.NewLogger(&termBuf, &logBuf)
			p := newDNFProgress(log)
			for _, l := range tc.lines {
				p.Feed(l)
			}
			if p.Changed() != tc.wantChanged {
				t.Fatalf("Changed() = %v, want %v", p.Changed(), tc.wantChanged)
			}
			if p.NothingToDo() != tc.wantNoop {
				t.Fatalf("NothingToDo() = %v, want %v", p.NothingToDo(), tc.wantNoop)
			}
			if tc.wantSummary != "" && p.Summary() != tc.wantSummary {
				t.Fatalf("Summary() = %q, want %q", p.Summary(), tc.wantSummary)
			}
			hasRed := strings.Contains(termBuf.String(), ui.Red)
			if hasRed != tc.wantErrRed {
				t.Fatalf("hasRed = %v, want %v (term=%q)", hasRed, tc.wantErrRed, termBuf.String())
			}
		})
	}
}
