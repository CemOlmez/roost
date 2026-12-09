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

> **Status: v0.2, early.** It's tested in code and on its author's laptop, and the first full run on real home hardware (PC + Pi) is happening now. If something breaks on your machine, please [open an issue](https://github.com/CemOlmez/roost/issues) with `roost doctor --json`.

---

## What it is

Roost is a **small program (one file, written in Go) that you install on your own machines**. It is not a cloud service: there's no Roost account and no Roost server, and your code never passes through anything we run.

**The problem it solves:** your Claude sessions and terminals live on your laptop, so they stop when you close the lid. Turning a home PC into an always-on machine you can reach from anywhere takes about 20 fiddly steps across Linux, Windows, the BIOS and your network. Roost does them for you, checks them, and proves they work.

```
                         your private network (Tailscale)
 📱 Phone ── Claude app ───────────┐
 📱 Phone ── Termius ──────────────┤
 💻 Laptop ── roost attach / sync ─┼──────────►  🖥️ BOX "devbox" (home PC, VPS…)
                                   │              • Claude Remote Control, 24/7
 🍓 Pi "pi" (optional, always on) ─┘              • your terminals (tmux)
      └── wakes the box when needed               • back by itself after reboots and power cuts
```

| Role | What it is | What `roost init` sets up |
|---|---|---|
| **box** | The machine that runs your work 24/7 | Tailscale + SSH, Claude Code, Remote Control as a background service with a **navigator** that opens your projects, Syncthing; on Windows: WSL starts at logon, no sleep, Fast Startup off, wake-on-LAN |
| **client** | Your laptop | Tailscale + SSH, Claude Code, `roost attach` into the box's terminal, **two-way folder sync** with the box, auto-wake through the Pi |
| **waker** | A small always-on device at home, e.g. a Raspberry Pi (optional) | Tailscale + SSH, the Wake-on-LAN tool, the box's network card address, so `roost wake` turns the box on from anywhere |

## How it works

1. **The box does the work.** Claude Code's Remote Control runs on it all the time, so the Claude app on your phone can start and continue sessions there. A **navigator** session takes requests like *"open JokerSoftWorkSpace and continue my last chat"* and starts Claude *inside* that project folder.
2. **Your laptop stays a full workstation.** You keep working on it as usual. Roost keeps the folders you choose **the same on the laptop and the box** (both ways, nothing ever lost), so wherever you continue, your latest work is there.
3. **The Pi keeps the box reachable without keeping it on.** The PC can sleep. The Pi wakes it when your phone asks (`roost wake`), or when the laptop has changes waiting for it.
4. **Everything is checked and proven.** `roost doctor` checks every piece, and `roost test reboot | power-cut | wake` takes the box down and watches it come back by itself.

## The tools Roost uses, and why

Roost doesn't reinvent anything. It installs proven tools and wires them together.

| Tool | What it does here | Why this one |
|---|---|---|
| **[Claude Code](https://claude.com/claude-code) + Remote Control** | Claude runs on the box; the Claude app on your phone drives it | it's how you already work; Remote Control connects outward, so nothing is opened to the internet |
| **[Tailscale](https://tailscale.com)** | a private network between your laptop, box, Pi and phone, wherever they are; SSH logins without passwords or keys | free for personal use, works behind home routers (no port forwarding), encrypted (WireGuard). You can use your own server instead ([below](#your-own-network-server-optional)) |
| **[Syncthing](https://syncthing.net)** | keeps your chosen folders identical on the laptop and the box | open source, peer to peer (no cloud in between), keeps conflicting edits side by side instead of losing one |
| **tmux** | terminals and Claude sessions that keep running when you disconnect | the standard for this; `roost attach` lands you back in the same terminal |
| **systemd** | starts Remote Control and sync on boot, restarts them if they crash | built into Ubuntu |
| **wakeonlan** (on the Pi) | sends the "turn on" signal to the PC | Wake-on-LAN only works inside the home network, hence the Pi |
| **WSL** (Windows only) | real Ubuntu inside Windows, so a gaming PC stays a gaming PC | no dual boot; Roost keeps it running in the background |

## What you need

**Accounts:** a **Claude subscription** (Pro, Max, Team or Enterprise; Remote Control doesn't work with an API key) and a free **Tailscale** account. Roost gives you the sign-up links when it gets there.

**Phone:** the **Claude**, **Tailscale** and (optional) **Termius** apps. Roost shows the download links and checks the phone joined.

**Box:** a Windows 10 (2004+) / 11 PC (Roost installs WSL and Ubuntu if missing), or any Ubuntu/Debian machine or VPS. For a home PC, an **Ethernet cable**.

**Optional Pi:** any Raspberry Pi, SD card, power supply and Ethernet cable, on the same router as the PC.

**Use the same Linux username on every machine** (for example `cem`). It keeps folder paths identical, which sync, `roost attach` and resuming Claude chats rely on.

Things only you can do, and Roost walks you through each: signing in to accounts, your passwords, one Windows admin prompt, Windows auto-login (needs your Windows password; if you only use a PIN, turn off *"only allow Windows Hello sign-in"* in Settings → Accounts → Sign-in options), and two BIOS settings.

## Setup, in order

**Do the box first, then the Pi, then the laptop.** The laptop's sync and checks need the box to exist. You *can* prepare the laptop earlier: it installs everything and remembers your folder choice, and sync starts when you run `roost init` again once the box is ready.

| # | Machine | Command | Time |
|---|---|---|---|
| 1 | **Box** (home PC) | PowerShell: `irm …/install.ps1 \| iex` → **box** → `devbox` | ~40 min, mostly installs and one restart |
| 2 | **Pi** (optional) | `curl … \| sh` → **waker** → `pi` | ~20 min |
| 3 | **Laptop** | `curl … \| sh` (in WSL/Ubuntu) → **client** → `laptop` | ~10 min, plus the first sync |
| 4 | **Prove it** | on the laptop: `roost test reboot`, `power-cut`, `wake` | ~20 min |

### 1. The box

On a Windows PC, open **PowerShell** (Start → type "PowerShell") and run:

```powershell
irm https://raw.githubusercontent.com/CemOlmez/roost/main/install.ps1 | iex
```

It checks Windows (version, CPU virtualization, Ethernet), then:
- **No WSL yet?** It installs it (one admin prompt), restarts Windows when you say so, and opens again by itself after you log back in.
- **No Linux yet?** It installs Ubuntu, which asks you to create a username and password. **Use the same username on every machine.**
- **More than one Linux?** You pick which one becomes Roost's; the others aren't touched.
- Then it installs Roost inside that Linux and starts `roost init`. If a step needs WSL restarted, it does that and carries on.

On a Linux PC or VPS, run the `curl … | sh` command from the top instead.

Choose **box** and accept the name `devbox`. Roost goes down its checklist and asks before each fix:

```
  ✓ WSL runs systemd (needed for background services)
  ✓ Base packages installed: tmux, git, curl, syncthing
  ✗ Tailscale connected as "devbox" with Tailscale SSH on
      Tailscale SSH is off
  Fix this now? [Y/n]
  ...
  ! BIOS: PC powers on after a power cut, wake-on-LAN enabled  [your action]
      Motherboard: ASUS PRIME B650-PLUS. Reboot and press Del or F2 ...
```

**What to expect along the way:**
- Press **Enter** to accept each fix. When it needs `sudo`, type your **Ubuntu password**.
- **Tailscale** and **Claude** each print a sign-in link. Open it, sign in (or create the account there), and Roost carries on by itself.
- For things only you can do (phone apps, Windows auto-login), it shows steps with direct links, then **waits**: do it, press **Enter**, and it checks and moves on. Type `s` to skip one for now.
- **"Trust this folder?"** for Remote Control: answer **Y**.
- Click **Yes** on the Windows admin (UAC) prompt.
- **BIOS:** "Done this already?". Answer **N** if not; `roost test power-cut` proves it later.

It ends with **All set**, after a live check that Remote Control is really connected. On your phone: Claude app → **Code** → **devbox**.

### 2. The Pi (optional, recommended)

The PC can then sleep when you're not using it. Wake-on-LAN only works inside your home network, so a small device there sends it for you.
1. Write **Raspberry Pi OS Lite (64-bit)** to an SD card with [Raspberry Pi Imager](https://www.raspberrypi.com/software/). Ubuntu Server works too. In its settings: hostname `pi`, **the same username as your other machines**, SSH on.
2. Plug the Pi into **the same router as the PC, by cable**, and power it on.
3. From your laptop: `ssh <you>@pi.local`, run the `curl … | sh` command, and choose **waker** → `pi` → box `devbox`. With the PC on, Roost fetches its network card address by itself.
4. Optional, if the laptop and PC are often not on at the same time: `roost init --relay` on the Pi. It then keeps a copy of your synced folders and passes changes on (see [Keep your laptop and box in sync](#keep-your-laptop-and-box-in-sync)). Afterwards, run `roost init` once more on the laptop.

### 3. The laptop

In your laptop's Ubuntu (your existing WSL is used as it is; nothing is rebuilt), run the `curl … | sh` command and choose **client** → `laptop` → box `devbox`. Besides Tailscale and Claude, it sets up **sync**:
- It lists your home folders with sizes. Pick your work folders. Leave out big old folders (an `archive/`, a reference library) when it offers, and say yes to Claude chat history.
- It explains the first sync (a merge, nothing deleted) and starts after you confirm.
- **Waker?** → `pi`. It then wakes the box whenever your changes are waiting for it.
- It finishes with live checks: it pings the box, logs in over SSH, and confirms every check on the box passes.

The first sync runs in the background (tens of GB can take an hour). Keep the laptop open until `roost sync status` says **in sync**.

*VS Code (untested):* Roost puts Tailscale inside WSL, but VS Code's Remote-SSH runs on Windows. So also install [Tailscale for Windows](https://tailscale.com/download/windows) on the laptop with the same account, then Remote-SSH to `<you>@devbox`.

### 4. Prove it works

From the laptop:

```bash
roost test reboot      # restarts the box and watches it come back by itself
roost test power-cut   # you pull the plug; roost watches the PC power on and return
roost test wake        # puts the box to sleep and wakes it through the Pi
```

Each test follows every stage (offline, back on the network, Windows logged in, WSL running, Remote Control connected) with timings. If a stage fails, it names the likely setting. Passing the power-cut test also marks the BIOS step as done.

## Every day

- **On the laptop:** work as usual. Your saves reach the box within seconds; if it's asleep, the Pi wakes it.
- **Leaving:** `roost done` → *"✓ Safe to close."*
- **On the phone:** Tailscale on. If the box sleeps: Termius → `pi` → `roost wake` (about a minute). Then Claude app → Code → **devbox** → tell the navigator which project, and open the session it starts. For a terminal: Termius → `devbox` → `roost attach`.
- **Back on the laptop:** everything from the phone has synced back, and `claude --resume` shows those chats.
- **Done for the day:** Termius → `devbox` → `roost sleep`.

## Keep your laptop and box in sync

Work on either machine. On the laptop, `roost init` lists your home folders with their sizes. Installed-tool folders like `go/` and `Android/` are marked as not recommended, and loose files directly in your home folder are flagged, because only folders sync. You choose which folders to keep the same on both machines. If they contain big subfolders (an old `archive/`, a 27 GB reference library), you can leave those out. It also asks whether to include your Claude chat history, so `claude --resume` works anywhere. [Syncthing](https://syncthing.net) then keeps everything in sync directly over your private network. When one machine is off, its changes wait and sync as soon as it's back.

**With a waker (a Pi), the box doesn't have to be awake first.** When you work on the laptop while the box sleeps, the laptop asks the Pi to wake it (checking once a minute, at most every 10 minutes), and your changes go straight to it. **Before closing the laptop, run `roost done`.** It picks up your latest changes, wakes the box if needed, waits until everything has arrived, and says *"Safe to close"*. Or it tells you exactly what's still only on the laptop.

**With the Pi as a relay, the two never have to be on together.** Run `roost init --relay` on the Pi (with the PC on). It shows how big your synced folders are next to the Pi's free space, asks which to keep (all, by default), and the PC then copies them over; the first copy takes hours, `roost sync status` on the Pi shows the progress. Then run `roost init` on the laptop, which adds the Pi as a second sync partner. From then on, your changes go to whichever is on: close the laptop while the PC is off, and the PC picks them up from the Pi when it's back. `roost done` says *"Safe to close"* as soon as the Pi has everything, and auto-wake doesn't wake the PC for changes the Pi already holds. The Pi needs room for everything you sync (Roost refuses to use more than 90% of its free space).

**Nothing is lost:**
- **The first sync is a merge.** A file on only one side is copied to the other. A file that differs keeps both versions: the newer edit, plus the other as `name.sync-conflict-<date>.ext`. You see the sizes on both machines and confirm before it starts.
- **From then on**, anything sync replaces or deletes stays in that folder's `.stversions/` for 30 days.
- **Never synced:** rebuildable folders (`node_modules`, `.next`, `.venv`, `__pycache__` and similar; edit `.stignore` in the folder to change that) and hidden folders such as `~/.ssh`.

**Big, old folders (archives, datasets):** don't sync them live. Leave them out when `roost init` offers, and keep a compressed copy in a synced folder instead. Text-heavy data (JSON, SQL, logs) shrinks a lot; a 36 GB archive of mostly JSON compressed to about a quarter. For example:
```bash
mkdir -p ~/archives && tar -C ~/JokerSoftWorkSpace -cf - archive | pigz > ~/archives/archive-$(date +%F).tar.gz
pigz -t ~/archives/archive-*.tar.gz     # verify before you ever delete the original
```
A built-in, encrypted version of this (the vault, to the Pi's SSD or a cloud bucket) is on the roadmap.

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
| `roost init --relay` | On the waker: also keep a copy of the synced folders and pass changes between laptop and box |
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
| Pi (waker, `--relay` only) | installs tmux, git, curl, Syncthing (apt); `loginctl enable-linger`; Syncthing as your user service (tailnet only, as above); a copy of each synced folder in your home folder, with `.stversions/` | `roost sync off`, `systemctl --user disable --now syncthing`, `sudo loginctl disable-linger $USER`, then delete the folders if you don't want the copy |
| Laptop and box (with a relay waker) | the waker is added as a device to the synced folders | `roost sync off` on the waker; on the others, remove the device in Syncthing's GUI or leave it (it's just offline) |
| Ubuntu (box) | navigator folder `~/.local/share/roost/navigator/CLAUDE.md`; Remote Control starts there (was: your home folder). `roost open` adds hidden windows to the `roost-rc` tmux server | delete the folder (and set `rc_dir`); `roost rc attach` to see or close windows |
| Roost | `~/.config/roost/` | delete it |

## Roadmap

| Version | Adds |
|---|---|
| **0.1** | Box + client setup, `doctor`, always-on Remote Control, Windows always-on |
| **0.2** | Windows installer (`install.ps1`), guided sign-ins, live checks and `roost test`, **two-way laptop ↔ box sync** with auto-wake and `roost done`, the **navigator** + `roost open`, `roost wake` / `sleep` through a Raspberry Pi, your own Headscale server |
| next | `roost tools` (same software on both machines), shared settings, a compressed encrypted **vault** for cold folders and off-site backup (Pi SSD or cloud), Linux-PC power support, a phone control panel |

The full vision and scenarios are in [docs/DESIGN.md](docs/DESIGN.md), and how the code works is in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Contributing

Bug reports from real setups are the most valuable thing right now. Include `roost doctor --json` output. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
