package steps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host"
	"github.com/cemolmez/roost/internal/step"
)

// The waker is a small always-on device at home (a Raspberry Pi) on the same
// network as the box. It turns the box on with a Wake-on-LAN packet, which
// only travels inside the home network, so the phone or laptop asks the
// waker (over Tailscale SSH) to send it.

var wakerOnly = []config.Role{config.RoleWaker}

// WakeMAC returns this machine's wired network card address, for
// Wake-on-LAN. On WSL that's the Windows PC's Ethernet adapter, not WSL's.
func WakeMAC(ctx context.Context, h host.Host) (string, error) {
	if host.IsWSL(h) {
		// NdisPhysicalMedium 14 = 802.3 Ethernet (numeric, so not localized).
		out, err := host.PowerShell(ctx, h,
			`Get-NetAdapter -Physical | Where-Object { $_.NdisPhysicalMedium -eq 14 } | Sort-Object { $_.Status -ne 'Up' } | Select-Object -First 1 -ExpandProperty MacAddress`)
		if err != nil {
			return "", err
		}
		if mac := config.NormalizeMAC(out); mac != "" {
			return mac, nil
		}
		return "", errors.New("this PC has no wired (Ethernet) network card; Wake-on-LAN needs one")
	}
	out, err := h.Run(ctx, "ip", "-j", "link", "show")
	if err != nil {
		return "", err
	}
	var links []struct {
		Name    string `json:"ifname"`
		Type    string `json:"link_type"`
		Address string `json:"address"`
	}
	if err := json.Unmarshal([]byte(out), &links); err != nil {
		return "", fmt.Errorf("parse ip link: %w", err)
	}
	for _, l := range links {
		if l.Type == "ether" && (strings.HasPrefix(l.Name, "en") || strings.HasPrefix(l.Name, "eth")) {
			if mac := config.NormalizeMAC(l.Address); mac != "" {
				return mac, nil
			}
		}
	}
	return "", errors.New("no wired (Ethernet) network card found; Wake-on-LAN needs one")
}

// WakeOnLANInstalled: the waker has the wakeonlan tool.
func WakeOnLANInstalled() step.Step {
	return step.Step{
		ID:    "wakeonlan-installed",
		Title: title("Wake-on-LAN tool installed (wakeonlan)"),
		Roles: wakerOnly,
		Check: func(_ context.Context, env *step.Env) step.Result {
			if env.Host.LookPath("wakeonlan") == "" {
				return step.Failf("missing: wakeonlan")
			}
			return step.Pass()
		},
		Fix: func(ctx context.Context, env *step.Env) error {
			if env.Host.LookPath("apt-get") == "" {
				return errors.New("this system has no apt-get; install wakeonlan with your package manager")
			}
			if err := sudo(ctx, env, "apt-get", "update", "-qq"); err != nil {
				return err
			}
			return sudo(ctx, env, "apt-get", "install", "-y", "-qq", "wakeonlan")
		},
	}
}

// BoxMACKnown: the waker knows the box's network card, fetched from the box.
func BoxMACKnown() step.Step {
	return step.Step{
		ID: "box-mac-known",
		Title: func(env *step.Env) string {
			return fmt.Sprintf("Knows %q's network card, to wake it", BoxName(env.Config))
		},
		Roles: wakerOnly,
		Check: func(_ context.Context, env *step.Env) step.Result {
			if env.Config.BoxMAC == "" {
				return step.Failf("not fetched from " + BoxName(env.Config) + " yet")
			}
			return step.Pass()
		},
		Fix: func(ctx context.Context, env *step.Env) error {
			box := BoxName(env.Config)
			out, err := SSHBox(ctx, env.Host, box, remoteRoost+" status --json")
			var st struct {
				WakeMAC   string `json:"wake_mac"`
				WakeError string `json:"wake_error"`
			}
			if jerr := json.Unmarshal([]byte(out), &st); jerr != nil {
				if err == nil {
					err = jerr
				}
				return fmt.Errorf("couldn't ask %s (it must be on, and on roost v0.2+): %w", box, err)
			}
			mac := config.NormalizeMAC(st.WakeMAC)
			if mac == "" {
				return fmt.Errorf("%s has no wired network card to wake: %s", box, st.WakeError)
			}
			env.Config.BoxMAC = mac
			if err := config.Save(env.Host, env.Config); err != nil {
				return err
			}
			env.UI.Hint(box + "'s network card: " + mac)
			return nil
		},
	}
}

// SendWake sends the Wake-on-LAN packet for mac (on the waker).
func SendWake(ctx context.Context, h host.Host, mac string) error {
	if config.NormalizeMAC(mac) == "" {
		return fmt.Errorf("%q isn't a MAC address", mac)
	}
	_, err := h.Run(ctx, "wakeonlan", mac)
	return err
}

// Windows power commands run on the box (from its WSL). They're started in
// the background so the SSH session that asked can return first.
const (
	winSleepCmd = "nohup sh -c 'sleep 3; /mnt/c/Windows/System32/rundll32.exe powrprof.dll,SetSuspendState 0,1,0' >/dev/null 2>&1 &"
	winOffCmd   = "/mnt/c/Windows/System32/shutdown.exe /s /t 5 /c roost"
)

// SleepCommand is the shell command that puts the box to sleep (or shuts
// it down) on the box itself.
func SleepCommand(off bool) string {
	if off {
		return winOffCmd
	}
	return winSleepCmd
}
