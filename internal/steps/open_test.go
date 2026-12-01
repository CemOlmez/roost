package steps

import (
	"errors"
	"strings"
	"testing"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host/hosttest"
)

func TestRCNavigator(t *testing.T) {
	t.Parallel()
	h := hosttest.New()
	e := env(h, config.RoleBox)
	if r := RCNavigator().Check(ctx, e); r.OK {
		t.Error("passed without instructions")
	}
	if err := RCNavigator().Fix(ctx, e); err != nil {
		t.Fatal(err)
	}
	md := string(h.Files["/home/dev/.local/share/roost/navigator/CLAUDE.md"])
	for _, want := range []string{"roost open ~/X --continue", "--trust", "Don't edit project files from here"} {
		if !strings.Contains(md, want) {
			t.Errorf("navigator CLAUDE.md lacks %q", want)
		}
	}
	if r := RCNavigator().Check(ctx, e); !r.OK {
		t.Errorf("after fix: %+v", r)
	}
	e.Config.RCDir = "/home/dev/projects"
	if r := RCNavigator().Check(ctx, env(hosttest.New(), config.RoleBox)); r.OK {
		t.Error("default rc dir without navigator passed")
	}
}

func TestResolveFolder(t *testing.T) {
	t.Parallel()
	h := hosttest.New()
	for in, want := range map[string]string{
		"~/JokerSoftWorkSpace": "/home/dev/JokerSoftWorkSpace", "projects/x": "/home/dev/projects/x",
		"/home/dev/Invisible War": "/home/dev/Invisible War", "~": "/home/dev",
	} {
		if got, err := ResolveFolder(h, in); err != nil || got != want {
			t.Errorf("ResolveFolder(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"/etc", "~/../other", "/home/devil"} {
		if _, err := ResolveFolder(h, bad); err == nil {
			t.Errorf("ResolveFolder(%q) allowed", bad)
		}
	}
}

func TestFolderSessions(t *testing.T) {
	t.Parallel()
	const sd = "/home/dev/.claude/projects/-home-dev-JokerSoftWorkSpace"
	h := hosttest.New().Dir(sd).
		On("find "+sd+" -maxdepth 1 -name *.jsonl -printf %T@ %f\\n",
			"1764500000.5 aaaaaaaa-1111.jsonl\n1764600000.1 bbbbbbbb-2222.jsonl\nnot a line", nil).
		On("head -c 262144 "+sd+"/aaaaaaaa-1111.jsonl", `{"type":"summary"}`+"\n"+`{"type":"user","message":{"content":"fix the listing import timeout"}}`, nil).
		On("head -c 262144 "+sd+"/bbbbbbbb-2222.jsonl",
			`{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}`+"\n"+
				`{"type":"user","message":{"content":[{"type":"text","text":"add   WhatsApp\ntemplate flow"}]}}`, nil)
	list, err := FolderSessions(ctx, env(h, config.RoleBox), "/home/dev/JokerSoftWorkSpace", 10)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if list[0].ID != "bbbbbbbb-2222" || list[0].First != "add WhatsApp template flow" || list[1].First != "fix the listing import timeout" {
		t.Errorf("list = %+v", list)
	}
	// Claude's index wins when present; empty chats are skipped.
	h.File(sd+"/sessions-index.json", `{"entries":[{"sessionId":"aaaaaaaa-1111","summary":"Listing import timeout fix"},{"sessionId":"x","isSidechain":true}]}`).
		On("find "+sd+" -maxdepth 1 -name *.jsonl -printf %T@ %f\\n",
			"1764500000.5 aaaaaaaa-1111.jsonl\n1764600000.1 bbbbbbbb-2222.jsonl\n1764700000.1 cccccccc-3333.jsonl", nil).
		On("head -c 262144 "+sd+"/cccccccc-3333.jsonl", `{"type":"mode"}`, nil)
	list, _ = FolderSessions(ctx, env(h, config.RoleBox), "/home/dev/JokerSoftWorkSpace", 10)
	if len(list) != 2 || list[1].First != "Listing import timeout fix" {
		t.Errorf("with index: %+v", list)
	}
	if got, _ := FolderSessions(ctx, env(hosttest.New(), config.RoleBox), "/home/dev/new", 10); got != nil {
		t.Errorf("folder without chats: %+v", got)
	}
}

const (
	openNewWindow = "tmux -L roost-rc new-window -d -P -F #{window_id} -t roost-rc: -n JokerSoftWorkSpace -c /home/dev/JokerSoftWorkSpace /usr/bin/claude --remote-control JokerSoftWorkSpace"
	openCapture   = "tmux -L roost-rc capture-pane -p -t @7"
	trustScreenUI = " Accessing workspace:\n /home/dev/JokerSoftWorkSpace\n ❯ No, exit\n   Yes, I trust this folder\n Enter to confirm"
	activeScreen  = " /home/dev/JokerSoftWorkSpace · /rc\n  /remote-control is active · Continue here, on your phone"
)

func openHost() *hosttest.Fake {
	return hosttest.New().Bin("claude", "tmux").
		On("tmux -L roost-rc has-session -t roost-rc", "", nil)
}

func TestOpenSessionConnects(t *testing.T) {
	t.Parallel()
	h := openHost().On(openNewWindow+" --continue", "@7", nil).
		OnSeq(openCapture, hosttest.Result{Out: "starting"}, hosttest.Result{Out: activeScreen})
	name, err := OpenSession(ctx, env(h, config.RoleBox), "/home/dev/JokerSoftWorkSpace", OpenOptions{Continue: true})
	if err != nil || name != "JokerSoftWorkSpace" {
		t.Errorf("name=%q err=%v calls=%v", name, err, h.Calls)
	}
}

func TestOpenSessionTrust(t *testing.T) {
	t.Parallel()
	// Not agreed: the window is closed, nothing is answered.
	no := openHost().On(openNewWindow, "@7", nil).On(openCapture, trustScreenUI, nil).
		On("tmux -L roost-rc kill-window -t @7", "", nil)
	if _, err := OpenSession(ctx, env(no, config.RoleBox), "/home/dev/JokerSoftWorkSpace", OpenOptions{}); !errors.Is(err, ErrNotTrusted) {
		t.Errorf("err = %v", err)
	}
	if no.Ran("tmux -L roost-rc send-keys -t @7 Enter") || !no.Ran("tmux -L roost-rc kill-window -t @7") {
		t.Errorf("calls = %v", no.Calls)
	}

	// Agreed (--trust): Down (off the default "No, exit"), Enter, then connected.
	yes := openHost().On(openNewWindow, "@7", nil).
		OnSeq(openCapture, hosttest.Result{Out: trustScreenUI}, hosttest.Result{Out: activeScreen}).
		On("tmux -L roost-rc send-keys -t @7 Down", "", nil).
		On("tmux -L roost-rc send-keys -t @7 Enter", "", nil)
	if _, err := OpenSession(ctx, env(yes, config.RoleBox), "/home/dev/JokerSoftWorkSpace", OpenOptions{Trust: true}); err != nil {
		t.Fatal(err)
	}
	down, enter := -1, -1
	for i, c := range yes.Calls {
		switch c {
		case "tmux -L roost-rc send-keys -t @7 Down":
			down = i
		case "tmux -L roost-rc send-keys -t @7 Enter":
			enter = i
		}
	}
	if down < 0 || enter < down {
		t.Errorf("Down must come before Enter: %v", yes.Calls)
	}
}

func TestOpenSessionFailures(t *testing.T) {
	t.Parallel()
	exited := openHost().On(openNewWindow+" --continue", "@7", nil).On(openCapture, "", errors.New("can't find window"))
	if _, err := OpenSession(ctx, env(exited, config.RoleBox), "/home/dev/JokerSoftWorkSpace", OpenOptions{Continue: true}); !errors.Is(err, ErrOpenExited) {
		t.Errorf("exited: %v", err)
	}
	noRC := hosttest.New().Bin("claude", "tmux").On("tmux -L roost-rc has-session -t roost-rc", "", errors.New("no server"))
	if _, err := OpenSession(ctx, env(noRC, config.RoleBox), "/home/dev/x", OpenOptions{}); err == nil || !strings.Contains(err.Error(), "isn't running") {
		t.Errorf("no RC: %v", err)
	}
	if _, err := OpenSession(ctx, env(openHost(), config.RoleBox), "/home/dev/x", OpenOptions{Resume: "x; rm -rf ~"}); err == nil {
		t.Error("accepted a bad chat ID")
	}
}
