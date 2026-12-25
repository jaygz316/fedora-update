package flatpak

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jaygz316/fedora-update/internal/execx"
	"github.com/jaygz316/fedora-update/internal/recipe"
)

// Update masks downgraded Flatpaks, updates all applications and runtimes, and sweeps orphans.
func Update() recipe.Recipe {
	return recipe.Recipe{
		Module: "flatpak",
		Slug:   "update",
		Title:  "Updating applications and runtimes",
		Run: func(ctx context.Context, rc *recipe.Context) error {
			if _, ok := execx.LookPath("flatpak"); !ok {
				rc.Log.SkipStep("Flatpak Update", "flatpak not found")
				return nil
			}
			rc.Log.Step("Flatpaks: Updating applications and runtimes")
			if rc.Opts.DryRun {
				rc.Log.Action("Checking remotes for application and runtime updates...")
				if err := rc.Exec.RunOrDry(ctx, "flatpak", "update", "-y"); err != nil {
					rc.Log.Warn("Flatpak update had issues; trying --no-static-deltas...")
					_ = rc.Exec.RunOrDry(ctx, "flatpak", "update", "--no-static-deltas", "-y")
				}
				rc.Log.Ok("Flatpaks updated.")
				return nil
			}
			maskDowngradedFlatpaks(ctx, rc)
			rc.Log.Action("Checking remotes for application and runtime updates...")
			if err := runFlatpakUpdate(ctx, rc, "update", "-y"); err != nil {
				rc.Log.Warn("Flatpak update had issues; trying --no-static-deltas...")
				_ = runFlatpakUpdate(ctx, rc, "update", "--no-static-deltas", "-y")
			}
			_, _ = rc.Exec.Output(ctx, "flatpak", "uninstall", "--unused", "-y")
			rc.Log.Ok("Flatpaks updated.")
			return nil
		},
	}
}

func runFlatpakUpdate(ctx context.Context, rc *recipe.Context, args ...string) error {
	_, err := rc.Exec.StreamLines(ctx, "flatpak", args, nil, func(line string) {
		rc.Log.LogOnly(line + "\n")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			return
		}
		rc.Log.Progress(trimmed)
		for _, kw := range []string{"Updating", "Installing", "Downloading", "Nothing to do", "Updates complete"} {
			if strings.Contains(trimmed, kw) {
				rc.Log.Print("  " + trimmed + "\n")
				break
			}
		}
	})
	return err
}

type flatpakApp struct {
	app    string
	origin string
	inst   string
}

type maskAction struct {
	app    string
	inst   string
	action string // "", "mask", "unmask"
}

func maskDowngradedFlatpaks(ctx context.Context, rc *recipe.Context) {
	out, err := rc.Exec.Output(ctx, "flatpak", "list", "--app", "--columns=application,origin,installation")
	if err != nil {
		return
	}
	var apps []flatpakApp
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] == "" || fields[1] == "" {
			continue
		}
		inst := ""
		if len(fields) >= 3 {
			inst = fields[2]
		}
		apps = append(apps, flatpakApp{app: fields[0], origin: fields[1], inst: inst})
	}
	if len(apps) == 0 {
		return
	}
	rc.Log.Action(fmt.Sprintf("Checking %d Flatpak app(s) for upstream rollbacks...", len(apps)))

	arch := rc.Arch
	switch arch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	}

	// Fetch mask lists once per installation scope concurrently.
	var sysMasked, userMasked string
	var mwg sync.WaitGroup
	mwg.Add(2)
	go func() {
		defer mwg.Done()
		b, _ := rc.Exec.Output(ctx, "flatpak", "mask")
		sysMasked = string(b)
	}()
	go func() {
		defer mwg.Done()
		b, _ := rc.Exec.Output(ctx, "flatpak", "mask", "--user")
		userMasked = string(b)
	}()
	mwg.Wait()

	// Fan out read-only info + remote-info checks across 12 workers.
	decisions := make([]maskAction, len(apps))
	sem := make(chan struct{}, 12)
	var wg sync.WaitGroup
	for i, a := range apps {
		wg.Add(1)
		go func(idx int, fa flatpakApp) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			infoArgs := []string{"info"}
			masked := sysMasked
			if fa.inst == "user" {
				infoArgs = append(infoArgs, "--user")
				masked = userMasked
			} else if fa.inst != "" {
				infoArgs = append(infoArgs, "--"+fa.inst)
			}

			var localB, remoteB []byte
			var iwg sync.WaitGroup
			iwg.Add(2)
			go func() {
				defer iwg.Done()
				localB, _ = rc.Exec.Output(ctx, "flatpak", append(infoArgs, fa.app)...)
			}()
			go func() {
				defer iwg.Done()
				rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				remoteB, _ = rc.Exec.Output(rctx, "flatpak", "remote-info", fa.origin, "app/"+fa.app+"/"+arch+"/master")
			}()
			iwg.Wait()

			lts := parseFlatpakDate(string(localB))
			rts := parseFlatpakDate(string(remoteB))
			if lts.IsZero() || rts.IsZero() {
				return
			}
			if strings.Contains(masked, fa.app) {
				if rts.After(lts) {
					decisions[idx] = maskAction{app: fa.app, inst: fa.inst, action: "unmask"}
				}
				return
			}
			if lts.After(rts) {
				decisions[idx] = maskAction{app: fa.app, inst: fa.inst, action: "mask"}
			}
		}(i, a)
	}
	wg.Wait()

	// Apply mask mutations sequentially in deterministic order.
	for _, d := range decisions {
		if d.action == "" {
			continue
		}
		maskArgs := []string{"mask"}
		if d.inst == "user" {
			maskArgs = append(maskArgs, "--user")
		}
		if d.action == "unmask" {
			rc.Log.Info("Newer " + d.app + " upstream; unmasking...")
			_, _ = rc.Exec.Output(ctx, "flatpak", append(maskArgs, "--remove", d.app)...)
		} else {
			rc.Log.Info("Remote rollback for " + d.app + " detected; masking...")
			_, _ = rc.Exec.Output(ctx, "flatpak", append(maskArgs, d.app)...)
		}
	}
}

func parseFlatpakDate(info string) time.Time {
	for _, line := range strings.Split(info, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "Date:") {
			continue
		}
		val := strings.TrimSpace(strings.TrimPrefix(trimmed, "Date:"))
		fields := strings.Fields(val)
		if len(fields) >= 2 {
			val = fields[0] + " " + fields[1]
		}
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05 -0700"} {
			if t, err := time.Parse(layout, val); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}
