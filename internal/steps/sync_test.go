package steps

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host/hosttest"
	"github.com/cemolmez/roost/internal/step"
	"github.com/cemolmez/roost/internal/syncthing"
	"github.com/cemolmez/roost/internal/ui"
)

const (
	st       = "http://127.0.0.1:8384"
	myID     = "LAPTOP-ID"
	boxID    = "BOX-ID"
	stConfig = "/home/dev/.local/state/syncthing/config.xml"
	sshPfx   = "ssh -o BatchMode=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=accept-new dev@devbox "
)

// withSyncthing gives a fake a running Syncthing and a tailnet IP.
func withSyncthing(h *hosttest.Fake) *hosttest.Fake {
	return h.Bin("syncthing").
		File(stConfig, `<configuration><gui tls="false"><address>127.0.0.1:8384</address><apikey>k</apikey></gui></configuration>`).
		On("tailscale status --json", `{"BackendState":"Running","Self":{"HostName":"laptop","TailscaleIPs":["100.64.0.2","fd7a::2"]}}`, nil).
		OnHTTP("GET", st+"/rest/system/status", `{"myID":"`+myID+`"}`, nil)
}

func syncEnv(h *hosttest.Fake, folders []string, answers string) (*step.Env, *bytes.Buffer) {
	var out bytes.Buffer
	e := clientEnv(h)
	e.Config.Sync = folders
	e.UI = ui.New(&out, strings.NewReader(answers))
	return e, &out
}

func TestFolderIDAndIgnores(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"projects": "roost-projects", ".claude/projects": "roost-claude-projects",
		"JokerSoftWorkSpace": "roost-jokersoftworkspace", "work/client_a": "roost-work-client-a",
	} {
		if got := syncthing.FolderID(in); got != want {
			t.Errorf("FolderID(%q) = %q, want %q", in, got, want)
		}
	}
	for _, risky := range []string{"build", "dist", "target", "src"} {
		if slices.Contains(syncthing.Ignores, risky) {
			t.Errorf("%q may hold real source and must be synced", risky)
		}
	}
}

func TestSyncthingRunningFixCreatesConfigWithoutSampleFolder(t *testing.T) {
	t.Parallel()
	// No config.xml yet: Fix generates one without Syncthing's sample ~/Sync
	// folder, enables the service, then waits for the API (which this fake
	// never provides, so it times out).
	h := hosttest.New().Bin("syncthing").
		On("syncthing generate --no-default-folder", "", nil).
		On("systemctl --user enable --now syncthing", "", nil)
	err := SyncthingRunning().Fix(ctx, env(h, config.RoleBox))
	if err == nil || !strings.Contains(err.Error(), "didn't start") {
		t.Errorf("err = %v", err)
	}
	if !h.Ran("syncthing generate --no-default-folder") || !h.Ran("systemctl --user enable --now syncthing") {
		t.Errorf("calls = %v", h.Calls)
	}

	// Config exists: no generate.
	ok := withSyncthing(hosttest.New()).On("systemctl --user enable --now syncthing", "", nil)
	if err := SyncthingRunning().Fix(ctx, env(ok, config.RoleBox)); err != nil {
		t.Fatal(err)
	}
	if ok.Ran("syncthing generate --no-default-folder") {
		t.Error("regenerated an existing config")
	}
}

func TestSyncthingPrivate(t *testing.T) {
	t.Parallel()
	open := withSyncthing(hosttest.New()).
		OnHTTP("GET", st+"/rest/config/options", `{"listenAddresses":["default"],"globalAnnounceEnabled":true,"relaysEnabled":true}`, nil).
		OnHTTP("PATCH", st+"/rest/config/options", "", nil).
		OnHTTP("GET", st+"/rest/config/folders", `[]`, nil)
	e := env(open, config.RoleBox)
	if r := SyncthingPrivate().Check(ctx, e); r.OK {
		t.Error("open Syncthing passed")
	}
	if err := SyncthingPrivate().Fix(ctx, e); err != nil {
		t.Fatal(err)
	}
	body, _ := open.Requested("PATCH " + st + "/rest/config/options")
	var o syncthing.Options
	if err := json.Unmarshal([]byte(body), &o); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(o.ListenAddresses, []string{"tcp://100.64.0.2:22000"}) || o.GlobalAnnounceEnabled || o.LocalAnnounceEnabled ||
		o.RelaysEnabled || o.NATEnabled || o.URAccepted != -1 {
		t.Errorf("options = %+v", o)
	}

	// Existing non-roost folders: ask first, and "no" changes nothing.
	theirs := withSyncthing(hosttest.New()).
		OnHTTP("GET", st+"/rest/config/folders", `[{"id":"photos"}]`, nil)
	te := env(theirs, config.RoleBox)
	te.UI = ui.New(&bytes.Buffer{}, strings.NewReader("\n"))
	if err := SyncthingPrivate().Fix(ctx, te); err == nil {
		t.Error("changed a Syncthing that syncs other folders without asking")
	}
	if _, changed := theirs.Requested("PATCH "); changed {
		t.Error("options changed after the user declined")
	}

	private := withSyncthing(hosttest.New()).
		OnHTTP("GET", st+"/rest/config/options", `{"listenAddresses":["tcp://100.64.0.2:22000"],"urAccepted":-1}`, nil)
	if r := SyncthingPrivate().Check(ctx, env(private, config.RoleBox)); !r.OK {
		t.Errorf("private: %+v", r)
	}
}

func TestShareIsPausedVersionedAndKeepsExistingIgnores(t *testing.T) {
	t.Parallel()
	h := withSyncthing(hosttest.New()).
		File("/home/dev/projects/.stignore", "my-own-rule\n").
		OnHTTP("GET", st+"/rest/config/folders", `[]`, nil).
		OnHTTP("PUT", st+"/rest/config/devices/"+boxID, "", nil).
		OnHTTP("PUT", st+"/rest/config/folders/roost-projects", "", nil).
		OnHTTP("PUT", st+"/rest/config/folders/roost-claude-projects", "", nil)
	peer := Peer{Name: "devbox", DeviceID: boxID, TailscaleIP: "100.64.0.1"}
	if err := Share(ctx, h, peer, []string{"projects", ".claude/projects"}, nil); err != nil {
		t.Fatal(err)
	}
	dev, _ := h.Requested("PUT " + st + "/rest/config/devices/" + boxID)
	if !strings.Contains(dev, `"addresses":["tcp://100.64.0.1:22000"]`) {
		t.Errorf("device = %s", dev)
	}
	body, _ := h.Requested("PUT " + st + "/rest/config/folders/roost-projects")
	var f syncthing.Folder
	if err := json.Unmarshal([]byte(body), &f); err != nil {
		t.Fatal(err)
	}
	if !f.Paused || f.MaxConflicts != -1 || f.Versioning.Type != "staggered" || f.Versioning.Params["maxAge"] != "2592000" ||
		f.Path != "/home/dev/projects" || f.Type != "sendreceive" || len(f.Devices) != 2 {
		t.Errorf("folder = %+v", f)
	}
	if got := string(h.Files["/home/dev/projects/.stignore"]); got != "my-own-rule\n" {
		t.Errorf("existing .stignore overwritten: %q", got)
	}
	if got := string(h.Files["/home/dev/.claude/projects/.stignore"]); !strings.Contains(got, "node_modules") {
		t.Errorf("new .stignore = %q", got)
	}
	if err := Share(ctx, h, peer, []string{".ssh"}, nil); err == nil {
		t.Error("shared a hidden folder")
	}
}

// A third device (the Pi) joins a folder that already syncs between the
// laptop and the box: it's added to the folder's devices, nothing else
// changes. Replacing the folder would drop the laptop and pause it.
func TestShareAddsADeviceToAnExistingFolder(t *testing.T) {
	t.Parallel()
	const piID = "PI-ID"
	h := withSyncthing(hosttest.New()).Dir("/home/dev/projects").
		OnHTTP("GET", st+"/rest/config/folders", `[{"id":"roost-projects","path":"/home/dev/projects","paused":false,"devices":[{"deviceID":"LAPTOP-ID"},{"deviceID":"BOX-ID"}]}]`, nil).
		OnHTTP("PUT", st+"/rest/config/devices/"+piID, "", nil).
		OnHTTP("PATCH", st+"/rest/config/folders/roost-projects", "", nil)
	if err := Share(ctx, h, Peer{Name: "pi", DeviceID: piID, TailscaleIP: "100.64.0.3"}, []string{"projects"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, replaced := h.Requested("PUT " + st + "/rest/config/folders/roost-projects"); replaced {
		t.Error("replaced an existing folder instead of adding the device")
	}
	body, _ := h.Requested("PATCH " + st + "/rest/config/folders/roost-projects")
	var patch struct {
		Devices []syncthing.FolderDevice `json:"devices"`
		Paused  *bool                    `json:"paused"`
	}
	if err := json.Unmarshal([]byte(body), &patch); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, d := range patch.Devices {
		ids = append(ids, d.DeviceID)
	}
	if !slices.Equal(ids, []string{"LAPTOP-ID", "BOX-ID", piID}) || patch.Paused != nil {
		t.Errorf("patch = %s", body)
	}

	// Already shared with that device: nothing to change.
	again := withSyncthing(hosttest.New()).Dir("/home/dev/projects").
		OnHTTP("GET", st+"/rest/config/folders", `[{"id":"roost-projects","devices":[{"deviceID":"LAPTOP-ID"},{"deviceID":"PI-ID"}]}]`, nil).
		OnHTTP("PUT", st+"/rest/config/devices/"+piID, "", nil)
	if err := Share(ctx, again, Peer{Name: "pi", DeviceID: piID, TailscaleIP: "100.64.0.3"}, []string{"projects"}, nil); err != nil {
		t.Fatal(err)
	}
}

const (
	boxIdentityJSON = `{"device_id":"BOX-ID","tailscale_ip":"100.64.0.1","sizes":{"projects":1073741824}}`
	sshID           = sshPfx + "$HOME/.local/bin/roost sync id --folder projects"
	sshJoin         = sshPfx + "$HOME/.local/bin/roost sync join --peer-name laptop --peer-id LAPTOP-ID --peer-ip 100.64.0.2 --folder projects"
	sshResume       = sshPfx + "$HOME/.local/bin/roost sync resume"
)

func pairingHost() *hosttest.Fake {
	return withSyncthing(hosttest.New()).Dir("/home/dev/projects").
		On(pingDevbox, "pong", nil).
		On(sshID, boxIdentityJSON, nil).
		On("du -sb --exclude=node_modules --exclude=.next --exclude=.nuxt --exclude=.venv --exclude=__pycache__ --exclude=.turbo --exclude=.parcel-cache --exclude=.pytest_cache --exclude=.mypy_cache --exclude=.stversions /home/dev/projects", "2147483648\t/home/dev/projects", nil).
		On(sshJoin, "ok", nil).
		On(sshResume, "ok", nil).
		OnHTTP("PUT", st+"/rest/config/devices/"+boxID, "", nil).
		OnHTTP("PUT", st+"/rest/config/folders/roost-projects", "", nil).
		OnHTTP("GET", st+"/rest/config/folders", `[{"id":"roost-projects","paused":true}]`, nil).
		OnHTTP("PATCH", st+"/rest/config/folders/roost-projects", "", nil)
}

func TestStartSyncExplainsMergeThenPairsBothSides(t *testing.T) {
	t.Parallel()
	h := pairingHost()
	e, out := syncEnv(h, []string{"projects"}, "y\n")
	if err := SyncFolders().Fix(ctx, e); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"Nothing is deleted", "sync-conflict", ".stversions/ for 30 days", "2.0 GB", "1.0 GB"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("explanation missing %q:\n%s", want, out)
		}
	}
	// Order: box joins (paused), laptop shares (paused), box resumes, laptop resumes.
	join, resume := slices.Index(h.Calls, sshJoin), slices.Index(h.Calls, sshResume)
	if join < 0 || resume < join {
		t.Errorf("ssh order wrong: %v", h.Calls)
	}
	if _, ok := h.Requested("PATCH " + st + "/rest/config/folders/roost-projects"); !ok {
		t.Error("laptop side not resumed")
	}
}

func TestStartSyncNoMeansNothingChanges(t *testing.T) {
	t.Parallel()
	h := pairingHost()
	e, _ := syncEnv(h, []string{"projects"}, "n\n")
	if err := SyncFolders().Fix(ctx, e); err == nil {
		t.Fatal("expected not-started error")
	}
	if slices.Contains(h.Calls, sshJoin) {
		t.Error("box was changed after the user said no")
	}
	for _, r := range h.Requests {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("changed local Syncthing after no: %s", r)
		}
	}
}

func TestChooseSyncFolders(t *testing.T) {
	t.Parallel()
	const (
		find = "find /home/dev -mindepth 1 -maxdepth 1 -not -name .* -printf %y %s %f\\n"
		du   = "du -b -d 2 --exclude=node_modules --exclude=.next --exclude=.nuxt --exclude=.venv --exclude=__pycache__ --exclude=.turbo --exclude=.parcel-cache --exclude=.pytest_cache --exclude=.mypy_cache --exclude=.stversions /home/dev/Work /home/dev/documents /home/dev/go /home/dev/projects"
	)
	h := withSyncthing(hosttest.New()).Dir("/home/dev/.claude/projects").
		On(find, "d 4096 projects\nd 4096 documents\nd 4096 go\nd 4096 Work\nf 704643072 backup.sql.gz\nd 4096 My Stuff", nil).
		On(du, strings.Join([]string{
			"47244640256\t/home/dev/Work", "38654705664\t/home/dev/Work/archive", "28991029248\t/home/dev/Work/archive/HetznerV1",
			"1048576\t/home/dev/Work/notes", "122880\t/home/dev/documents", "4080218931\t/home/dev/go",
			"47244640256\t/home/dev/projects",
		}, "\n"), nil)
	// Accept the suggested folders, leave out 1 (Work/archive), sync Claude history.
	e, out := syncEnv(h, nil, "\n1\ny\n")
	if err := chooseSyncFolders(ctx, e); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Work", "documents", "projects", ".claude/projects"}; !slices.Equal(e.Config.Sync, want) {
		t.Errorf("Sync = %v, want %v (go is a tool folder, not suggested)", e.Config.Sync, want)
	}
	if !slices.Equal(e.Config.SyncSkip, []string{"Work/archive"}) {
		t.Errorf("SyncSkip = %v", e.Config.SyncSkip)
	}
	for _, want := range []string{"44.0 GB", "Go's download cache", "backup.sql.gz", "1) ~/Work/archive", "36.0 GB"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("listing lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out.String(), "My Stuff") {
		t.Errorf("listed a folder name roost can't sync:\n%s", out)
	}
	cfg, err := config.Load(h)
	if err != nil || !slices.Equal(cfg.Sync, e.Config.Sync) || !slices.Equal(cfg.SyncSkip, e.Config.SyncSkip) {
		t.Errorf("not saved: %+v %v", cfg, err)
	}
	if got := ignoreFile("Work", cfg.SyncSkip); !strings.Contains(got, "\n/archive\n") || !strings.Contains(got, "node_modules") {
		t.Errorf("ignore file = %q", got)
	}

	yes, _ := syncEnv(withSyncthing(hosttest.New()), nil, "")
	yes.UI.Yes = true
	if err := chooseSyncFolders(ctx, yes); err == nil || !strings.Contains(err.Error(), "--sync") {
		t.Errorf("--yes without --sync: %v", err)
	}
}

func TestSyncFoldersCheck(t *testing.T) {
	t.Parallel()
	h := withSyncthing(hosttest.New()).
		OnHTTP("GET", st+"/rest/config/folders", `[{"id":"roost-projects","paused":false,"devices":[{"deviceID":"A"},{"deviceID":"B"}]},{"id":"roost-docs","paused":true,"devices":[{"deviceID":"A"},{"deviceID":"B"}]}]`, nil)
	for _, tc := range []struct {
		sync   []string
		ok     bool
		detail string
	}{
		{nil, false, "haven't chosen"},
		{[]string{}, true, ""},
		{[]string{"projects"}, true, ""},
		{[]string{"projects", "docs", "notes"}, false, "not syncing yet: docs, notes"},
	} {
		e, _ := syncEnv(h, tc.sync, "")
		if r := SyncFolders().Check(ctx, e); r.OK != tc.ok || !strings.Contains(r.Detail, tc.detail) {
			t.Errorf("sync=%v: %+v", tc.sync, r)
		}
	}
}

func TestSyncHealthy(t *testing.T) {
	t.Parallel()
	const conflictFind = "find /home/dev/projects ( -name node_modules -o -name .stversions ) -prune -o -name *.sync-conflict-* -print"
	base := func(connected bool, need int, conflicts string) *hosttest.Fake {
		c := "false"
		if connected {
			c = "true"
		}
		return withSyncthing(hosttest.New()).
			OnHTTP("GET", st+"/rest/config/folders", `[{"id":"roost-projects","devices":[{"deviceID":"LAPTOP-ID"},{"deviceID":"BOX-ID"}]}]`, nil).
			OnHTTP("GET", st+"/rest/system/connections", `{"connections":{"BOX-ID":{"connected":`+c+`}}}`, nil).
			OnHTTP("GET", st+"/rest/db/completion?device=BOX-ID&folder=roost-projects", fmt.Sprintf(`{"needItems":%d}`, need), nil).
			OnHTTP("GET", st+"/rest/db/status?folder=roost-projects", `{"state":"idle","needFiles":0}`, nil).
			On(conflictFind, conflicts, nil)
	}
	for _, tc := range []struct {
		name   string
		h      *hosttest.Fake
		ok     bool
		detail string
	}{
		{"in sync", base(true, 0, ""), true, ""},
		{"offline, waiting", base(false, 1, ""), false, "offline; 1 changes from this laptop are waiting"},
		{"conflict", base(true, 0, "/home/dev/projects/app.sync-conflict-20261129-1-X.js"), false, "projects/app.sync-conflict"},
	} {
		e, _ := syncEnv(tc.h, []string{"projects"}, "")
		if r := SyncHealthy().Check(ctx, e); r.OK != tc.ok || !strings.Contains(r.Detail, tc.detail) {
			t.Errorf("%s: %+v", tc.name, r)
		}
	}
	if r := SyncHealthy().Check(ctx, func() *step.Env { e, _ := syncEnv(hosttest.New(), []string{}, ""); return e }()); !r.OK {
		t.Errorf("no folders chosen should pass: %+v", r)
	}
}

// With the Pi keeping a copy, the box is still found by name (not "the
// first other device"), and the state says what the Pi still needs.
func TestSyncStateFindsTheBoxByNameAndCountsTheRelay(t *testing.T) {
	t.Parallel()
	h := withSyncthing(hosttest.New()).
		OnHTTP("GET", st+"/rest/config/devices", `[{"deviceID":"LAPTOP-ID","name":"laptop"},{"deviceID":"PI-ID","name":"pi"},{"deviceID":"BOX-ID","name":"devbox"}]`, nil).
		OnHTTP("GET", st+"/rest/config/folders", `[{"id":"roost-projects","devices":[{"deviceID":"LAPTOP-ID"},{"deviceID":"PI-ID"},{"deviceID":"BOX-ID"}]}]`, nil).
		OnHTTP("GET", st+"/rest/system/connections", `{"connections":{"BOX-ID":{"connected":false},"PI-ID":{"connected":true}}}`, nil).
		OnHTTP("GET", st+"/rest/db/completion?device=BOX-ID&folder=roost-projects", `{"needItems":4}`, nil).
		OnHTTP("GET", st+"/rest/db/completion?device=PI-ID&folder=roost-projects", `{"needItems":0}`, nil).
		OnHTTP("GET", st+"/rest/db/status?folder=roost-projects", `{"state":"idle","needFiles":0}`, nil).
		On("find /home/dev/projects ( -name node_modules -o -name .stversions ) -prune -o -name *.sync-conflict-* -print", "", nil)
	e, _ := syncEnv(h, []string{"projects"}, "")
	e.Config.Waker = "pi"
	s, err := GetSyncState(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	if s.Connected || s.Waiting != 4 || s.Relay != "pi" || !s.RelayConnected || s.RelayWaiting != 0 || !s.RelayHasAll() {
		t.Errorf("state = %+v", s)
	}

	// No waker, or a waker that doesn't share the folder: no relay.
	e.Config.Waker = NoWaker
	if s, _ := GetSyncState(ctx, e); s.Relay != "" || s.RelayHasAll() {
		t.Errorf("no waker: %+v", s)
	}
}

func TestSyncAutoWake(t *testing.T) {
	t.Parallel()
	const svc, tmr = "/home/dev/.config/systemd/user/roost-autowake.service", "/home/dev/.config/systemd/user/roost-autowake.timer"
	h := withSyncthing(hosttest.New()).File("/home/dev/.local/bin/roost", "bin").
		On("systemctl --user daemon-reload", "", nil).
		On("systemctl --user enable --now roost-autowake.timer", "", nil).
		On("systemctl --user is-active --quiet roost-autowake.timer", "", nil).
		On("tailscale status --json", `{"BackendState":"Running","Self":{"HostName":"laptop","TailscaleIPs":["100.64.0.2"]},"Peer":{"x":{"HostName":"pi","DNSName":"pi.tail.ts.net."}}}`, nil)

	// Not asked yet: Enter accepts the suggested "pi" found on the tailnet.
	e, out := syncEnv(h, []string{"projects"}, "\n")
	if r := SyncAutoWake().Check(ctx, e); r.OK {
		t.Error("passed before choosing a waker")
	}
	if err := SyncAutoWake().Fix(ctx, e); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if e.Config.Waker != "pi" || !strings.Contains(string(h.Files[svc]), "ExecStart=/home/dev/.local/bin/roost sync nudge") || len(h.Files[tmr]) == 0 {
		t.Errorf("waker=%q service=%q", e.Config.Waker, h.Files[svc])
	}
	if r := SyncAutoWake().Check(ctx, e); !r.OK {
		t.Errorf("after fix: %+v", r)
	}

	// "none" turns it off and installs nothing.
	h2 := withSyncthing(hosttest.New()).File("/home/dev/.local/bin/roost", "bin").
		On("tailscale status --json", `{"BackendState":"Running","Self":{"HostName":"laptop"}}`, nil)
	e2, _ := syncEnv(h2, []string{"projects"}, "\n") // no pi on the tailnet: default is none
	if err := SyncAutoWake().Fix(ctx, e2); err != nil || e2.Config.Waker != NoWaker || h2.Exists(svc) {
		t.Errorf("err=%v waker=%q", err, e2.Config.Waker)
	}
	if r := SyncAutoWake().Check(ctx, e2); !r.OK {
		t.Errorf("none should pass: %+v", r)
	}
}

func TestStartSyncBeforeTheBoxExists(t *testing.T) {
	t.Parallel()
	h := pairingHost().On(pingDevbox, "", errors.New("no such host"))
	e, _ := syncEnv(h, []string{"projects"}, "y\n")
	err := SyncFolders().Fix(ctx, e)
	if err == nil || !strings.Contains(err.Error(), "chosen and saved") {
		t.Errorf("err = %v", err)
	}
	if slices.Contains(h.Calls, sshJoin) || len(h.Requests) > 0 {
		t.Errorf("touched something although the box isn't there: %v %v", h.Calls, h.Requests)
	}
}
