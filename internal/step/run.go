package step

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Mode selects what Run does with failing steps.
type Mode int

const (
	// ModeCheck only reports (roost doctor).
	ModeCheck Mode = iota
	// ModeFix offers to fix failing steps (roost init).
	ModeFix
)

// Outcome is one step's result in a Report.
type Outcome struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status Status `json:"-"`
	State  string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Report summarises a run.
type Report struct {
	Outcomes []Outcome `json:"steps"`
	// Stopped is set when a fix needs a restart before continuing.
	Stopped bool `json:"stopped,omitempty"`
}

// Count returns how many outcomes have status s.
func (r Report) Count(s Status) int {
	n := 0
	for _, o := range r.Outcomes {
		if o.Status == s {
			n++
		}
	}
	return n
}

// Healthy reports whether at least one step ran and nothing is broken or
// waiting on the user. A run with no applicable steps is never healthy.
func (r Report) Healthy() bool {
	return len(r.Outcomes) > 0 && !r.Stopped && r.Count(StatusBroken) == 0 && r.Count(StatusManual) == 0
}

// Run checks every step in order, printing as it goes. In ModeFix it asks
// before fixing each broken step and re-checks afterwards.
func Run(ctx context.Context, env *Env, steps []Step, mode Mode) Report {
	var rep Report
	for _, s := range steps {
		if !s.Applies(env) {
			continue
		}
		o, restart := runOne(ctx, env, s, mode)
		o.State = o.Status.String()
		rep.Outcomes = append(rep.Outcomes, o)
		if restart {
			rep.Stopped = true
			break
		}
	}
	return rep
}

// runOne checks (and in ModeFix, fixes) one step. restart reports that a
// fix succeeded but needs a restart before anything else can be checked.
func runOne(ctx context.Context, env *Env, s Step, mode Mode) (o Outcome, restart bool) {
	u := env.UI
	title := s.Title(env)
	o = Outcome{ID: s.ID, Title: title}

	res := s.Check(ctx, env)
	if res.OK {
		u.OK(title)
		o.Status = StatusOK
		return o, false
	}

	if s.Fix == nil {
		u.Warn(title + "  " + u.Bold("[your action]"))
		if res.Detail != "" {
			u.Hint(res.Detail)
		}
		if s.Manual != nil {
			for _, line := range s.Manual(ctx, env) {
				u.Hint(line)
			}
		}
		o.Status, o.Detail = StatusManual, res.Detail
		if mode == ModeFix && waitForUser(ctx, env, s) {
			u.OK("done")
			o.Status, o.Detail = StatusOK, ""
		}
		return o, false
	}

	u.Fail(title)
	if res.Detail != "" {
		u.Hint(res.Detail)
	}
	o.Status, o.Detail = StatusBroken, res.Detail
	if mode == ModeCheck || !u.Confirm("Fix this now?", true) {
		return o, false
	}

	if err := s.Fix(ctx, env); err != nil {
		if errors.Is(err, ErrRestartRequired) {
			u.Warn(err.Error())
			o.Detail = err.Error()
			return o, true
		}
		u.Fail(fmt.Sprintf("fix failed: %v", err))
		o.Detail = err.Error()
		return o, false
	}

	if res := s.Check(ctx, env); res.OK {
		u.OK("fixed")
		o.Status, o.Detail = StatusOK, ""
		return o, false
	} else if res.Detail != "" {
		o.Detail = res.Detail
	}
	u.Fail("still not right" + suffix(o.Detail))
	return o, false
}

// waitForUser lets the user do a manual step right now (sign in, install a
// phone app) instead of re-running init: it waits for Enter, checks again,
// and repeats until the check passes or the user skips. Steps whose state
// can't be detected ask once and record the answer instead.
func waitForUser(ctx context.Context, env *Env, s Step) bool {
	u := env.UI
	if s.MarkDone != nil {
		if !u.Confirm("Done this already?", false) {
			return false
		}
		if err := s.MarkDone(ctx, env); err != nil {
			u.Fail(fmt.Sprintf("could not record it: %v", err))
			return false
		}
		return s.Check(ctx, env).OK
	}
	for ctx.Err() == nil {
		ans, ok := u.Prompt("Press Enter when done to check again, or type s to skip for now:")
		if !ok || strings.HasPrefix(strings.ToLower(ans), "s") {
			return false
		}
		res := s.Check(ctx, env)
		if res.OK {
			return true
		}
		u.Fail("not yet" + suffix(res.Detail))
	}
	return false
}

func suffix(detail string) string {
	if detail == "" {
		return ""
	}
	return ": " + detail
}
