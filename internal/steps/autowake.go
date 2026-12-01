package steps

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/step"
	"github.com/cemolmez/roost/internal/tailscale"
)

// Auto-wake: while you work on the laptop, a timer checks every minute
// whether changes are waiting for a sleeping box and, if so, asks the waker
// to wake it. The changes then go straight to the box. `roost sync nudge`
// does one check (cli/sync.go).

// NoWaker is the config value for "I have no waker".
const NoWaker = "none"

func autowakeUnitPath(env *step.Env, name string) string {
	return filepath.Join(env.Host.HomeDir(), ".config", "systemd", "user", name)
}

// roostBin is the installed roost binary.
func roostBin(env *step.Env) string {
	if p := filepath.Join(env.Host.HomeDir(), ".local", "bin", "roost"); env.Host.Exists(p) {
		return p
	}
	return env.Host.LookPath("roost")
}

func renderAutowakeUnit(env *step.Env) (string, error) {
	roost := roostBin(env)
	if roost == "" {
		return "", errors.New("roost isn't installed in a fixed place (~/.local/bin/roost)")
	}
	if err := config.SafePath(roost); err != nil {
		return "", err
	}
	tmpl, err := template.New("unit").Parse(string(Asset("roost-autowake.service.tmpl")))
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, map[string]string{
		"Roost": roost,
		"Path":  strings.Join(uniq(filepath.Dir(roost), "/usr/local/bin", "/usr/bin", "/bin"), ":"),
	})
	return buf.String(), err
}

// defaultWaker suggests "pi" when a device by that name is on the tailnet.
func defaultWaker(ctx context.Context, env *step.Env) string {
	st, err := tailscale.GetStatus(ctx, env.Host)
	if err == nil {
		for _, p := range st.Peers() {
			if strings.EqualFold(p.MagicDNSName(), config.DefaultWakerName) {
				return config.DefaultWakerName
			}
		}
	}
	return NoWaker
}

// SyncAutoWake: the laptop wakes the box (through the waker) when synced
// changes are waiting for it.
func SyncAutoWake() step.Step {
	return step.Step{
		ID: "sync-autowake",
		Title: func(env *step.Env) string {
			box := BoxName(env.Config)
			switch env.Config.Waker {
			case NoWaker:
				return "Auto-wake " + box + " for sync: off (no waker)"
			case "":
				return "Wakes " + box + " through your waker when your changes are waiting"
			}
			return "Wakes " + box + " through " + env.Config.Waker + " when your changes are waiting"
		},
		Roles: clientOnly,
		Check: func(ctx context.Context, env *step.Env) step.Result {
			switch {
			case len(env.Config.Sync) == 0 || env.Config.Waker == NoWaker:
				return step.Pass()
			case env.Config.Waker == "":
				return step.Failf("you haven't said whether you have a waker (e.g. a Raspberry Pi)")
			}
			want, err := renderAutowakeUnit(env)
			if err != nil {
				return step.Failf(err.Error())
			}
			if readText(env.Host, autowakeUnitPath(env, "roost-autowake.service")) != want ||
				readText(env.Host, autowakeUnitPath(env, "roost-autowake.timer")) != string(Asset("roost-autowake.timer")) {
				return step.Failf("timer not installed or out of date")
			}
			if _, err := env.Host.Run(ctx, "systemctl", "--user", "is-active", "--quiet", "roost-autowake.timer"); err != nil {
				return step.Failf("timer installed but not running")
			}
			return step.Pass()
		},
		Fix: func(ctx context.Context, env *step.Env) error {
			if env.Config.Waker == "" {
				def := defaultWaker(ctx, env)
				env.UI.Hint("A waker (e.g. a Raspberry Pi at home) can wake " + BoxName(env.Config) +
					" whenever you work here and it's asleep, so your changes reach it right away.")
				ans := strings.ToLower(strings.TrimSpace(env.UI.Ask("Name of your waker, or none?", def)))
				if ans == "" {
					ans = NoWaker
				}
				env.Config.Waker = ans
				if err := config.Save(env.Host, env.Config); err != nil {
					return err
				}
				if ans == NoWaker {
					return nil
				}
			}
			unit, err := renderAutowakeUnit(env)
			if err != nil {
				return err
			}
			if err := env.Host.WriteFile(autowakeUnitPath(env, "roost-autowake.service"), []byte(unit), 0o644); err != nil {
				return err
			}
			if err := env.Host.WriteFile(autowakeUnitPath(env, "roost-autowake.timer"), Asset("roost-autowake.timer"), 0o644); err != nil {
				return err
			}
			for _, args := range [][]string{{"--user", "daemon-reload"}, {"--user", "enable", "--now", "roost-autowake.timer"}} {
				if _, err := env.Host.Run(ctx, "systemctl", args...); err != nil {
					return err
				}
			}
			return nil
		},
	}
}
