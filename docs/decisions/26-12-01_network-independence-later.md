# Tailscale now; Roost's own network later

**Date:** 2026-12-01 · **Status:** accepted (direction) · **Related:** [26-11-13_no-roost-server.md](26-11-13_no-roost-server.md)

## Context

Roost depends on Tailscale for its private network (SSH, sync, reaching the Pi). The author wants Roost eventually to stand on its own, running its network and security itself, possibly with a Roost phone app. He also wants users to be able to choose: Tailscale, or Roost's own.

## Decision

- **Now:** Tailscale (the company's free coordination servers) stays the default. Third-party apps are fine for now: Tailscale, Termius, the Claude app.
- **Next, small:** an option to point the Tailscale apps at **your own coordination server** (Headscale): `roost init --login-server https://…`. Users get independence from Tailscale the company without any new Roost app.
- **Later, a deliberate project of its own:** Roost-run networking and a Roost phone app. That reverses "no Roost server", so it needs a new decision record covering: who runs the servers, key custody, relay bandwidth costs, App Store / Play Store VPN apps, and the security responsibility.
- **A Roost phone *control panel*** (wake, sleep, status, sync) is separate from networking. It can come earlier as a web app served over the tailnet.

## Consequences

- Network code stays behind Tailscale's CLI (`internal/tailscale`, `steps/network.go`), so swapping the network layer later touches one area.
- Nothing in Roost should assume the coordination server is Tailscale's (use `login_server` when set).
