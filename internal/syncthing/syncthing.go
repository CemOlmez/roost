// Package syncthing talks to the local Syncthing through its REST API on
// 127.0.0.1. roost uses it to keep folders in sync between a laptop and the
// box over Tailscale. Syncthing does the syncing; roost only configures it.
package syncthing

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/cemolmez/roost/internal/host"
)

// Port is Syncthing's sync protocol port.
const Port = 22000

// ConfigDir is where the user's Syncthing keeps config.xml: the older
// ~/.config/syncthing if it exists, else ~/.local/state/syncthing (1.27+).
func ConfigDir(h host.Host) string {
	old := filepath.Join(h.HomeDir(), ".config", "syncthing")
	if h.Exists(filepath.Join(old, "config.xml")) {
		return old
	}
	return filepath.Join(h.HomeDir(), ".local", "state", "syncthing")
}

// ErrNoConfig means Syncthing has never run for this user.
var ErrNoConfig = errors.New("syncthing has no config yet")

// Client is a connection to the local Syncthing.
type Client struct {
	h    host.Host
	base string
	key  string
}

// Open reads the API address and key from config.xml.
func Open(h host.Host) (*Client, error) {
	b, err := h.ReadFile(filepath.Join(ConfigDir(h), "config.xml"))
	if host.IsNotExist(err) {
		return nil, ErrNoConfig
	}
	if err != nil {
		return nil, err
	}
	var cfg struct {
		GUI struct {
			TLS     bool   `xml:"tls,attr"`
			Address string `xml:"address"`
			APIKey  string `xml:"apikey"`
		} `xml:"gui"`
	}
	if err := xml.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse syncthing config: %w", err)
	}
	if cfg.GUI.APIKey == "" || cfg.GUI.Address == "" {
		return nil, errors.New("syncthing config has no API address or key")
	}
	if cfg.GUI.TLS {
		return nil, errors.New("syncthing's GUI uses HTTPS; roost needs it on plain http://127.0.0.1")
	}
	return &Client{h: h, base: "http://" + cfg.GUI.Address, key: cfg.GUI.APIKey}, nil
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	b, err := c.h.HTTP(ctx, method, c.base+path, map[string]string{"X-API-Key": c.key}, body)
	if err != nil {
		return fmt.Errorf("syncthing: %w", err)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return fmt.Errorf("syncthing %s: %w", path, err)
		}
	}
	return nil
}

// MyID returns this device's Syncthing ID.
func (c *Client) MyID(ctx context.Context) (string, error) {
	var st struct {
		MyID string `json:"myID"`
	}
	err := c.do(ctx, "GET", "/rest/system/status", nil, &st)
	return st.MyID, err
}

// Options is the subset of Syncthing's global options roost manages.
type Options struct {
	ListenAddresses       []string `json:"listenAddresses"`
	GlobalAnnounceEnabled bool     `json:"globalAnnounceEnabled"`
	LocalAnnounceEnabled  bool     `json:"localAnnounceEnabled"`
	RelaysEnabled         bool     `json:"relaysEnabled"`
	NATEnabled            bool     `json:"natEnabled"`
	URAccepted            int      `json:"urAccepted"`
}

// PrivateOptions keeps Syncthing on the tailnet: it listens only on this
// machine's Tailscale IP and never announces itself, uses relays, opens
// router ports or sends usage reports.
func PrivateOptions(tailscaleIP string) Options {
	return Options{
		ListenAddresses: []string{fmt.Sprintf("tcp://%s:%d", tailscaleIP, Port)},
		URAccepted:      -1,
	}
}

// GetOptions returns the current global options.
func (c *Client) GetOptions(ctx context.Context) (Options, error) {
	var o Options
	err := c.do(ctx, "GET", "/rest/config/options", nil, &o)
	return o, err
}

// SetOptions changes the global options roost manages (others are kept).
func (c *Client) SetOptions(ctx context.Context, o Options) error {
	return c.do(ctx, "PATCH", "/rest/config/options", o, nil)
}

// Device is a peer.
type Device struct {
	DeviceID  string   `json:"deviceID"`
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

// PutDevice adds or replaces a peer.
func (c *Client) PutDevice(ctx context.Context, d Device) error {
	return c.do(ctx, "PUT", "/rest/config/devices/"+url.PathEscape(d.DeviceID), d, nil)
}

// SetDevicePaused pauses or resumes all syncing with a device (it then
// disconnects, as if it were off).
func (c *Client) SetDevicePaused(ctx context.Context, deviceID string, paused bool) error {
	return c.do(ctx, "PATCH", "/rest/config/devices/"+url.PathEscape(deviceID), map[string]bool{"paused": paused}, nil)
}

// Devices returns the configured devices (this one included).
func (c *Client) Devices(ctx context.Context) ([]Device, error) {
	var ds []Device
	err := c.do(ctx, "GET", "/rest/config/devices", nil, &ds)
	return ds, err
}

// DeviceIDByName returns the ID of the device with this name, or "".
func (c *Client) DeviceIDByName(ctx context.Context, name string) (string, error) {
	ds, err := c.Devices(ctx)
	if err != nil {
		return "", err
	}
	for _, d := range ds {
		if d.Name == name {
			return d.DeviceID, nil
		}
	}
	return "", nil
}

// FolderDevice is a device a folder is shared with.
type FolderDevice struct {
	DeviceID string `json:"deviceID"`
}

// Versioning keeps replaced and deleted files.
type Versioning struct {
	Type   string            `json:"type"`
	Params map[string]string `json:"params"`
}

// Folder is a synced folder.
type Folder struct {
	ID               string         `json:"id"`
	Label            string         `json:"label"`
	Path             string         `json:"path"`
	Type             string         `json:"type"`
	Paused           bool           `json:"paused"`
	MaxConflicts     int            `json:"maxConflicts"`
	FSWatcherEnabled bool           `json:"fsWatcherEnabled"`
	Versioning       Versioning     `json:"versioning"`
	Devices          []FolderDevice `json:"devices"`
}

// KeepDays is how long replaced and deleted files stay in .stversions.
const KeepDays = 30

// SafeFolder is a two-way folder that never loses data: it starts paused,
// keeps every conflict copy, and keeps replaced/deleted files for KeepDays.
func SafeFolder(id, label, path string, devices ...string) Folder {
	f := Folder{
		ID: id, Label: label, Path: path, Type: "sendreceive",
		Paused: true, MaxConflicts: -1, FSWatcherEnabled: true,
		Versioning: Versioning{Type: "staggered", Params: map[string]string{
			"maxAge":        fmt.Sprint(KeepDays * 24 * 60 * 60),
			"cleanInterval": "3600",
		}},
	}
	for _, d := range devices {
		f.Devices = append(f.Devices, FolderDevice{DeviceID: d})
	}
	return f
}

// Folders returns the configured folders.
func (c *Client) Folders(ctx context.Context) ([]Folder, error) {
	var fs []Folder
	err := c.do(ctx, "GET", "/rest/config/folders", nil, &fs)
	return fs, err
}

// PutFolder adds or replaces a folder.
func (c *Client) PutFolder(ctx context.Context, f Folder) error {
	return c.do(ctx, "PUT", "/rest/config/folders/"+url.PathEscape(f.ID), f, nil)
}

// SetFolderDevices changes only the devices a folder is shared with; its
// other settings (paused, versioning, ...) stay as they are.
func (c *Client) SetFolderDevices(ctx context.Context, id string, devices []FolderDevice) error {
	return c.do(ctx, "PATCH", "/rest/config/folders/"+url.PathEscape(id), map[string][]FolderDevice{"devices": devices}, nil)
}

// SetPaused pauses or resumes a folder.
func (c *Client) SetPaused(ctx context.Context, id string, paused bool) error {
	return c.do(ctx, "PATCH", "/rest/config/folders/"+url.PathEscape(id), map[string]bool{"paused": paused}, nil)
}

// RemoveFolder stops syncing a folder. Its files stay where they are.
func (c *Client) RemoveFolder(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/rest/config/folders/"+url.PathEscape(id), nil, nil)
}

// Scan makes Syncthing look for changes in a folder now, instead of waiting
// for its file watcher (up to ~10 s) or the hourly rescan.
func (c *Client) Scan(ctx context.Context, folder string) error {
	return c.do(ctx, "POST", "/rest/db/scan?"+url.Values{"folder": {folder}}.Encode(), nil, nil)
}

// Connected reports whether the peer is connected right now.
func (c *Client) Connected(ctx context.Context, deviceID string) (bool, error) {
	var st struct {
		Connections map[string]struct {
			Connected bool `json:"connected"`
		} `json:"connections"`
	}
	if err := c.do(ctx, "GET", "/rest/system/connections", nil, &st); err != nil {
		return false, err
	}
	return st.Connections[deviceID].Connected, nil
}

// Completion is how far a peer is from having everything in a folder.
type Completion struct {
	Completion  float64 `json:"completion"`
	NeedItems   int     `json:"needItems"`
	NeedBytes   int64   `json:"needBytes"`
	NeedDeletes int     `json:"needDeletes"`
	RemoteState string  `json:"remoteState"` // valid, notSharing, paused, unknown
}

// Done reports whether the peer has everything.
func (c Completion) Done() bool { return c.NeedItems == 0 && c.NeedDeletes == 0 }

// PeerCompletion returns what the peer still needs from this side.
func (c *Client) PeerCompletion(ctx context.Context, folder, deviceID string) (Completion, error) {
	var cp Completion
	q := url.Values{"folder": {folder}, "device": {deviceID}}
	err := c.do(ctx, "GET", "/rest/db/completion?"+q.Encode(), nil, &cp)
	return cp, err
}

// FolderStatus is this side's view of a folder.
type FolderStatus struct {
	State       string `json:"state"` // idle, scanning, syncing, error, ...
	NeedFiles   int    `json:"needFiles"`
	NeedBytes   int64  `json:"needBytes"`
	GlobalBytes int64  `json:"globalBytes"`
	Errors      int    `json:"errors"`
	PullErrs    int    `json:"pullErrors"`
}

// Status returns this side's state for a folder.
func (c *Client) Status(ctx context.Context, folder string) (FolderStatus, error) {
	var st FolderStatus
	err := c.do(ctx, "GET", "/rest/db/status?"+url.Values{"folder": {folder}}.Encode(), nil, &st)
	return st, err
}

// FolderID turns a home-relative path into a stable folder ID shared by both
// machines: "projects" → "roost-projects", ".claude/projects" →
// "roost-claude-projects".
func FolderID(rel string) string {
	var b strings.Builder
	b.WriteString("roost")
	dash := true
	for _, r := range strings.ToLower(rel) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	return b.String()
}

// Ignores are never synced: they're always rebuilt on each machine, and
// syncing them is slow and breaks native modules. Deliberately short: names
// like build/ or dist/ sometimes hold real source, so they are synced.
var Ignores = []string{
	"// Written by roost. Never synced: rebuilt on each machine. Edit freely.",
	"node_modules", ".next", ".nuxt", ".venv", "__pycache__",
	".turbo", ".parcel-cache", ".pytest_cache", ".mypy_cache",
	"(?d).DS_Store", "(?d)Thumbs.db",
}
