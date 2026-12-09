// Package config loads and saves roost's per-machine settings
// (~/.config/roost/config.toml).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/cemolmez/roost/internal/host"
)

// Role is what a machine is for.
type Role string

const (
	// RoleBox runs your work 24/7 (home PC, VPS, Pi). Phones and laptops connect to it.
	RoleBox Role = "box"
	// RoleClient is a laptop you connect from.
	RoleClient Role = "client"
	// RoleWaker is a small always-on device at home (a Raspberry Pi) that
	// wakes the box with Wake-on-LAN.
	RoleWaker Role = "waker"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool { return r == RoleBox || r == RoleClient || r == RoleWaker }

// Config is the per-machine configuration.
type Config struct {
	// Role of this machine.
	Role Role `toml:"role"`
	// Name of this machine on the tailnet (e.g. "devbox").
	Name string `toml:"name"`
	// Box is the tailnet name of the box a client connects to (or a waker wakes).
	Box string `toml:"box,omitempty"`
	// Waker is the tailnet name of the device that wakes the box (client).
	Waker string `toml:"waker,omitempty"`
	// BoxMAC is the box's wired network card address, for Wake-on-LAN (waker).
	BoxMAC string `toml:"box_mac,omitempty"`
	// Relay makes a waker keep a copy of the box's synced folders, so changes
	// pass through it while the laptop and the box are never on together.
	Relay bool `toml:"relay,omitempty"`
	// LoginServer is your own Tailscale-compatible coordination server
	// (Headscale), e.g. https://hs.example.com. Empty = Tailscale's.
	LoginServer string `toml:"login_server,omitempty"`
	// RCDir is where Claude Remote Control starts new sessions (box only).
	RCDir string `toml:"rc_dir,omitempty"`
	// Sync lists folders, relative to home, a client keeps in sync with its
	// box ("projects", ".claude/projects"), or a relay waker keeps a copy of.
	// nil = not chosen yet; empty = chose none.
	Sync []string `toml:"sync"`
	// SyncSkip lists subfolders of synced folders to leave out, relative to
	// home ("JokerSoftWorkSpace/archive").
	SyncSkip []string `toml:"sync_skip,omitempty"`
}

// DefaultBoxName is the suggested tailnet name for a box.
const DefaultBoxName = "devbox"

var nameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// macRe is a MAC address in lowercase colon form.
var macRe = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)

// NormalizeMAC turns "EC-8E-77-41-5E-24" into "ec:8e:77:41:5e:24". It
// returns "" if s isn't a MAC address.
func NormalizeMAC(s string) string {
	m := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "-", ":"))
	if !macRe.MatchString(m) {
		return ""
	}
	return m
}

// SyncRoot returns the synced folder that contains rel (not rel itself), or "".
func SyncRoot(sync []string, rel string) string {
	for _, s := range sync {
		if strings.HasPrefix(rel, s+"/") {
			return s
		}
	}
	return ""
}

// DefaultWakerName is the suggested tailnet name for a waker.
const DefaultWakerName = "pi"

// syncNameRe keeps sync folder names safe to pass in a command line.
var syncNameRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// Validate checks the config for a complete, usable setup.
func (c Config) Validate() error {
	if !c.Role.Valid() {
		return fmt.Errorf("role must be %q, %q or %q, got %q", RoleBox, RoleClient, RoleWaker, c.Role)
	}
	if !nameRe.MatchString(c.Name) {
		return fmt.Errorf("name %q must be lowercase letters, digits and dashes (a valid hostname)", c.Name)
	}
	if c.Box != "" && !nameRe.MatchString(c.Box) {
		return fmt.Errorf("box %q must be a valid hostname", c.Box)
	}
	if c.Waker != "" && !nameRe.MatchString(c.Waker) {
		return fmt.Errorf("waker %q must be a valid hostname", c.Waker)
	}
	if c.LoginServer != "" {
		u, err := url.Parse(c.LoginServer)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return fmt.Errorf("login_server %q must be an https:// URL like https://hs.example.com", c.LoginServer)
		}
	}
	if c.BoxMAC != "" && !macRe.MatchString(c.BoxMAC) {
		return fmt.Errorf("box_mac %q must look like aa:bb:cc:dd:ee:ff", c.BoxMAC)
	}
	if c.RCDir != "" {
		if err := SafePath(c.RCDir); err != nil {
			return fmt.Errorf("rc_dir: %w", err)
		}
	}
	for _, s := range c.Sync {
		if err := SyncPath(s); err != nil {
			return fmt.Errorf("sync: %w", err)
		}
	}
	for _, s := range c.SyncSkip {
		if err := SyncPath(s); err != nil {
			return fmt.Errorf("sync_skip: %w", err)
		}
		if SyncRoot(c.Sync, s) == "" {
			return fmt.Errorf("sync_skip: %q isn't inside a synced folder", s)
		}
	}
	return nil
}

// ClaudeHistory is the folder holding Claude Code's chat history. It is the
// one hidden folder roost syncs; its parent holds login credentials.
const ClaudeHistory = ".claude/projects"

// SyncPath checks a folder to sync: a clean path inside home, not home
// itself, and not a hidden folder (those hold keys, logins and app state),
// except Claude's chat history.
func SyncPath(rel string) error {
	if rel == ClaudeHistory {
		return nil
	}
	clean := filepath.Clean(rel)
	switch {
	case rel == "" || clean != rel || clean == "." || filepath.IsAbs(rel) || clean == ".." || strings.HasPrefix(clean, "../"):
		return fmt.Errorf("%q must be a folder inside your home, like projects", rel)
	case strings.HasPrefix(clean, "."):
		return fmt.Errorf("%q is a hidden folder; roost doesn't sync those (keys, logins and app settings live there)", rel)
	case !syncNameRe.MatchString(rel):
		return fmt.Errorf("%q has spaces or special characters; roost syncs folders named with letters, digits, . _ - and /", rel)
	}
	return nil
}

// SafePath checks that p is an absolute, clean path without characters that
// would need escaping in a systemd unit or a shell command line.
func SafePath(p string) error {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return fmt.Errorf("%q must be an absolute path like /home/you/projects", p)
	}
	if strings.ContainsAny(p, " \t\n\r\"'\\%$`;&|<>*?") {
		return fmt.Errorf("%q contains spaces or special characters roost can't safely use", p)
	}
	return nil
}

// Dir returns roost's config directory.
func Dir(h host.Host) string {
	if x := h.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "roost")
	}
	return filepath.Join(h.HomeDir(), ".config", "roost")
}

// Path returns the config file path.
func Path(h host.Host) string { return filepath.Join(Dir(h), "config.toml") }

// ErrNotFound means roost has not been set up on this machine yet.
var ErrNotFound = errors.New("roost is not set up on this machine yet (run: roost init)")

// Load reads the config file. It returns ErrNotFound if there is none.
func Load(h host.Host) (Config, error) {
	var c Config
	b, err := h.ReadFile(Path(h))
	if host.IsNotExist(err) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("read config: %w", err)
	}
	if _, err := toml.Decode(string(b), &c); err != nil {
		return c, fmt.Errorf("parse %s: %w", Path(h), err)
	}
	if err := c.Validate(); err != nil {
		return c, fmt.Errorf("%s: %w (fix the file or run: roost init)", Path(h), err)
	}
	return c, nil
}

// Save writes the config file.
func Save(h host.Host, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("# roost config — edit freely, then run: roost init\n")
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := h.WriteFile(Path(h), buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}
