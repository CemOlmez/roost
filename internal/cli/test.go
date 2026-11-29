package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/step"
	"github.com/cemolmez/roost/internal/steps"
	"github.com/cemolmez/roost/internal/ui"
)

// Limits for the recovery tests. A Windows PC with updates pending can take
// a while; past these, something is wrong.
var (
	testGoDown  = 5 * time.Minute
	testComeUp  = 15 * time.Minute
	testHealthy = 10 * time.Minute
	testEvery   = 5 * time.Second
)

// recoveryTest is one way of taking the box down.
type recoveryTest struct {
	use, short string
	// down takes the box down (or tells the user how); false = cancelled.
	down func(ctx context.Context, app *App, u *ui.UI, box string) bool
	// revive brings it back once it's offline (nil = it comes back by itself).
	revive func(ctx context.Context, app *App, u *ui.UI, cfg config.Config) error
	// neverBack explains a box that went down and didn't return.
	neverBack string
	// passed runs on the box after a successful test.
	passed func(ctx context.Context, app *App, u *ui.UI, box string)
}

func newTestCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "test",
		Short: "Prove the box recovers by itself (run on your laptop)",
		Long: `Takes the box down and watches it come back by itself: back on the network,
logged in, WSL running, Remote Control connected. Run it from a client.

  roost test reboot      restarts the box remotely, then watches
  roost test power-cut   you pull the plug, roost watches the PC power on by
                         itself; a pass also confirms the BIOS step
  roost test wake        puts the box to sleep, wakes it through your waker
  roost test wake-from-off  shuts it down, wakes it through your waker`,
	}
	for _, t := range []recoveryTest{rebootTest(), powerCutTest(), wakeTest(false), wakeTest(true)} {
		cmd.AddCommand(t.command(app))
	}
	return cmd
}

func rebootTest() recoveryTest {
	return recoveryTest{
		use:   "reboot",
		short: "Restart the box remotely and watch it come back by itself",
		down: func(ctx context.Context, app *App, u *ui.UI, box string) bool {
			u.Println("  This restarts " + box + " now. Anything unsaved on it (open Windows apps) is lost.")
			if !u.Confirm("Restart "+box+"?", false) {
				return false
			}
			if _, err := steps.SSHBox(ctx, app.Host, box, "/mnt/c/Windows/System32/shutdown.exe /r /t 5 /c roost-test"); err != nil {
				u.Warn("couldn't restart it remotely (" + err.Error() + ")")
				u.Hint("Restart it yourself now: Start → Power → Restart. roost keeps watching.")
			}
			return true
		},
		neverBack: "It didn't come back. Usually Windows is waiting at the login screen (check: windows-autologon), or an update is still installing.",
	}
}

func wakeTest(off bool) recoveryTest {
	use, how, never := "wake", "sleep", "It didn't wake from sleep. In the BIOS enable Wake on LAN / Power On by PCI-E; in Windows the network card's \"Wake on Magic Packet\" (roost sets it); the box must be on Ethernet."
	if off {
		use, how, never = "wake-from-off", "shut down", "It didn't wake from a full shutdown. In the BIOS enable Wake on LAN and turn off ErP/EuP (it cuts network power when off). Sleep (roost test wake) may still work."
	}
	return recoveryTest{
		use:   use,
		short: "Make the box " + how + ", wake it through your waker, and watch it come back",
		down: func(ctx context.Context, app *App, u *ui.UI, box string) bool {
			cfg, _, _ := loadConfig(app)
			u.Println("  This makes " + box + " " + how + " now, then wakes it through " + wakerName(cfg) + ".")
			if !u.Confirm("Go ahead?", false) {
				return false
			}
			if err := sleepBox(ctx, app, cfg, off); err != nil {
				u.Warn("couldn't do it remotely (" + err.Error() + "); do it yourself now. roost keeps watching.")
			}
			return true
		},
		revive: func(ctx context.Context, app *App, u *ui.UI, cfg config.Config) error {
			if err := wakeBox(ctx, app, cfg); err != nil {
				return err
			}
			u.OK("wake signal sent through " + wakerName(cfg))
			return nil
		},
		neverBack: never,
	}
}

func powerCutTest() recoveryTest {
	return recoveryTest{
		use:   "power-cut",
		short: "Pull the box's plug and watch it power on and come back by itself",
		down: func(_ context.Context, _ *App, u *ui.UI, box string) bool {
			u.Println("  Pull " + box + "'s power cable (or switch it off at the wall). Don't shut Windows down first.")
			u.Println("  Wait about 10 seconds, then plug it back in. Don't press the power button.")
			_, ok := u.Prompt("Press Enter once you've pulled the plug:")
			return ok
		},
		neverBack: "It didn't power on by itself. In the BIOS, set \"Restore on AC Power Loss\" (or \"After Power Failure\") to Power On, and turn off ErP/EuP.",
		passed: func(ctx context.Context, app *App, u *ui.UI, box string) {
			if _, err := steps.SSHBox(ctx, app.Host, box, "$HOME/.local/bin/roost confirm bios"); err == nil {
				u.OK("BIOS power-on setting proven by a real power cut (marked done on " + box + ")")
			}
		},
	}
}

func (t recoveryTest) command(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   t.use,
		Short: t.short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			cfg, ok, err := loadConfig(app)
			if err != nil {
				return err
			}
			if !ok || cfg.Role != config.RoleClient {
				return errors.New("run this on your laptop (a client), where roost can watch the box from outside")
			}
			box := steps.BoxName(cfg)
			u := ui.New(app.Out, app.In)
			u.Heading("roost test " + t.use + " — " + box)

			bad, err := steps.BoxDoctor(ctx, app.Host, box)
			if err != nil {
				return fmt.Errorf("can't check %s first: %w", box, err)
			}
			if len(bad) > 0 {
				return fmt.Errorf("%s isn't fully set up yet (%s); fix that first, then test", box, outcomeIDs(bad))
			}
			u.OK(box + " is healthy right now")

			if !t.down(ctx, app, u, box) {
				return nil
			}
			w := app.watcher()
			start := w.now()
			if ok := w.until(ctx, testGoDown, func() bool { return !steps.PingBox(ctx, app.Host, box) }); !ok {
				u.Fail(box + " never went offline, so nothing was tested.")
				return errUnhealthy
			}
			u.OK("offline")
			if t.revive != nil {
				if err := t.revive(ctx, app, u, cfg); err != nil {
					u.Fail(err.Error())
					return errUnhealthy
				}
			}

			if ok := w.until(ctx, testComeUp, func() bool { return steps.PingBox(ctx, app.Host, box) }); !ok {
				u.Fail(fmt.Sprintf("%s is still offline after %s.", box, testComeUp))
				u.Hint(t.neverBack)
				return errUnhealthy
			}
			u.OK(fmt.Sprintf("back on the network after %s", w.since(start)))

			var last []string
			if ok := w.until(ctx, testHealthy, func() bool {
				bad, err := steps.BoxDoctor(ctx, app.Host, box)
				if err != nil {
					last = []string{err.Error()}
					return false
				}
				last = []string{outcomeIDs(bad)}
				return len(bad) == 0
			}); !ok {
				u.Fail(box + " came back but isn't fully working: " + strings.Join(last, "; "))
				u.Hint("See what's wrong: roost attach, then roost doctor")
				return errUnhealthy
			}
			u.OK(fmt.Sprintf("logged in, WSL running, Remote Control connected after %s", w.since(start)))
			if t.passed != nil {
				t.passed(ctx, app, u, box)
			}
			u.Println()
			u.Println(u.Bold("Passed: " + box + " recovers by itself."))
			return nil
		},
	}
}

func outcomeIDs(bad []step.Outcome) string {
	ids := make([]string, 0, len(bad))
	for _, o := range bad {
		ids = append(ids, o.ID)
	}
	return strings.Join(ids, ", ")
}

// watcher polls a condition until it holds or a limit passes. App.Sleep and
// App.Now replace real time in tests.
type watcher struct {
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
}

func (app *App) watcher() watcher {
	w := watcher{now: app.Now, sleep: app.Sleep}
	if w.now == nil {
		w.now = time.Now
	}
	if w.sleep == nil {
		w.sleep = func(ctx context.Context, d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d):
				return nil
			}
		}
	}
	return w
}

func (w watcher) since(t time.Time) time.Duration { return w.now().Sub(t).Round(time.Second) }

// until reports whether cond held before limit passed.
func (w watcher) until(ctx context.Context, limit time.Duration, cond func() bool) bool {
	start := w.now()
	for {
		if cond() {
			return true
		}
		if w.now().Sub(start) >= limit || w.sleep(ctx, testEvery) != nil {
			return false
		}
	}
}
