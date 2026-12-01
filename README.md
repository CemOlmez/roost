# Roost

[![CI](https://github.com/CemOlmez/roost/actions/workflows/ci.yml/badge.svg)](https://github.com/CemOlmez/roost/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/CemOlmez/roost)](https://github.com/CemOlmez/roost/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Close your laptop and keep coding from your phone.**

Roost turns a machine you already own (a Windows gaming PC with WSL, a VPS, a Raspberry Pi) into an **always-on Linux dev box**. You reach it from your phone with Claude Code Remote Control, and from your laptop with SSH or VS Code. It comes back by itself after reboots and power cuts.

**Windows** (PowerShell, no admin needed): installs WSL and Ubuntu if you don't have them, then roost:

```powershell
irm https://raw.githubusercontent.com/CemOlmez/roost/main/install.ps1 | iex
```

**Linux** (Ubuntu/Debian, a VPS, a Raspberry Pi, or inside an existing WSL):

```bash
curl -fsSL https://raw.githubusercontent.com/CemOlmez/roost/main/install.sh | sh
```

One command installs it, `roost init` sets the machine up, and `roost doctor` checks it any time.

> **Status: v0.1, early.** Setting up a box and a client works. Syncing between machines, an encrypted off-site vault and waking the PC from your phone are on the [roadmap](#roadmap). If something breaks on your machine, please [open an issue](https://github.com/CemOlmez/roost/issues).

---

## What it is

Roost is a **small program (one file, written in Go) that you install on your own machines**. It is not a cloud service: there's no Roost account and no Roost server, and your code never passes through anything we run.

It sets up and keeps healthy the tools that make an always-on dev box work: **Tailscale** (private network), **tmux** (terminals that survive disconnects), **Claude Code Remote Control** (your phone drives the terminal), **systemd** (starts everything on boot), and on Windows the power, startup and wake-on-LAN settings.

```
 📱 Phone ── Claude app (Remote Control) ─┐
 📱 Phone ── Termius (SSH) ───────────────┤      private network (Tailscale)
 💻 Laptop ── VS Code / roost attach ─────┴─────────────►  🖥️ BOX  (home PC / VPS / Pi)
                                                            • your code and terminals live here
                                                            • Claude Remote Control runs 24/7
                                                            • back by itself after reboots and power cuts
```

Your work lives on **one machine, the box**. Your laptop and phone are windows into it, so there is nothing to sync: close the laptop and the box keeps going.

| Role | What it is | What `roost init` sets up |
|---|---|---|
| **box** | The machine that runs your work 24/7 | Tailscale + SSH, Claude Code, Remote Control as a background service, and on Windows: WSL starts at logon, no sleep, Fast Startup off, wake-on-LAN |
| **client** | A laptop you connect from | Tailscale + SSH, Claude Code, `roost attach` to jump into the box's terminal, two-way folder sync with the box |
| **waker** | A small always-on device at home, e.g. a Raspberry Pi (optional) | Tailscale + SSH, the Wake-on-LAN tool, the box's network card address, so `roost wake` can turn the box on from anywhere |

## Before you start

Roost installs and configures the software itself, including WSL and Ubuntu on Windows. These things need you, because they involve accounts, passwords or hardware:

**Accounts**
- [ ] **A Claude subscription (Pro, Max, Team or Enterprise).** Remote Control doesn't work with an API key.
- [ ] A free **[Tailscale](https://tailscale.com)** account. Nothing gets exposed to the internet.

**Phone**
- [ ] **Claude** app, signed in.
- [ ] **Tailscale** app, signed in with the same account. `roost doctor` counts setup as complete once a phone is on your tailnet.
- [ ] **Termius** (optional), for running commands yourself.

**The box machine**
- [ ] Linux (Ubuntu/Debian; Raspberry Pi OS 64- or 32-bit), or **Windows 10 (2004+) / 11**. On Windows you don't need WSL yet: `install.ps1` installs it. When Ubuntu asks you to create a username and password, **remember the password: it's the `sudo` password roost asks for.**
- [ ] For a home PC: an **Ethernet cable**. Wake-on-LAN needs it, and it's more reliable anyway.
- [ ] Windows administrator rights (you'll get one UAC prompt).

**The laptop** must be Linux or Windows with WSL (the same setup as above). macOS isn't supported yet.

**Use the same Ubuntu username on the box and the laptop.** `roost attach` logs in to the box with your laptop's username.

`roost init` also asks for two things software can't do, with exact instructions for each:
- **Windows auto-login**, so the PC comes back after a power cut or an update. This needs your real Windows password. If you only sign in with a Windows Hello PIN, first turn off *"For improved security, only allow Windows Hello sign-in"* (Settings → Accounts → Sign-in options).
- **BIOS settings**: power on after a power loss, and wake-on-LAN.

## Setup

**1. On the box.** On a Windows PC, open **PowerShell** (Start → type "PowerShell") and run:

```powershell
irm https://raw.githubusercontent.com/CemOlmez/roost/main/install.ps1 | iex
```

It checks Windows (version, CPU virtualization, Ethernet), then:
- **No WSL yet?** It installs it (one admin prompt), restarts Windows when you say so, and opens again by itself after you log back in.
- **No Linux yet?** It installs Ubuntu, which asks you to create a username and password. **Use the same username on every machine.**
- **More than one Linux?** You pick which one becomes roost's; the others aren't touched.
- Then it installs roost inside that Linux and starts `roost init`. If a step needs WSL restarted, it does that and carries on.

On Linux (a VPS, a Pi, or if you'd rather start inside Ubuntu), run the `curl … | sh` command from the top instead.

Choose **box** and accept the name `devbox`. Roost then goes through its checklist:

```
  ✓ WSL runs systemd (needed for background services)
  ✓ Base packages installed: tmux, git, curl
  ✗ Tailscale connected as "devbox" with Tailscale SSH on
      Tailscale SSH is off
  Fix this now? [Y/n]
  ...
  ! BIOS: PC powers on after a power cut, wake-on-LAN enabled  [your action]
      Motherboard: ASUS PRIME B650-PLUS. Reboot and press Del or F2 ...
```

**What to expect along the way:**
- Roost asks before each fix: press **Enter** for yes.
- When it needs `sudo`, it asks for your **Ubuntu password**.
- It prints a **Tailscale login link**. Open it and sign in (no account yet? That page creates a free one). Roost carries on by itself once you're in.
- It prints a **Claude login link** the same way. No subscription yet? It gives you the link to get one first.
- For anything only you can do (install the phone apps, Windows auto-login), it shows the steps with direct links, then waits: do it, come back, press **Enter**, and Roost checks it and moves on. Type `s` to skip one for now.
- If it stops with **"restart WSL"** and you didn't start from `install.ps1`, open PowerShell, run `wsl --shutdown`, reopen Ubuntu, and run `roost init` again. (`install.ps1` does this for you.)
- On a Windows PC, click **Yes** on the administrator (UAC) prompt.

**After the first run, close Ubuntu and open it again**, so that `roost` and `claude` are on your PATH. If you skipped anything, run `roost init` again any time; it says **All set** when everything is done. It only ever touches what isn't set up yet.

**2. On your laptop:** run the same install command (PowerShell on Windows, `curl … | sh` on Linux) and choose **client**. Then:

```bash
roost attach      # your persistent terminal, on the box
```

*VS Code (untested in v0.1):* Roost puts Tailscale inside WSL, but VS Code's Remote-SSH runs on Windows. So also install [Tailscale for Windows](https://tailscale.com/download/windows) on the laptop with the same account, then Remote-SSH to `<your-ubuntu-user>@devbox`.

**3. On your phone:** open the Claude app → **Code**. `devbox` is listed: open it, then type or talk.

**Optional: a Raspberry Pi to turn the box on and off from anywhere.** The PC can then sleep when you're not using it. Wake-on-LAN only works inside your home network, so a small device there sends it for you.
1. Write **Raspberry Pi OS Lite (64-bit)** to an SD card with [Raspberry Pi Imager](https://www.raspberrypi.com/software/). Ubuntu Server works too. In its settings, set hostname `pi`, **the same username as your other machines**, and turn SSH on.
2. Plug the Pi into **the same router as the PC, by cable**, and power it on. The PC must be on Ethernet too.
3. SSH in once from your laptop (`ssh <you>@pi.local`), run the `curl … | sh` install command, and choose **waker**, name `pi`, box `devbox`. With the PC on, Roost fetches its network card address by itself.
4. From the laptop: `roost test wake` puts the PC to sleep and wakes it through the Pi. `roost test wake-from-off` does the same from a full shutdown.
5. **From your phone:** open Termius, connect to `pi`, and run `roost wake`. To put the PC to sleep: connect to `devbox` and run `roost sleep`.

**4. Prove it works.** `roost init` already finishes by testing things live: on the box, that Remote Control is actually connected; on the laptop, that the box answers over Tailscale, that SSH logs in, and that every check on the box passes. Then, from the laptop:

```bash
roost test reboot      # restarts the box and watches it come back by itself
roost test power-cut   # you pull the plug; roost watches the PC power on and return
```

Each test waits for the box to go offline, come back on the network, log in to Windows, start WSL and reconnect Remote Control, and tells you how long it took. If a stage fails, it says which setting is the likely cause. Passing the power-cut test also marks the BIOS step as done. Finally: start something in `roost attach`, close the laptop, and carry on from the phone.

## Keep your laptop and box in sync

Work on either machine. On the laptop, `roost init` lists your home folders with their sizes. Installed-tool folders like `go/` and `Android/` are marked as not recommended, and loose files directly in your home folder are flagged, because only folders sync. You choose which folders to keep the same on both machines. If they contain big subfolders (an old `archive/`, a 27 GB reference library), you can leave those out. It also asks whether to include your Claude chat history, so `claude --resume` works anywhere. [Syncthing](https://syncthing.net) then keeps everything in sync directly over your private network. When one machine is off, its changes wait and sync as soon as it's back.

**With a waker (a Pi), the box doesn't have to be awake first.** When you work on the laptop while the box sleeps, the laptop asks the Pi to wake it (checking once a minute, at most every 10 minutes), and your changes go straight to it. **Before closing the laptop, run `roost done`.** It picks up your latest changes, wakes the box if needed, waits until everything has arrived, and says *"Safe to close"*. Or it tells you exactly what's still only on the laptop.

**Nothing is lost:**
- **The first sync is a merge.** A file on only one side is copied to the other. A file that differs keeps both versions: the newer edit, plus the other as `name.sync-conflict-<date>.ext`. You see the sizes on both machines and confirm before it starts.
- **From then on**, anything sync replaces or deletes stays in that folder's `.stversions/` for 30 days.
- **Never synced:** rebuildable folders (`node_modules`, `.next`, `.venv`, `__pycache__` and similar; edit `.stignore` in the folder to change that) and hidden folders such as `~/.ssh`.

**Good to know:**
- If you edit the *same file* on both machines while they can't see each other, you get a conflict copy. `roost doctor` lists them until you've picked a version and deleted the copy.
- Don't run git commands in the *same repo on both machines at the same moment*. One after the other is fine.
- The laptop syncs while Ubuntu is open on it.
- `roost sync status` shows what's waiting. `roost sync pause` / `resume` / `off` (`off` never deletes files).

## Working in your project folders from the phone

On your laptop you `cd` into a project and run `claude` there, so that project's `CLAUDE.md`, settings and chats apply. Roost gives you the same from the phone. The Remote Control session on the box is a **navigator**: you tell it which project, and it starts a real Claude session *inside that folder*, which shows up in your app.

> **You** (Claude app → Code → devbox → new session): "Open JokerSoftWorkSpace and continue my last chat there."
> **Navigator:** runs `roost open ~/JokerSoftWorkSpace --continue`, then: "Started. Open **JokerSoftWorkSpace** in your session list."

You can also say: *"show my recent chats in nermoWorkSpace"* (then pick one), or *"create ~/projects/recipe-app and start a session there"*. The first time Claude opens a folder, it asks whether you trust it, and the navigator asks *you* before saying yes. It's the same `roost open` command if you prefer a terminal (Termius → devbox): `roost open <folder>` with `--continue`, `--list` or `--resume <id>`.

## Your own network server (optional)

By default your devices meet through Tailscale's free servers (your data still goes device to device). To use **your own** server instead, run [Headscale](https://headscale.net), the open-source replacement, on a small cloud server. Then set up every machine with `roost init --login-server https://your-server` (the same on each). On your phone, the Tailscale app has a setting to use an alternate server. Roost never logs a machine out by itself. To move a machine that's already connected, run `sudo tailscale logout` in a local terminal (not over SSH), then `roost init`.

## Commands

| Command | Does |
|---|---|
| `roost init` | Set up or repair this machine. Flags: `--role`, `--name`, `--box`, `--rc-dir`, `--yes` |
| `roost doctor` | Check everything, change nothing. Exits 1 if anything needs attention; `--json` for scripts |
| `roost status` | This machine, your devices, Remote Control. `--json` available |
| `roost attach` | Your persistent terminal (tmux), over SSH when run on a client |
| `roost rc attach` | See the Remote Control screen (QR code, sessions). Detach: `Ctrl-b d` |
| `roost rc logs` / `start` / `stop` / `restart` | Manage the Remote Control service |
| `roost confirm bios` | Mark the BIOS step done (Roost can't detect BIOS settings; `roost test power-cut` does it for you) |
| `roost test reboot` / `power-cut` | From the laptop: take the box down and prove it comes back by itself |
| `roost wake` | Turn the box on, through your waker (on the waker, or from the laptop; from the phone: Termius → `pi` → `roost wake`) |
| `roost sleep` / `roost sleep --off` | Put the box to sleep (programs stay open) or shut it down |
| `roost test wake` / `wake-from-off` | From the laptop: sleep or shut down the box, wake it through the waker, watch it come back |
| `roost open <folder>` | On the box: start Claude inside that folder with Remote Control (`--continue`, `--list`, `--resume <id>`, `--trust`). The navigator runs this for you |
| `roost done` | Before closing the laptop: wake the box if needed, wait until your latest work is on it, then "Safe to close" |
| `roost sync status` / `pause` / `resume` / `off` | Laptop ↔ box sync: what's waiting, conflicts; `off` stops syncing and keeps every file |
| `roost init --sync projects,documents` | Choose the synced folders without the question (`--sync none` for none) |
| `roost init --waker pi` / `--waker none` | Which device wakes the box when your changes are waiting |
| `roost init --login-server https://…` | Use your own Tailscale-compatible server (Headscale) instead of Tailscale's |

## Update and uninstall

**Update:** re-run the install command. It installs the latest release and re-runs `roost init`, which is safe. `install.ps1` options: `ROOST_DISTRO=<name>` (skip the "which Linux" question), `ROOST_VERSION`, `ROOST_DRY_RUN=1` (check and explain, change nothing); set them first, e.g. `$env:ROOST_DRY_RUN=1`. `install.sh` options: `ROOST_VERSION=v0.1.0` (pin a version), `ROOST_BIN_DIR=…` (install location), `ROOST_NO_INIT=1` (skip `roost init`).

**Uninstall:** undo the rows below that apply to you, then run `rm ~/.local/bin/roost` and `rm -r ~/.config/roost`.

## What Roost changes on your machine

Nothing is hidden, and every change can be undone.

| Where | Change | Undo |
|---|---|---|
| Ubuntu | `~/.local/bin/roost`; may add `export PATH=…/.local/bin` to `~/.bashrc` | delete them |
| Ubuntu | `/etc/wsl.conf` → `[boot] systemd=true` | remove the line |
| Ubuntu | installs tmux, git, curl via apt | `sudo apt remove tmux git curl` |
| Ubuntu | installs Tailscale with its official script (adds Tailscale's apt repository) | `sudo apt remove tailscale` |
| Ubuntu | Tailscale: logged in, `--ssh --hostname=<name>` | `sudo tailscale set --ssh=false`, or `sudo tailscale logout` |
| Ubuntu | installs Claude Code with its official script → `~/.local/bin/claude` | see Claude Code docs |
| Ubuntu (box) | `loginctl enable-linger` | `sudo loginctl disable-linger $USER` |
| Ubuntu (box) | user service `~/.config/systemd/user/roost-rc.service`, running Claude in its own tmux server (socket `roost-rc`) | `systemctl --user disable --now roost-rc`, then delete the file |
| Windows (box) | `%USERPROFILE%\.wslconfig` → `vmIdleTimeout=-1` (backup `.wslconfig.roost-backup` if the file existed) | restore the backup, or delete the line |
| Windows (box) | scheduled task **RoostKeepAlive** (starts WSL in a hidden window at your logon) | delete it in Task Scheduler |
| Windows (box) | `powercfg`: sleep and hibernate on AC → never; hibernate (and Fast Startup) off | `powercfg /change standby-timeout-ac 30`, `powercfg /hibernate on` |
| Windows (box) | Ethernet adapter: wake on magic packet | Device Manager → adapter → Power Management |
| Windows (`install.ps1`, only if missing) | installs WSL and Ubuntu; may set your default WSL distro (asks) | `wsl --unregister Ubuntu` removes Ubuntu **and everything in it**; WSL itself: Settings → Apps |
| Windows (`install.ps1`, only while WSL installs) | a one-time `RunOnce` entry that reopens the installer after the restart; Windows deletes it when it runs | nothing to undo |
| Ubuntu (box) | answers Remote Control's one-time "Trust <folder>?" question, if you say yes; Claude Code remembers it in `~/.claude.json` | remove the folder from `projects` in `~/.claude.json` |
| Ubuntu (laptop) | the first SSH check adds the box's host key to `~/.ssh/known_hosts` | `ssh-keygen -R <box>` |
| Ubuntu (both) | installs Syncthing (apt); runs it as your user service, listening only on your Tailscale IP, with relays, discovery and usage reports off | `roost sync off`, `systemctl --user disable --now syncthing`, `sudo apt remove syncthing` |
| Ubuntu (laptop, with a waker) | user timer `~/.config/systemd/user/roost-autowake.{service,timer}` (runs `roost sync nudge` every minute) | `systemctl --user disable --now roost-autowake.timer`, delete both files |
| Synced folders | `.stignore` (only if the folder had none), `.stfolder/` marker, `.stversions/` (30-day copies of replaced or deleted files) | delete them after `roost sync off` |
| Pi (waker) | installs `wakeonlan` (apt); stores the box's network card address in `~/.config/roost/config.toml` | `sudo apt remove wakeonlan` |
| Ubuntu (box) | navigator folder `~/.local/share/roost/navigator/CLAUDE.md`; Remote Control starts there (was: your home folder). `roost open` adds hidden windows to the `roost-rc` tmux server | delete the folder (and set `rc_dir`); `roost rc attach` to see or close windows |
| Roost | `~/.config/roost/` | delete it |

## Roadmap

| Version | Adds |
|---|---|
| **0.1** | Box + client setup, `doctor`, always-on Remote Control, Windows always-on |
| 0.2 | Windows installer (`install.ps1`), guided sign-ins, live checks and `roost test`, **two-way laptop ↔ box sync**, and `roost wake` / `roost sleep` / `roost test wake` through a Raspberry Pi at home |
| 0.4 | Encrypted off-site vault (restic): `roost restore` your whole workspace on any computer |
| 0.5 | Web dashboard + one-click Windows installer |

The full vision and scenarios are in [docs/DESIGN.md](docs/DESIGN.md), and how the code works is in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Contributing

Bug reports from real setups are the most valuable thing right now. Include `roost doctor --json` output. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
