package steps

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cemolmez/roost/internal/config"
	"github.com/cemolmez/roost/internal/host"
	"github.com/cemolmez/roost/internal/step"
	"github.com/cemolmez/roost/internal/tailscale"
)

// Live checks a client runs against its box: they prove the setup works end
// to end, not just that it's configured.

var clientOnly = []config.Role{config.RoleClient}

// BoxName is the box a client connects to.
func BoxName(cfg config.Config) string {
	if cfg.Box != "" {
		return cfg.Box
	}
	return config.DefaultBoxName
}

// PingBox reports whether the box answers a Tailscale ping (one try, 3 s).
// --until-direct=false: a pong through a relay (DERP) counts; without it,
// tailscale ping exits 1 with "direct connection not established".
func PingBox(ctx context.Context, h host.Host, box string) bool {
	_, err := h.Run(ctx, "tailscale", "ping", "--c", "1", "--timeout", "3s", "--until-direct=false", box)
	return err == nil
}

// sshOpts never prompt: a check must fail rather than hang on a question.
var sshOpts = []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "StrictHostKeyChecking=accept-new"}

// SSHBox runs a command on the box over Tailscale SSH, as the same user.
func SSHBox(ctx context.Context, h host.Host, box, command string) (string, error) {
	args := append(append([]string{}, sshOpts...), h.Username()+"@"+box, command)
	return h.Run(ctx, "ssh", args...)
}

// remoteRoost is roost on the box; $HOME is expanded by the box's shell.
const remoteRoost = "$HOME/.local/bin/roost"

// BoxDoctor runs `roost doctor --json` on the box. It returns the steps that
// aren't OK (empty when the box is healthy).
func BoxDoctor(ctx context.Context, h host.Host, box string) ([]step.Outcome, error) {
	// doctor exits 1 when something needs attention but still prints JSON.
	out, err := SSHBox(ctx, h, box, remoteRoost+" doctor --json")
	var rep step.Report
	if jerr := json.Unmarshal([]byte(out), &rep); jerr != nil {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("unexpected output from roost on %s: %w", box, jerr)
	}
	if len(rep.Outcomes) == 0 {
		return nil, fmt.Errorf("roost on %s isn't set up yet (run roost init there)", box)
	}
	var bad []step.Outcome
	for _, o := range rep.Outcomes {
		if o.State != "ok" {
			bad = append(bad, o)
		}
	}
	return bad, nil
}

// BoxReachable: the box answers over the tailnet.
func BoxReachable() step.Step {
	return step.Step{
		ID: "box-reachable",
		Title: func(env *step.Env) string {
			return fmt.Sprintf("Your box %q answers over Tailscale", BoxName(env.Config))
		},
		Roles: []config.Role{config.RoleClient, config.RoleWaker},
		Check: func(ctx context.Context, env *step.Env) step.Result {
			box := BoxName(env.Config)
			if PingBox(ctx, env.Host, box) {
				return step.Pass()
			}
			st, err := tailscale.GetStatus(ctx, env.Host)
			if err != nil {
				return step.Failf("no answer from " + box)
			}
			for _, p := range st.Peers() {
				if strings.EqualFold(p.MagicDNSName(), box) {
					return step.Failf(box + " is on your tailnet but offline: is the PC on and logged in?")
				}
			}
			return step.Failf("no device called " + box + " on your tailnet yet")
		},
		Manual: func(_ context.Context, env *step.Env) []string {
			return []string{
				"Set up the box first (on it: the roost install command, role box, name " + BoxName(env.Config) + "),",
				"and make sure it's switched on. Then come back here.",
			}
		},
	}
}

// BoxHealthy: this laptop can log in to the box over SSH, and the box's own
// checks all pass (including Remote Control being connected).
func BoxHealthy() step.Step {
	return step.Step{
		ID: "box-healthy",
		Title: func(env *step.Env) string {
			return fmt.Sprintf("SSH into %q works and everything on it checks out", BoxName(env.Config))
		},
		Roles: clientOnly,
		Check: func(ctx context.Context, env *step.Env) step.Result {
			box := BoxName(env.Config)
			bad, err := BoxDoctor(ctx, env.Host, box)
			if err != nil {
				return step.Failf("can't check the box over SSH: " + err.Error())
			}
			if len(bad) == 0 {
				return step.Pass()
			}
			names := make([]string, 0, len(bad))
			for _, o := range bad {
				names = append(names, o.ID)
			}
			return step.Failf(fmt.Sprintf("on %s, needs attention: %s", box, strings.Join(names, ", ")))
		},
		Manual: func(_ context.Context, env *step.Env) []string {
			box := BoxName(env.Config)
			return []string{
				fmt.Sprintf("If SSH fails: run  ssh %s@%s  once; Tailscale may show a link to approve this laptop.", env.Host.Username(), box),
				"  (roost logs in with your username here, so it must be the same on the box.)",
				"If something on the box needs attention: roost attach, then run  roost init  there.",
			}
		},
	}
}
