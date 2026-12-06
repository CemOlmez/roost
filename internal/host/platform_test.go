package host_test

import (
	"context"
	"testing"

	"github.com/cemolmez/roost/internal/host"
	"github.com/cemolmez/roost/internal/host/hosttest"
)

// Over Tailscale SSH, WSL doesn't add the Windows folders to PATH, so
// powershell.exe is only reachable by its full path.
func TestPowerShellWithoutWindowsPath(t *testing.T) {
	const full = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
	f := hosttest.New().File(full, "").
		On(full+" -NoProfile -NonInteractive -Command $env:USERNAME", "Cem", nil)
	if out, err := host.PowerShell(context.Background(), f, "$env:USERNAME"); err != nil || out != "Cem" {
		t.Fatalf("got %q, %v", out, err)
	}
}

func TestPowerShellOnPath(t *testing.T) {
	f := hosttest.New().Bin("powershell.exe").
		On("powershell.exe -NoProfile -NonInteractive -Command $env:USERNAME", "Cem", nil)
	if out, err := host.PowerShell(context.Background(), f, "$env:USERNAME"); err != nil || out != "Cem" {
		t.Fatalf("got %q, %v", out, err)
	}
}
