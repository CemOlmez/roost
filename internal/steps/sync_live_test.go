//go:build live

package steps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cemolmez/roost/internal/host"
	"github.com/cemolmez/roost/internal/step"
	"github.com/cemolmez/roost/internal/syncthing"
)

// homeHost is the real host with a different home directory, so two
// Syncthing instances on one machine can play laptop and box.
type homeHost struct {
	host.Local
	home string
}

func (h homeHost) HomeDir() string { return h.home }

// TestLiveSyncMergeNeverLoses runs roost's own pairing code against two real
// Syncthing instances: ROOST_LIVE_SYNC_A / _B are their home dirs (configs in
// <home>/.local/state/syncthing, listening on 127.0.0.1:22101 / :22102), each
// with a "work" folder the caller seeded. See NOTES 2026-11-29.
func TestLiveSyncMergeNeverLoses(t *testing.T) {
	ha, hb := homeHost{home: os.Getenv("ROOST_LIVE_SYNC_A")}, homeHost{home: os.Getenv("ROOST_LIVE_SYNC_B")}
	if ha.home == "" || hb.home == "" {
		t.Skip("set ROOST_LIVE_SYNC_A and ROOST_LIVE_SYNC_B")
	}
	ctx := context.Background()
	ca, err := syncthing.Open(ha)
	if err != nil {
		t.Fatal(err)
	}
	cb, err := syncthing.Open(hb)
	if err != nil {
		t.Fatal(err)
	}
	ida, _ := ca.MyID(ctx)
	idb, _ := cb.MyID(ctx)

	// The same order roost init uses: box side (paused), laptop side (paused), resume both.
	if err := Share(ctx, hb, Peer{Name: "laptop", DeviceID: ida, TailscaleIP: "127.0.0.1", Port: 22101}, []string{"work"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := Share(ctx, ha, Peer{Name: "devbox", DeviceID: idb, TailscaleIP: "127.0.0.1", Port: 22102}, []string{"work"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, h := range []host.Host{hb, ha} {
		if err := SetPaused(ctx, h, false, nil); err != nil {
			t.Fatal(err)
		}
	}

	deadline := time.Now().Add(3 * time.Minute)
	for {
		cp, err := ca.PeerCompletion(ctx, "roost-work", idb)
		back, err2 := cb.PeerCompletion(ctx, "roost-work", ida)
		if err == nil && err2 == nil && cp.Done() && back.Done() && cp.RemoteState == "valid" && back.RemoteState == "valid" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not in sync after 3 minutes: %+v / %+v", cp, back)
		}
		time.Sleep(3 * time.Second)
	}
	time.Sleep(3 * time.Second) // let the last file land on disk

	for _, h := range []homeHost{ha, hb} {
		w := filepath.Join(h.home, "work")
		for _, f := range []string{"a_only.txt", "b_only.txt", "same.txt", "proj/app.js", "proj/.git/HEAD"} {
			if _, err := os.Stat(filepath.Join(w, f)); err != nil {
				t.Errorf("%s: %s missing", h.home, f)
			}
		}
		if cs, _ := filepath.Glob(filepath.Join(w, "proj", "app.sync-conflict-*.js")); len(cs) != 1 {
			t.Errorf("%s: want 1 conflict copy, got %v", h.home, cs)
		}
	}
	if _, err := os.Stat(filepath.Join(ha.home, "work/proj/node_modules")); err == nil {
		t.Error("node_modules was synced")
	}
	// Both edits of app.js survive: one as the file, one as the conflict copy.
	a, _ := os.ReadFile(filepath.Join(ha.home, "work/proj/app.js"))
	var c []byte
	if cs, _ := filepath.Glob(filepath.Join(ha.home, "work/proj/app.sync-conflict-*.js")); len(cs) == 1 {
		c, _ = os.ReadFile(cs[0])
	}
	if both := string(a) + string(c); !strings.Contains(both, "laptop edit") || !strings.Contains(both, "pc edit") {
		t.Errorf("an edit was lost: file=%q conflict=%q", a, c)
	}
}

// TestLiveWakeMAC runs the real network-card lookup on this machine (read-only).
func TestLiveWakeMAC(t *testing.T) {
	mac, err := WakeMAC(context.Background(), host.Local{})
	t.Logf("WakeMAC = %q, err = %v", mac, err)
	if mac == "" && err == nil {
		t.Error("neither a MAC nor an error")
	}
}

// TestLiveHomeSizes measures this machine's home folders the way the sync
// question does (read-only; prints the top-level sizes and big sub-folders).
func TestLiveHomeSizes(t *testing.T) {
	h := host.Local{}
	entries, err := os.ReadDir(h.HomeDir())
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, e.Name())
		}
	}
	start := time.Now()
	sizes := homeSizes(context.Background(), h, dirs)
	t.Logf("measured in %s", time.Since(start).Round(time.Second))
	for _, d := range dirs {
		t.Logf("%-22s %10s", d, human(sizes[d]))
	}
	for p, n := range sizes {
		if n >= bigSkipSize && strings.Contains(p, "/") {
			t.Logf("big: ~/%s %s", p, human(n))
		}
	}
}

// TestLiveFolderSessions lists this machine's recent chats for a folder the
// way `roost open --list` does (read-only). ROOST_LIVE_FOLDER picks the folder.
func TestLiveFolderSessions(t *testing.T) {
	dir := os.Getenv("ROOST_LIVE_FOLDER")
	if dir == "" {
		t.Skip("set ROOST_LIVE_FOLDER")
	}
	e := &step.Env{Host: host.Local{}}
	list, err := FolderSessions(context.Background(), e, dir, 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		t.Logf("%s  %s  %q", s.ID, s.Updated.Format("Jan 2 15:04"), s.First)
	}
}
