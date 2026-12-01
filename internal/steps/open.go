package steps

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cemolmez/roost/internal/host"
	"github.com/cemolmez/roost/internal/step"
)

// The navigator: Remote Control's home base is a small folder with
// instructions (roost-navigator.md as CLAUDE.md) telling Claude to open
// projects with `roost open`, which starts a real session *inside* the
// project folder, in its own hidden tmux window, with Remote Control on.

// NavigatorDir is where Remote Control starts sessions unless rc_dir is set.
func NavigatorDir(h host.Host) string {
	return filepath.Join(h.HomeDir(), ".local", "share", "roost", "navigator")
}

// RCNavigator: the navigator folder exists with its instructions.
func RCNavigator() step.Step {
	return step.Step{
		ID:    "rc-navigator",
		Title: title("Navigator for Remote Control: ask it from your phone to open any project folder"),
		Roles: boxOnly,
		Check: func(_ context.Context, env *step.Env) step.Result {
			if env.Config.RCDir != "" {
				return step.Pass() // the user chose their own folder
			}
			if readText(env.Host, filepath.Join(NavigatorDir(env.Host), "CLAUDE.md")) != string(Asset("roost-navigator.md")) {
				return step.Failf("navigator instructions missing or out of date")
			}
			return step.Pass()
		},
		Fix: func(_ context.Context, env *step.Env) error {
			dir := NavigatorDir(env.Host)
			if err := env.Host.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			return env.Host.WriteFile(filepath.Join(dir, "CLAUDE.md"), Asset("roost-navigator.md"), 0o644)
		},
	}
}

// ClaudeSession is a past chat in a folder.
type ClaudeSession struct {
	ID      string
	Updated time.Time
	First   string // the first thing the user typed
}

// sessionsDir is where Claude Code keeps a folder's chats:
// every character other than a letter or digit becomes "-".
func sessionsDir(env *step.Env, dir string) string {
	var b strings.Builder
	for _, r := range dir {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return filepath.Join(claudeConfigDir(env), "projects", b.String())
}

// FolderSessions lists the most recent chats started in dir (newest first).
func FolderSessions(ctx context.Context, env *step.Env, dir string, limit int) ([]ClaudeSession, error) {
	sd := sessionsDir(env, dir)
	if !env.Host.Exists(sd) {
		return nil, nil
	}
	out, err := env.Host.Run(ctx, "find", sd, "-maxdepth", "1", "-name", "*.jsonl", "-printf", `%T@ %f\n`)
	if err != nil {
		return nil, err
	}
	var list []ClaudeSession
	for _, line := range strings.Split(out, "\n") {
		ts, name, ok := strings.Cut(strings.TrimSpace(line), " ")
		secs, err := strconv.ParseFloat(ts, 64)
		if !ok || err != nil || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		list = append(list, ClaudeSession{ID: strings.TrimSuffix(name, ".jsonl"), Updated: time.Unix(int64(secs), 0)})
	}
	slices.SortFunc(list, func(a, b ClaudeSession) int { return b.Updated.Compare(a.Updated) })

	// Claude Code's own index has a summary and the first prompt per chat.
	index := map[string]string{}
	if b, err := env.Host.ReadFile(filepath.Join(sd, "sessions-index.json")); err == nil {
		var idx struct {
			Entries []struct {
				SessionID   string `json:"sessionId"`
				Summary     string `json:"summary"`
				FirstPrompt string `json:"firstPrompt"`
				IsSidechain bool   `json:"isSidechain"`
			} `json:"entries"`
		}
		if json.Unmarshal(b, &idx) == nil {
			for _, e := range idx.Entries {
				if !e.IsSidechain {
					index[e.SessionID] = firstNonEmpty(e.Summary, e.FirstPrompt)
				}
			}
		}
	}
	var sessions []ClaudeSession
	for _, s := range list {
		s.First = index[s.ID]
		if s.First == "" {
			head, _ := env.Host.Run(ctx, "head", "-c", "262144", filepath.Join(sd, s.ID+".jsonl"))
			s.First = firstUserText(head)
		}
		if s.First == "" {
			continue // nothing was ever said in it; not worth resuming
		}
		s.First = shorten(s.First)
		if sessions = append(sessions, s); len(sessions) == limit {
			break
		}
	}
	return sessions, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" && !strings.HasPrefix(v, "<") {
			return v
		}
	}
	return ""
}

func shorten(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 70 {
		return string(r[:70]) + "…"
	}
	return s
}

// firstUserText finds the first real message the user typed in a chat log.
func firstUserText(jsonl string) string {
	sc := bufio.NewScanner(strings.NewReader(jsonl))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var e struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Type != "user" {
			continue
		}
		var text string
		if json.Unmarshal(e.Message.Content, &text) != nil {
			var parts []struct{ Type, Text string }
			if json.Unmarshal(e.Message.Content, &parts) == nil {
				for _, p := range parts {
					if p.Type == "text" {
						text = p.Text
						break
					}
				}
			}
		}
		text = strings.Join(strings.Fields(text), " ")
		if text == "" || strings.HasPrefix(text, "<") {
			continue // tool results, slash-command wrappers, system notes
		}
		return text
	}
	return ""
}

// OpenOptions choose how roost open starts Claude.
type OpenOptions struct {
	Continue bool   // pick up the last chat in the folder
	Resume   string // resume this chat ID
	Trust    bool   // answer Claude's first-run "trust this folder?" with yes
}

// Outcomes of OpenSession.
var (
	ErrNotTrusted = errors.New("folder not trusted yet")
	ErrOpenExited = errors.New("claude exited")
)

// validSessionID accepts Claude's chat IDs (UUIDs: lowercase hex and dashes).
func validSessionID(s string) bool {
	if len(s) < 8 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

// ResolveFolder turns "~/x", "x" or "/home/you/x" into an absolute folder
// inside home.
func ResolveFolder(h host.Host, arg string) (string, error) {
	home := h.HomeDir()
	p := strings.TrimSpace(arg)
	switch {
	case p == "~" || p == "":
		p = home
	case strings.HasPrefix(p, "~/"):
		p = filepath.Join(home, p[2:])
	case !filepath.IsAbs(p):
		p = filepath.Join(home, p)
	}
	p = filepath.Clean(p)
	if p != home && !strings.HasPrefix(p, home+"/") {
		return "", fmt.Errorf("%s is outside your home folder", arg)
	}
	if strings.ContainsAny(p, "\n\r\t") {
		return "", fmt.Errorf("%q has characters roost can't use", arg)
	}
	return p, nil
}

// OpenSession starts Claude with Remote Control inside dir, in a new hidden
// window of the Remote Control tmux server, and waits until it's connected.
// It returns the session's name in the Claude app.
func OpenSession(ctx context.Context, env *step.Env, dir string, o OpenOptions) (string, error) {
	h := env.Host
	if o.Resume != "" && !validSessionID(o.Resume) {
		return "", fmt.Errorf("%q isn't a chat ID (see roost open <folder> --list)", o.Resume)
	}
	claude := claudeBin(env)
	if claude == "" {
		return "", errors.New("claude isn't installed")
	}
	if _, err := h.Run(ctx, "tmux", "-L", rcSocket, "has-session", "-t", "roost-rc"); err != nil {
		return "", errors.New("the Remote Control service isn't running (check: roost doctor)")
	}
	if err := h.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := filepath.Base(dir)
	args := []string{"-L", rcSocket, "new-window", "-d", "-P", "-F", "#{window_id}", "-t", "roost-rc:", "-n", name, "-c", dir,
		claude, "--remote-control", name}
	switch {
	case o.Resume != "":
		args = append(args, "--resume", o.Resume)
	case o.Continue:
		args = append(args, "--continue")
	}
	win, err := h.Run(ctx, "tmux", args...)
	if err != nil {
		return "", err
	}
	win = strings.TrimSpace(win)

	deadline := time.Now().Add(rcConnectWait)
	answered := false
	for {
		screen, err := h.Run(ctx, "tmux", "-L", rcSocket, "capture-pane", "-p", "-t", win)
		switch {
		case err != nil:
			return "", ErrOpenExited
		case strings.Contains(screen, "remote-control is active"):
			return name, nil
		case strings.Contains(screen, "Yes, I trust this folder") && !answered:
			if !o.Trust {
				_, _ = h.Run(ctx, "tmux", "-L", rcSocket, "kill-window", "-t", win)
				return "", ErrNotTrusted
			}
			// The highlighted default is "No, exit": move down, then confirm.
			if _, err := h.Run(ctx, "tmux", "-L", rcSocket, "send-keys", "-t", win, "Down"); err != nil {
				return "", err
			}
			if _, err := h.Run(ctx, "tmux", "-L", rcSocket, "send-keys", "-t", win, "Enter"); err != nil {
				return "", err
			}
			answered = true
		}
		if time.Now().After(deadline) {
			return name, fmt.Errorf("started, but not connected after %s; see it with: roost rc attach (window %q)", rcConnectWait, name)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(rcPollEvery):
		}
	}
}

// UnderHome reports whether p is inside home (for messages).
func UnderHome(h host.Host, p string) string {
	if rel, err := filepath.Rel(h.HomeDir(), p); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + rel
	}
	return p
}
