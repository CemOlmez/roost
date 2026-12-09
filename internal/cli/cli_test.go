package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host/hosttest"
)

func run(t *testing.T, h *hosttest.Fake, stdin string, args ...string) (string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	// A fake clock: every sleep moves time forward instantly.
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	app := &App{
		Host: h, In: strings.NewReader(stdin), Out: &out, Err: &errOut, Version: "test", Commit: "abc",
		Now:   func() time.Time { return now },
		Sleep: func(_ context.Context, d time.Duration) error { now = now.Add(d); return nil },
	}
	code := Execute(context.Background(), app, args)
	return out.String() + errOut.String(), code
}

// healthyClient is a non-WSL Linux client with everything in place.
func healthyClient() *hosttest.Fake {
	return hosttest.New().
		Bin("tmux", "git", "curl", "syncthing", "tailscale", "claude").
		File("/proc/sys/kernel/osrelease", "6.1.0-generic").
		File("/home/dev/.claude/.credentials.json", "{}").
		File("/home/dev/.local/state/syncthing/config.xml", `<configuration><gui tls="false"><address>127.0.0.1:8384</address><apikey>k</apikey></gui></configuration>`).
		On("systemctl --user is-active --quiet syncthing", "", nil).
		OnHTTP("GET", "http://127.0.0.1:8384/rest/config/options", `{"listenAddresses":["tcp://100.64.0.2:22000"],"urAccepted":-1}`, nil).
		On("tailscale status --json", `{"BackendState":"Running","Self":{"HostName":"laptop","OS":"linux","TailscaleIPs":["100.64.0.2"]},"Peer":{"p":{"HostName":"phone","OS":"android"}}}`, nil).
		On("tailscale debug prefs", `{"RunSSH":true,"OperatorUser":"dev"}`, nil).
		On(pingBox, "pong", nil).
		On(sshDoctor, boxHealthy, nil)
}

const (
	pingBox    = "tailscale ping --c 1 --timeout 3s --until-direct=false devbox"
	sshPrefix  = "ssh -o BatchMode=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=accept-new dev@devbox "
	sshDoctor  = sshPrefix + "$HOME/.local/bin/roost doctor --json"
	boxHealthy = `{"steps":[{"id":"remote-control-connected","title":"x","status":"ok"}]}`
	boxSick    = `{"steps":[{"id":"remote-control-connected","title":"x","status":"broken"}]}`
)

func TestVersion(t *testing.T) {
	t.Parallel()
	out, code := run(t, hosttest.New(), "", "version")
	if code != 0 || out != "roost test (abc)\n" {
		t.Errorf("code=%d out=%q", code, out)
	}
}

func TestDoctorHealthyClient(t *testing.T) {
	t.Parallel()
	h := healthyClient()
	if err := config.Save(h, config.Config{Role: config.RoleClient, Name: "laptop", Box: "devbox", Sync: []string{}}); err != nil {
		t.Fatal(err)
	}
	out, code := run(t, h, "", "doctor")
	if code != 0 || !strings.Contains(out, "All set.") {
		t.Errorf("code=%d out=\n%s", code, out)
	}
	if strings.Contains(out, "WSL") {
		t.Errorf("WSL-only steps ran on plain Linux:\n%s", out)
	}
}

func TestDoctorJSONAndExitCode(t *testing.T) {
	t.Parallel()
	h := healthyClient()
	delete(h.Bins, "tmux")
	if err := config.Save(h, config.Config{Role: config.RoleClient, Name: "laptop", Box: "devbox", Sync: []string{}}); err != nil {
		t.Fatal(err)
	}
	out, code := run(t, h, "", "doctor", "--json")
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	var rep struct {
		Steps []struct{ ID, Status, Detail string }
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	found := false
	for _, s := range rep.Steps {
		if s.ID == "packages" && s.Status == "broken" && s.Detail == "missing: tmux" {
			found = true
		}
	}
	if !found {
		t.Errorf("packages step not reported broken: %+v", rep.Steps)
	}
}

func TestInitAsksThenSaves(t *testing.T) {
	t.Parallel()
	h := healthyClient()
	// role, name, box
	out, code := run(t, h, "client\nlaptop\ndevbox\n", "init")
	if code != 0 {
		t.Fatalf("code=%d out=\n%s", code, out)
	}
	cfg, err := config.Load(h)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg, config.Config{Role: config.RoleClient, Name: "laptop", Box: "devbox", Sync: []string{}}) {
		t.Errorf("saved config = %+v", cfg)
	}
	if !strings.Contains(out, "roost attach") {
		t.Errorf("missing next steps:\n%s", out)
	}
}

func TestInitRejectsBadName(t *testing.T) {
	t.Parallel()
	out, code := run(t, healthyClient(), "", "init", "--role", "box", "--name", "My Box", "--yes")
	if code != 1 || !strings.Contains(out, "valid hostname") {
		t.Errorf("code=%d out=%s", code, out)
	}
}

func TestConfirm(t *testing.T) {
	t.Parallel()
	h := hosttest.New()
	if _, code := run(t, h, "", "confirm", "bios"); code != 0 {
		t.Fatal("confirm bios failed")
	}
	if !h.Exists("/home/dev/.config/roost/confirmed/bios") {
		t.Error("marker not written")
	}
	if out, code := run(t, h, "", "confirm", "phone"); code != 1 || !strings.Contains(out, "can't be confirmed") {
		t.Errorf("confirm packages: code=%d out=%s", code, out)
	}
}

func TestAttachClientUsesSSH(t *testing.T) {
	t.Parallel()
	h := hosttest.New().On("ssh -t dev@devbox tmux new-session -A -s main", "", nil)
	if err := config.Save(h, config.Config{Role: config.RoleClient, Name: "laptop", Box: "devbox", Sync: []string{}}); err != nil {
		t.Fatal(err)
	}
	if out, code := run(t, h, "", "attach"); code != 0 {
		t.Errorf("code=%d out=%s calls=%v", code, out, h.Calls)
	}
}

func TestStatusJSON(t *testing.T) {
	t.Parallel()
	h := healthyClient().On("tmux list-sessions -F #S", "main", nil)
	if err := config.Save(h, config.Config{Role: config.RoleClient, Name: "laptop", Box: "devbox", Sync: []string{}}); err != nil {
		t.Fatal(err)
	}
	out, code := run(t, h, "", "status", "--json")
	if code != 0 || !strings.Contains(out, `"tailnet": "connected"`) || !strings.Contains(out, `"phone"`) {
		t.Errorf("code=%d out=%s", code, out)
	}
}

func TestExitCodes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want int
	}{
		{nil, ExitOK},
		{errUnhealthy, ExitFailed},
		{errors.New("boom"), ExitFailed},
		{errRestart, ExitRestart},
		{fmt.Errorf("wrapped: %w", errRestart), ExitRestart},
	} {
		if got := exitCode(tc.err); got != tc.want {
			t.Errorf("exitCode(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

func clientConfigured(t *testing.T) *hosttest.Fake {
	t.Helper()
	h := healthyClient()
	if err := config.Save(h, config.Config{Role: config.RoleClient, Name: "laptop", Box: "devbox", Sync: []string{}}); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestPowerCutTestPasses(t *testing.T) {
	t.Parallel()
	h := clientConfigured(t)
	h.OnSeq(pingBox,
		hosttest.Result{Out: "pong"},                // still up
		hosttest.Result{Err: errors.New("timeout")}, // plug pulled
		hosttest.Result{Err: errors.New("timeout")}, // booting
		hosttest.Result{Out: "pong"})                // back
	h.OnSeq(sshDoctor,
		hosttest.Result{Out: boxHealthy},                                // healthy before the test
		hosttest.Result{Out: boxSick, Err: errors.New("exit status 1")}, // RC still connecting
		hosttest.Result{Out: boxHealthy})
	h.On(sshPrefix+"$HOME/.local/bin/roost confirm bios", "", nil)
	out, code := run(t, h, "\n", "test", "power-cut")
	if code != 0 || !strings.Contains(out, "Passed: devbox recovers by itself.") {
		t.Fatalf("code=%d out=\n%s", code, out)
	}
	if !strings.Contains(out, "BIOS power-on setting proven") || !h.Ran(sshPrefix+"$HOME/.local/bin/roost confirm bios") {
		t.Errorf("BIOS not confirmed:\n%s", out)
	}
}

func TestRebootTestBoxNeverReturns(t *testing.T) {
	t.Parallel()
	h := clientConfigured(t)
	h.OnSeq(pingBox, hosttest.Result{Err: errors.New("timeout")})
	h.On(sshPrefix+"/mnt/c/Windows/System32/shutdown.exe /r /t 5 /c roost-test", "", nil)
	out, code := run(t, h, "y\n", "test", "reboot")
	if code != 1 || !strings.Contains(out, "still offline after 15m0s") || !strings.Contains(out, "login screen") {
		t.Errorf("code=%d out=\n%s", code, out)
	}
}

func TestRecoveryTestRefusesUnhealthyBoxAndBoxRole(t *testing.T) {
	t.Parallel()
	h := clientConfigured(t)
	h.On(sshDoctor, boxSick, errors.New("exit status 1"))
	if out, code := run(t, h, "", "test", "reboot"); code != 1 || !strings.Contains(out, "isn't fully set up yet (remote-control-connected)") {
		t.Errorf("unhealthy box: code=%d out=%s", code, out)
	}
	box := healthyClient()
	if err := config.Save(box, config.Config{Role: config.RoleBox, Name: "devbox"}); err != nil {
		t.Fatal(err)
	}
	if out, code := run(t, box, "", "test", "reboot"); code != 1 || !strings.Contains(out, "run this on your laptop") {
		t.Errorf("box role: code=%d out=%s", code, out)
	}
}

func TestRebootTestCancel(t *testing.T) {
	t.Parallel()
	h := clientConfigured(t)
	if out, code := run(t, h, "n\n", "test", "reboot"); code != 0 || h.Ran(sshPrefix+"/mnt/c/Windows/System32/shutdown.exe /r /t 5 /c roost-test") {
		t.Errorf("code=%d out=%s", code, out)
	}
}

func TestInitSyncFlag(t *testing.T) {
	t.Parallel()
	h := healthyClient()
	if _, code := run(t, h, "", "init", "--role", "client", "--name", "laptop", "--box", "devbox", "--sync", "none", "--yes"); code != 0 {
		t.Fatal("init --sync none failed")
	}
	if cfg, _ := config.Load(h); cfg.Sync == nil || len(cfg.Sync) != 0 {
		t.Errorf("Sync = %#v, want empty (chose none)", cfg.Sync)
	}
	if got := parseSyncFlag(" projects/, .claude/projects ,"); !reflect.DeepEqual(got, []string{"projects", ".claude/projects"}) {
		t.Errorf("parseSyncFlag = %v", got)
	}
	if out, code := run(t, healthyClient(), "", "init", "--role", "client", "--name", "laptop", "--sync", ".ssh", "--yes"); code != 1 || !strings.Contains(out, "hidden folder") {
		t.Errorf("--sync .ssh: code=%d out=%s", code, out)
	}
}

func TestSyncJoinValidates(t *testing.T) {
	t.Parallel()
	if out, code := run(t, hosttest.New(), "", "sync", "join", "--peer-name", "laptop", "--peer-id", "X"); code != 1 || !strings.Contains(out, "join needs") {
		t.Errorf("code=%d out=%s", code, out)
	}
	if out, code := run(t, hosttest.New(), "", "sync", "id", "--folder", "../etc"); code != 1 || !strings.Contains(out, "inside your home") {
		t.Errorf("code=%d out=%s", code, out)
	}
}

func TestSyncStatusOnBox(t *testing.T) {
	t.Parallel()
	h := healthyClient()
	if err := config.Save(h, config.Config{Role: config.RoleBox, Name: "devbox"}); err != nil {
		t.Fatal(err)
	}
	h.OnHTTP("GET", "http://127.0.0.1:8384/rest/config/folders", `[]`, nil).
		OnHTTP("GET", "http://127.0.0.1:8384/rest/config/devices", `[]`, nil).
		OnHTTP("GET", "http://127.0.0.1:8384/rest/system/status", `{"myID":"BOX-ID"}`, nil)
	if out, code := run(t, h, "", "sync", "status"); code != 0 || !strings.Contains(out, "from the laptop") {
		t.Errorf("code=%d out=%s", code, out)
	}
}

// On a waker that keeps a copy (or the box): each folder, how much is here,
// and which devices are connected.
func TestSyncStatusOnRelayShowsProgress(t *testing.T) {
	t.Parallel()
	const api = "http://127.0.0.1:8384"
	h := healthyClient().
		OnHTTP("GET", api+"/rest/config/folders", `[{"id":"roost-projects","path":"/home/dev/projects","devices":[{"deviceID":"PI-ID"},{"deviceID":"BOX-ID"},{"deviceID":"LAPTOP-ID"}]}]`, nil).
		OnHTTP("GET", api+"/rest/config/devices", `[{"deviceID":"PI-ID","name":"pi"},{"deviceID":"BOX-ID","name":"devbox"},{"deviceID":"LAPTOP-ID","name":"laptop"}]`, nil).
		OnHTTP("GET", api+"/rest/system/status", `{"myID":"PI-ID"}`, nil).
		OnHTTP("GET", api+"/rest/db/status?folder=roost-projects", `{"state":"syncing","needFiles":10,"needBytes":3221225472,"globalBytes":4294967296}`, nil).
		OnHTTP("GET", api+"/rest/system/connections", `{"connections":{"BOX-ID":{"connected":true},"LAPTOP-ID":{"connected":false}}}`, nil)
	if err := config.Save(h, config.Config{Role: config.RoleWaker, Name: "pi", Relay: true}); err != nil {
		t.Fatal(err)
	}
	out, code := run(t, h, "", "sync", "status")
	for _, want := range []string{"~/projects", "1.0 GB of 4.0 GB here (25%)", "devbox", "connected", "laptop", "offline"} {
		if !strings.Contains(out, want) {
			t.Errorf("code=%d, missing %q:\n%s", code, want, out)
		}
	}
}

func waker(t *testing.T) *hosttest.Fake {
	t.Helper()
	h := hosttest.New()
	if err := config.Save(h, config.Config{Role: config.RoleWaker, Name: "pi", Box: "devbox", BoxMAC: "ec:8e:77:41:5e:24"}); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestWakeOnWaker(t *testing.T) {
	t.Parallel()
	h := waker(t).On("wakeonlan ec:8e:77:41:5e:24", "ok", nil)
	h.OnSeq(pingBox, hosttest.Result{Err: errors.New("timeout")}, hosttest.Result{Out: "pong"})
	out, code := run(t, h, "", "wake")
	if code != 0 || !strings.Contains(out, "devbox is online after 5s") {
		t.Errorf("code=%d out=%s", code, out)
	}
	never := waker(t).On("wakeonlan ec:8e:77:41:5e:24", "ok", nil).On(pingBox, "", errors.New("timeout"))
	if out, code := run(t, never, "", "wake"); code != 1 || !strings.Contains(out, "ErP") {
		t.Errorf("never woke: code=%d out=%s", code, out)
	}
}

func TestWakeFromLaptopAsksTheWaker(t *testing.T) {
	t.Parallel()
	const viaPi = "ssh -o BatchMode=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=accept-new dev@pi $HOME/.local/bin/roost wake --no-wait"
	h := clientConfigured(t).On(viaPi, "sent", nil)
	if out, code := run(t, h, "", "wake", "--no-wait"); code != 0 || !h.Ran(viaPi) {
		t.Errorf("code=%d out=%s", code, out)
	}
}

func TestSleepFromLaptop(t *testing.T) {
	t.Parallel()
	sleepCmd := sshPrefix + "nohup sh -c 'sleep 3; /mnt/c/Windows/System32/rundll32.exe powrprof.dll,SetSuspendState 0,1,0' >/dev/null 2>&1 &"
	h := clientConfigured(t).On(sleepCmd, "", nil)
	if _, code := run(t, h, "n\n", "sleep"); code != 0 || h.Ran(sleepCmd) {
		t.Error("slept after answering no")
	}
	if out, code := run(t, h, "y\n", "sleep"); code != 0 || !h.Ran(sleepCmd) {
		t.Errorf("code=%d out=%s", code, out)
	}
}

func TestWakeTestFullCycle(t *testing.T) {
	t.Parallel()
	const viaPi = "ssh -o BatchMode=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=accept-new dev@pi $HOME/.local/bin/roost wake --no-wait"
	h := clientConfigured(t).
		On(sshPrefix+"/mnt/c/Windows/System32/shutdown.exe /s /t 5 /c roost", "", nil).
		On(viaPi, "sent", nil)
	h.OnSeq(pingBox, hosttest.Result{Err: errors.New("timeout")}, hosttest.Result{Err: errors.New("timeout")}, hosttest.Result{Out: "pong"})
	out, code := run(t, h, "y\n", "test", "wake-from-off")
	if code != 0 || !strings.Contains(out, "wake signal sent through pi") || !strings.Contains(out, "Passed") {
		t.Errorf("code=%d out=\n%s", code, out)
	}
}

func TestStatusReportsWakeMAC(t *testing.T) {
	t.Parallel()
	h := healthyClient().
		On("systemctl --user is-active roost-rc", "active", nil).
		On("tmux list-sessions -F #S", "", nil).
		On("ip -j link show", `[{"ifname":"eth0","link_type":"ether","address":"d8:bb:c1:00:11:22"}]`, nil)
	if err := config.Save(h, config.Config{Role: config.RoleBox, Name: "devbox"}); err != nil {
		t.Fatal(err)
	}
	if out, code := run(t, h, "", "status", "--json"); code != 0 || !strings.Contains(out, `"wake_mac": "d8:bb:c1:00:11:22"`) {
		t.Errorf("code=%d out=%s", code, out)
	}
}

const (
	stAPI       = "http://127.0.0.1:8384"
	viaPiNoWait = "ssh -o BatchMode=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=accept-new dev@pi $HOME/.local/bin/roost wake --no-wait"
)

// syncingClient is a client syncing ~/projects with devbox. connected and
// waiting script what Syncthing reports on successive checks.
func syncingClient(t *testing.T, waker string, connected []bool, waiting []int) *hosttest.Fake {
	t.Helper()
	h := healthyClient().
		OnHTTP("GET", stAPI+"/rest/system/status", `{"myID":"LAPTOP"}`, nil).
		OnHTTP("GET", stAPI+"/rest/config/folders", `[{"id":"roost-projects","devices":[{"deviceID":"LAPTOP"},{"deviceID":"BOX"}]}]`, nil).
		OnHTTP("GET", stAPI+"/rest/db/status?folder=roost-projects", `{"state":"idle"}`, nil).
		OnHTTP("POST", stAPI+"/rest/db/scan?folder=roost-projects", "", nil).
		On("find /home/dev/projects ( -name node_modules -o -name .stversions ) -prune -o -name *.sync-conflict-* -print", "", nil).
		On(viaPiNoWait, "sent", nil)
	var conns, needs []hosttest.Result
	for _, c := range connected {
		conns = append(conns, hosttest.Result{Out: fmt.Sprintf(`{"connections":{"BOX":{"connected":%v}}}`, c)})
	}
	for _, n := range waiting {
		needs = append(needs, hosttest.Result{Out: fmt.Sprintf(`{"needItems":%d}`, n)})
	}
	h.OnHTTPSeq("GET", stAPI+"/rest/system/connections", conns...)
	h.OnHTTPSeq("GET", stAPI+"/rest/db/completion?device=BOX&folder=roost-projects", needs...)
	if err := config.Save(h, config.Config{Role: config.RoleClient, Name: "laptop", Box: "devbox", Waker: waker, Sync: []string{"projects"}}); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestDoneWhenAlreadyInSync(t *testing.T) {
	t.Parallel()
	h := syncingClient(t, "pi", []bool{true}, []int{0})
	out, code := run(t, h, "", "done")
	if code != 0 || !strings.Contains(out, "Safe to close") || h.Ran(viaPiNoWait) {
		t.Errorf("code=%d out=%s", code, out)
	}
}

func TestDoneWakesBoxThenWaits(t *testing.T) {
	t.Parallel()
	h := syncingClient(t, "pi", []bool{false, false, true}, []int{3, 3, 3, 0})
	out, code := run(t, h, "", "done")
	if code != 0 || !h.Ran(viaPiNoWait) || !strings.Contains(out, "waking it through pi") || !strings.Contains(out, "Safe to close") {
		t.Errorf("code=%d out=%s", code, out)
	}
}

func TestDoneWithoutWakerWarns(t *testing.T) {
	t.Parallel()
	h := syncingClient(t, "none", []bool{false}, []int{4})
	out, code := run(t, h, "", "done")
	if code != 1 || !strings.Contains(out, "4 changes are only on this laptop") {
		t.Errorf("code=%d out=%s", code, out)
	}
}

// The box is off but the Pi keeps a copy and has everything: safe to close
// at once, without waking the box.
func TestDoneWhenThePiHasEverything(t *testing.T) {
	t.Parallel()
	h := healthyClient().
		OnHTTP("GET", stAPI+"/rest/system/status", `{"myID":"LAPTOP"}`, nil).
		OnHTTP("GET", stAPI+"/rest/config/devices", `[{"deviceID":"LAPTOP","name":"laptop"},{"deviceID":"PI","name":"pi"},{"deviceID":"BOX","name":"devbox"}]`, nil).
		OnHTTP("GET", stAPI+"/rest/config/folders", `[{"id":"roost-projects","devices":[{"deviceID":"LAPTOP"},{"deviceID":"PI"},{"deviceID":"BOX"}]}]`, nil).
		OnHTTP("GET", stAPI+"/rest/db/status?folder=roost-projects", `{"state":"idle"}`, nil).
		OnHTTP("POST", stAPI+"/rest/db/scan?folder=roost-projects", "", nil).
		OnHTTP("GET", stAPI+"/rest/system/connections", `{"connections":{"BOX":{"connected":false},"PI":{"connected":true}}}`, nil).
		OnHTTP("GET", stAPI+"/rest/db/completion?device=BOX&folder=roost-projects", `{"needItems":7}`, nil).
		OnHTTP("GET", stAPI+"/rest/db/completion?device=PI&folder=roost-projects", `{"needItems":0}`, nil).
		On("find /home/dev/projects ( -name node_modules -o -name .stversions ) -prune -o -name *.sync-conflict-* -print", "", nil)
	if err := config.Save(h, config.Config{Role: config.RoleClient, Name: "laptop", Box: "devbox", Waker: "pi", Sync: []string{"projects"}}); err != nil {
		t.Fatal(err)
	}
	if _, code := run(t, h, "", "sync", "nudge"); code != 0 || h.Ran(viaPiNoWait) {
		t.Errorf("nudge woke the box although pi has everything (code=%d)", code)
	}
	out, code := run(t, h, "", "done")
	if code != 0 || !strings.Contains(out, "everything is on pi, which passes it on to devbox") || h.Ran(viaPiNoWait) {
		t.Errorf("code=%d out=%s", code, out)
	}
	if out, _ := run(t, h, "", "sync", "status"); !strings.Contains(out, "everything from here is on pi") {
		t.Errorf("status:\n%s", out)
	}
}

func TestNudgeWakesOnlyWhenNeededAndNotTooOften(t *testing.T) {
	t.Parallel()
	inSync := syncingClient(t, "pi", []bool{true}, []int{0})
	if _, code := run(t, inSync, "", "sync", "nudge"); code != 0 || inSync.Ran(viaPiNoWait) {
		t.Error("woke the box with nothing waiting")
	}
	waiting := syncingClient(t, "pi", []bool{false}, []int{2})
	if out, code := run(t, waiting, "", "sync", "nudge"); code != 0 || !strings.Contains(out, "asked pi to wake devbox") {
		t.Errorf("code=%d out=%s", code, out)
	}
	waiting.Calls = nil
	if _, code := run(t, waiting, "", "sync", "nudge"); code != 0 || waiting.Ran(viaPiNoWait) {
		t.Error("asked again within 10 minutes")
	}
	noWaker := syncingClient(t, "none", []bool{false}, []int{2})
	if _, code := run(t, noWaker, "", "sync", "nudge"); code != 0 || noWaker.Ran(viaPiNoWait) {
		t.Error("tried to wake without a waker")
	}
}

func TestOpenCommand(t *testing.T) {
	t.Parallel()
	if out, code := run(t, clientConfigured(t), "", "open", "~/x"); code != 1 || !strings.Contains(out, "runs on the box") {
		t.Errorf("client: code=%d out=%s", code, out)
	}
	box := hosttest.New().Bin("claude", "tmux").
		On("tmux -L roost-rc has-session -t roost-rc", "", nil).
		On("tmux -L roost-rc new-window -d -P -F #{window_id} -t roost-rc: -n site -c /home/dev/site /usr/bin/claude --remote-control site", "@3", nil).
		On("tmux -L roost-rc capture-pane -p -t @3", " Yes, I trust this folder", nil).
		On("tmux -L roost-rc kill-window -t @3", "", nil)
	if err := config.Save(box, config.Config{Role: config.RoleBox, Name: "devbox"}); err != nil {
		t.Fatal(err)
	}
	if out, code := run(t, box, "", "open", "site"); code != 1 || !strings.Contains(out, "run again with --trust") {
		t.Errorf("untrusted: code=%d out=%s", code, out)
	}
	if out, code := run(t, box, "", "open", "site", "--list"); code != 0 || !strings.Contains(out, "No chats in ~/site yet") {
		t.Errorf("list: code=%d out=%s", code, out)
	}
	if out, code := run(t, box, "", "open", "site", "--continue", "--resume", "abc-12345"); code != 1 || !strings.Contains(out, "not both") {
		t.Errorf("both: code=%d out=%s", code, out)
	}
}

func TestWhen(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	for in, want := range map[time.Time]string{
		now.Add(-2 * time.Hour):  "today 13:00",
		now.Add(-20 * time.Hour): "yesterday",
		now.AddDate(0, 0, -5):    "Nov 26",
	} {
		if got := when(now, in); got != want {
			t.Errorf("when(%v) = %q, want %q", in, got, want)
		}
	}
}
