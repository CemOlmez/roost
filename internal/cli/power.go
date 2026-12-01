package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/steps"
	"github.com/cemolmez/roost/internal/ui"
)

// wakeWait is how long `roost wake` watches for the box to come online.
var wakeWait = 3 * time.Minute

func wakerName(cfg config.Config) string {
	if cfg.Waker != "" {
		return cfg.Waker
	}
	return config.DefaultWakerName
}

// hasWaker reports whether the client said it has one (unset counts as the
// default "pi", so `roost wake` works before init asked).
func hasWaker(cfg config.Config) bool { return cfg.Waker != steps.NoWaker }

// wakeBox sends the wake signal: directly on the waker, through the waker
// (over SSH) anywhere else.
func wakeBox(ctx context.Context, app *App, cfg config.Config) error {
	switch cfg.Role {
	case config.RoleWaker:
		if cfg.BoxMAC == "" {
			return errors.New("this waker doesn't know the box's network card yet; run: roost init")
		}
		return steps.SendWake(ctx, app.Host, cfg.BoxMAC)
	case config.RoleClient:
		if !hasWaker(cfg) {
			return errors.New("no waker set up (set one with: roost init --waker pi)")
		}
		waker := wakerName(cfg)
		if _, err := steps.SSHBox(ctx, app.Host, waker, "$HOME/.local/bin/roost wake --no-wait"); err != nil {
			return fmt.Errorf("couldn't ask %s to wake the box (is %s set up with roost as a waker, and online?): %w", waker, waker, err)
		}
		return nil
	}
	return errors.New("you're on the box: it's already awake")
}

func newWakeCmd(app *App) *cobra.Command {
	var noWait bool
	cmd := &cobra.Command{
		Use:   "wake",
		Short: "Turn the box on (through your waker, e.g. a Raspberry Pi at home)",
		Long: `Sends a Wake-on-LAN signal to the box. On the waker it sends it directly; on
your laptop it asks the waker over Tailscale SSH. From your phone: open Termius,
connect to the waker, and run roost wake.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			cfg, ok, err := loadConfig(app)
			if err != nil {
				return err
			}
			if !ok {
				return config.ErrNotFound
			}
			box := steps.BoxName(cfg)
			u := ui.New(app.Out, app.In)
			if err := wakeBox(ctx, app, cfg); err != nil {
				return err
			}
			u.OK("wake signal sent to " + box)
			if noWait {
				return nil
			}
			w := app.watcher()
			start := w.now()
			if !w.until(ctx, wakeWait, func() bool { return steps.PingBox(ctx, app.Host, box) }) {
				u.Fail(fmt.Sprintf("%s didn't come online within %s.", box, wakeWait))
				u.Hint("Check: Ethernet cable plugged in, Wake on LAN enabled in the BIOS, ErP/EuP off.")
				return errUnhealthy
			}
			u.OK(fmt.Sprintf("%s is online after %s (Remote Control reconnects within a minute)", box, w.since(start)))
			return nil
		},
	}
	cmd.Flags().BoolVar(&noWait, "no-wait", false, "send the signal and return without watching")
	return cmd
}

// sleepBox puts the box to sleep (or shuts it down), on the box or over SSH.
func sleepBox(ctx context.Context, app *App, cfg config.Config, off bool) error {
	switch cfg.Role {
	case config.RoleBox:
		_, err := app.Host.Run(ctx, "sh", "-c", steps.SleepCommand(off))
		return err
	case config.RoleClient:
		_, err := steps.SSHBox(ctx, app.Host, steps.BoxName(cfg), steps.SleepCommand(off))
		return err
	}
	return errors.New("run this on your laptop or on the box")
}

func newSleepCmd(app *App) *cobra.Command {
	var off bool
	cmd := &cobra.Command{
		Use:   "sleep",
		Short: "Put the box to sleep (wake it again with roost wake)",
		Long: `Puts the box (a Windows PC) to sleep: open programs and terminals are kept, and
it uses very little power. --off shuts it down completely instead (it then
needs "Wake on LAN from S5" / ErP off in the BIOS to wake).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, ok, err := loadConfig(app)
			if err != nil {
				return err
			}
			if !ok {
				return config.ErrNotFound
			}
			box := steps.BoxName(cfg)
			if cfg.Role == config.RoleBox {
				box = cfg.Name
			}
			u := ui.New(app.Out, app.In)
			what := "Put " + box + " to sleep?"
			if off {
				what = "Shut " + box + " down?"
			}
			u.Println("  Remote Control and SSH stop until it wakes; synced changes wait until then.")
			if !u.Confirm(what, false) {
				return nil
			}
			if err := sleepBox(cmd.Context(), app, cfg, off); err != nil {
				return err
			}
			u.OK(box + " is going down. Wake it with: roost wake")
			return nil
		},
	}
	cmd.Flags().BoolVar(&off, "off", false, "shut down instead of sleeping")
	return cmd
}
