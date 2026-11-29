package steps

import (
	"errors"
	"strings"
	"testing"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host/hosttest"
)

const wakeMACScript = `Get-NetAdapter -Physical | Where-Object { $_.NdisPhysicalMedium -eq 14 } | Sort-Object { $_.Status -ne 'Up' } | Select-Object -First 1 -ExpandProperty MacAddress`

func TestWakeMAC(t *testing.T) {
	t.Parallel()
	wsl := hosttest.New().File("/proc/sys/kernel/osrelease", "6.6.87.2-microsoft-standard-WSL2").
		On("powershell.exe -NoProfile -NonInteractive -Command "+wakeMACScript, "EC-8E-77-41-5E-24\r", nil)
	if mac, err := WakeMAC(ctx, wsl); err != nil || mac != "ec:8e:77:41:5e:24" {
		t.Errorf("WSL: %q %v", mac, err)
	}
	wifiOnly := hosttest.New().File("/proc/sys/kernel/osrelease", "microsoft").
		On("powershell.exe -NoProfile -NonInteractive -Command "+wakeMACScript, "", nil)
	if _, err := WakeMAC(ctx, wifiOnly); err == nil || !strings.Contains(err.Error(), "no wired") {
		t.Errorf("Wi-Fi only: %v", err)
	}
	linux := hosttest.New().On("ip -j link show",
		`[{"ifname":"lo","link_type":"loopback","address":"00:00:00:00:00:00"},{"ifname":"wlan0","link_type":"ether","address":"aa:aa:aa:aa:aa:aa"},{"ifname":"enp3s0","link_type":"ether","address":"D8:BB:C1:00:11:22"}]`, nil)
	if mac, err := WakeMAC(ctx, linux); err != nil || mac != "d8:bb:c1:00:11:22" {
		t.Errorf("Linux: %q %v", mac, err)
	}
}

func TestWakeOnLANInstalled(t *testing.T) {
	t.Parallel()
	h := hosttest.New().Bin("apt-get").
		On("sudo apt-get update -qq", "", nil).
		On("sudo apt-get install -y -qq wakeonlan", "", nil)
	e := env(h, config.RoleWaker)
	if r := WakeOnLANInstalled().Check(ctx, e); r.OK {
		t.Error("passed without wakeonlan")
	}
	if err := WakeOnLANInstalled().Fix(ctx, e); err != nil || !h.Ran("sudo apt-get install -y -qq wakeonlan") {
		t.Errorf("Fix: %v, calls %v", err, h.Calls)
	}
}

func TestBoxMACKnownFetchesFromBox(t *testing.T) {
	t.Parallel()
	const sshStatus = sshPfx + "$HOME/.local/bin/roost status --json"
	h := hosttest.New().On(sshStatus, `{"role":"box","wake_mac":"EC-8E-77-41-5E-24"}`, nil)
	e := env(h, config.RoleWaker)
	e.Config.Name, e.Config.Box = "pi", "devbox"
	if r := BoxMACKnown().Check(ctx, e); r.OK {
		t.Error("passed with no MAC")
	}
	if err := BoxMACKnown().Fix(ctx, e); err != nil {
		t.Fatal(err)
	}
	if cfg, err := config.Load(h); err != nil || cfg.BoxMAC != "ec:8e:77:41:5e:24" {
		t.Errorf("saved %+v, %v", cfg, err)
	}

	noWire := hosttest.New().On(sshStatus, `{"wake_error":"this PC has no wired (Ethernet) network card"}`, nil)
	ne := env(noWire, config.RoleWaker)
	if err := BoxMACKnown().Fix(ctx, ne); err == nil || !strings.Contains(err.Error(), "no wired") {
		t.Errorf("no wired card: %v", err)
	}
	down := hosttest.New().On(sshStatus, "", errors.New("connection timed out"))
	if err := BoxMACKnown().Fix(ctx, env(down, config.RoleWaker)); err == nil || !strings.Contains(err.Error(), "must be on") {
		t.Errorf("box off: %v", err)
	}
}

func TestSendWake(t *testing.T) {
	t.Parallel()
	h := hosttest.New().On("wakeonlan ec:8e:77:41:5e:24", "Sending magic packet", nil)
	if err := SendWake(ctx, h, "ec:8e:77:41:5e:24"); err != nil {
		t.Fatal(err)
	}
	if err := SendWake(ctx, h, "ec:8e; rm -rf ~"); err == nil {
		t.Error("sent to a non-MAC")
	}
}
