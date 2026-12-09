package steps

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host/hosttest"
	"github.com/cemolmez/roost/internal/step"
	"github.com/cemolmez/roost/internal/ui"
)

var errExit1 = errors.New("exit status 1")

const (
	piID       = "PI-ID"
	sshPiPfx   = "ssh -o BatchMode=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=accept-new dev@pi "
	sshShared  = sshPfx + "$HOME/.local/bin/roost sync id --shared"
	sshRelayID = sshPiPfx + "$HOME/.local/bin/roost sync id --shared --no-sizes"
	dfHome     = "df -B1 --output=avail /home/dev"
	boxShared  = `{"device_id":"BOX-ID","tailscale_ip":"100.64.0.1","folders":["projects",".claude/projects"],` +
		`"sizes":{"projects":10737418240,".claude/projects":1073741824}}`
	piJoin = sshPfx + "$HOME/.local/bin/roost sync join --add --peer-name pi --peer-id PI-ID --peer-ip 100.64.0.2 --folder projects --folder .claude/projects"
)

func relayEnv(h *hosttest.Fake, answers string) (*step.Env, *bytes.Buffer) {
	var out bytes.Buffer
	e := env(h, config.RoleWaker)
	e.Config.Name, e.Config.Box, e.Config.Relay = "pi", "devbox", true
	e.UI = ui.New(&out, strings.NewReader(answers))
	return e, &out
}

// piHost is a waker with Syncthing running and the box online.
func piHost(free string) *hosttest.Fake {
	return withSyncthing(hosttest.New()).
		OnHTTP("GET", st+"/rest/system/status", `{"myID":"`+piID+`"}`, nil).
		On(pingDevbox, "pong", nil).
		On(sshShared, boxShared, nil).
		On(dfHome, "    Avail\n"+free, nil).
		On(piJoin, "ok", nil).
		// Before sharing there are no folders; afterwards both exist, paused.
		OnHTTPSeq("GET", st+"/rest/config/folders", hosttest.Result{Out: `[]`}, hosttest.Result{Out: `[]`},
			hosttest.Result{Out: `[{"id":"roost-projects","paused":true},{"id":"roost-claude-projects","paused":true}]`}).
		OnHTTP("PUT", st+"/rest/config/devices/"+boxID, "", nil).
		OnHTTP("PUT", st+"/rest/config/folders/roost-projects", "", nil).
		OnHTTP("PUT", st+"/rest/config/folders/roost-claude-projects", "", nil).
		OnHTTP("PATCH", st+"/rest/config/folders/roost-projects", "", nil).
		OnHTTP("PATCH", st+"/rest/config/folders/roost-claude-projects", "", nil)
}

func TestRelayStepsOnlyOnARelayWaker(t *testing.T) {
	t.Parallel()
	plain, _ := relayEnv(hosttest.New(), "")
	plain.Config.Relay = false
	relay, _ := relayEnv(hosttest.New(), "")
	for _, s := range []step.Step{Packages(), Linger(), SyncthingRunning(), SyncthingPrivate(), RelayFolders()} {
		if s.Applies(plain) {
			t.Errorf("%s applies on a waker that keeps no copy", s.ID)
		}
		if !s.Applies(relay) {
			t.Errorf("%s doesn't apply on a relay waker", s.ID)
		}
	}
	// The box and laptop keep their steps; only the box gets linger, as before.
	box, client := env(hosttest.New(), config.RoleBox), clientEnv(hosttest.New())
	for _, s := range []step.Step{Packages(), SyncthingRunning(), SyncthingPrivate()} {
		if !s.Applies(box) || !s.Applies(client) {
			t.Errorf("%s no longer applies on the box or laptop", s.ID)
		}
	}
	if Linger().Applies(client) || !Linger().Applies(box) || RelayFolders().Applies(box) {
		t.Error("linger/relay-folders roles changed")
	}
}

func TestRelayFoldersCopiesEverythingTheBoxSyncs(t *testing.T) {
	t.Parallel()
	h := piHost("107374182400")    // 100 GiB free
	e, out := relayEnv(h, "\ny\n") // Enter: all folders; y: start
	if r := RelayFolders().Check(ctx, e); r.OK {
		t.Error("passed before setup")
	}
	if err := RelayFolders().Fix(ctx, e); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"~/projects", "10.0 GB", "11.0 GB", "free here: 100.0 GB", "takes hours"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if want := []string{"projects", ".claude/projects"}; !slices.Equal(e.Config.Sync, want) {
		t.Errorf("Sync = %v", e.Config.Sync)
	}
	if cfg, err := config.Load(h); err != nil || !cfg.Relay || len(cfg.Sync) != 2 {
		t.Errorf("not saved: %+v %v", cfg, err)
	}
	// This side shares (new folders, paused), the box adds the pi (--add),
	// then this side starts.
	if _, ok := h.Requested("PUT " + st + "/rest/config/folders/roost-projects"); !ok || !slices.Contains(h.Calls, piJoin) {
		t.Fatalf("requests=%v calls=%v", h.Requests, h.Calls)
	}
	body, _ := h.Requested("PATCH " + st + "/rest/config/folders/roost-projects")
	if !strings.Contains(body, `"paused":false`) {
		t.Errorf("not started here: %s", body)
	}
}

func TestRelayFoldersRefusesWhatDoesntFit(t *testing.T) {
	t.Parallel()
	h := piHost("5368709120") // 5 GiB free, 11 GiB to copy
	e, out := relayEnv(h, "\n")
	err := RelayFolders().Fix(ctx, e)
	if err == nil || !strings.Contains(err.Error(), "at most 4.5 GB fits here") {
		t.Errorf("err = %v", err)
	}
	// It asks again (three times) before giving up.
	if !strings.Contains(out.String(), "don't all fit") || strings.Count(out.String(), "Folders to keep a copy of") != 3 {
		t.Errorf("no warning:\n%s", out)
	}
	if slices.Contains(h.Calls, piJoin) || e.Config.Sync != nil {
		t.Error("changed something although it doesn't fit")
	}

	// Choosing fewer folders that fit works.
	h2 := piHost("5368709120").On(sshPfx+"$HOME/.local/bin/roost sync join --add --peer-name pi --peer-id PI-ID --peer-ip 100.64.0.2 --folder .claude/projects", "ok", nil)
	e2, out2 := relayEnv(h2, ".claude/projects\ny\n")
	if err := RelayFolders().Fix(ctx, e2); err != nil {
		t.Fatalf("%v\n%s", err, out2)
	}
	if !slices.Equal(e2.Config.Sync, []string{".claude/projects"}) {
		t.Errorf("Sync = %v", e2.Config.Sync)
	}
	// A folder the box doesn't sync is refused.
	e3, _ := relayEnv(piHost("107374182400"), "documents\n")
	if err := RelayFolders().Fix(ctx, e3); err == nil || !strings.Contains(err.Error(), "doesn't sync \"documents\"") {
		t.Errorf("err = %v", err)
	}
}

func TestRelayFoldersCheck(t *testing.T) {
	t.Parallel()
	h := withSyncthing(hosttest.New()).
		OnHTTP("GET", st+"/rest/config/devices", `[{"deviceID":"BOX-ID","name":"devbox"}]`, nil).
		OnHTTP("GET", st+"/rest/config/folders", `[{"id":"roost-projects","devices":[{"deviceID":"PI-ID"},{"deviceID":"BOX-ID"}]},{"id":"roost-docs","paused":true,"devices":[{"deviceID":"BOX-ID"}]}]`, nil)
	e, _ := relayEnv(h, "")
	e.Config.Sync = []string{"projects"}
	if r := RelayFolders().Check(ctx, e); !r.OK {
		t.Errorf("projects: %+v", r)
	}
	e.Config.Sync = []string{"projects", "docs"}
	if r := RelayFolders().Check(ctx, e); r.OK || !strings.Contains(r.Detail, "docs") {
		t.Errorf("paused docs: %+v", r)
	}
}

func TestSyncRelayPairsTheLaptopWithThePi(t *testing.T) {
	t.Parallel()
	const laptopJoin = sshPiPfx + "$HOME/.local/bin/roost sync join --add --peer-name laptop --peer-id LAPTOP-ID --peer-ip 100.64.0.2 --folder projects"
	h := withSyncthing(hosttest.New()).Dir("/home/dev/projects").
		On(sshRelayID, `{"device_id":"PI-ID","tailscale_ip":"100.64.0.3","folders":["projects",".claude/projects"]}`, nil).
		On(laptopJoin, "ok", nil).
		OnHTTP("GET", st+"/rest/config/folders", `[{"id":"roost-projects","devices":[{"deviceID":"LAPTOP-ID"},{"deviceID":"BOX-ID"}]}]`, nil).
		OnHTTP("PUT", st+"/rest/config/devices/"+piID, "", nil).
		OnHTTP("PATCH", st+"/rest/config/folders/roost-projects", "", nil)
	e, _ := syncEnv(h, []string{"projects", "documents"}, "")
	e.Config.Waker = "pi"
	s := SyncRelay()
	if !s.Applies(e) {
		t.Fatal("doesn't apply on a laptop with a waker")
	}
	if r := s.Check(ctx, e); r.OK || !strings.Contains(r.Detail, "projects") {
		t.Errorf("before: %+v", r)
	}
	if err := s.Fix(ctx, e); err != nil {
		t.Fatal(err)
	}
	// Only the folders both carry (not documents); the laptop's existing
	// folder gains the pi and keeps the box.
	if !slices.Contains(h.Calls, laptopJoin) {
		t.Errorf("pi side not set up: %v", h.Calls)
	}
	body, _ := h.Requested("PATCH " + st + "/rest/config/folders/roost-projects")
	var patch struct {
		Devices []struct {
			DeviceID string `json:"deviceID"`
		} `json:"devices"`
	}
	if err := json.Unmarshal([]byte(body), &patch); err != nil || len(patch.Devices) != 3 {
		t.Errorf("patch = %s (%v)", body, err)
	}

	// A waker that keeps no copy (no Syncthing, or roost older than 0.3):
	// nothing to do, and the check passes.
	for _, why := range []string{"roost: syncthing isn't set up here (run: roost init)", "Error: unknown flag: --shared"} {
		none := hosttest.New().On(sshRelayID, why, errExit1)
		ne, _ := syncEnv(none, []string{"projects"}, "")
		ne.Config.Waker = "pi"
		if r := s.Check(ctx, ne); !r.OK {
			t.Errorf("%q: %+v", why, r)
		}
	}
	// No waker: the step doesn't apply.
	nw, _ := syncEnv(hosttest.New(), []string{"projects"}, "")
	nw.Config.Waker = NoWaker
	if s.Applies(nw) {
		t.Error("applies without a waker")
	}
}

// Folders already here (an earlier, smaller choice) need no new room: adding
// the rest later only counts what still has to come.
func TestRelayFoldersAddsMoreLater(t *testing.T) {
	t.Parallel()
	const addJoin = sshPfx + "$HOME/.local/bin/roost sync join --add --peer-name pi --peer-id PI-ID --peer-ip 100.64.0.2 --folder projects --folder .claude/projects"
	// 10.5 GiB free: projects (10 GiB) is already here, so only 1 GiB is new.
	h := piHost("11274289152").
		OnHTTPSeq("GET", st+"/rest/config/folders",
			hosttest.Result{Out: `[{"id":"roost-projects","devices":[{"deviceID":"PI-ID"},{"deviceID":"BOX-ID"}]}]`},
			hosttest.Result{Out: `[{"id":"roost-projects","devices":[{"deviceID":"PI-ID"},{"deviceID":"BOX-ID"}]}]`},
			hosttest.Result{Out: `[{"id":"roost-projects"},{"id":"roost-claude-projects","paused":true}]`}).
		On(addJoin, "ok", nil)
	e, out := relayEnv(h, "\ny\n")
	if err := RelayFolders().Fix(ctx, e); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"(already here)", "still to copy", "1.0 GB"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if !slices.Contains(h.Calls, addJoin) {
		t.Errorf("box side not updated: %v", h.Calls)
	}
	// The new folder is created (paused, versioned); the existing one only
	// gains devices it lacks.
	if _, ok := h.Requested("PUT " + st + "/rest/config/folders/roost-claude-projects"); !ok {
		t.Errorf("new folder not created: %v", h.Requests)
	}
	if _, ok := h.Requested("PUT " + st + "/rest/config/folders/roost-projects"); ok {
		t.Error("existing folder replaced")
	}
}
