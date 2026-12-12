// Package vd is a small client for virtdock's API, as a plugin uses it:
// with the token virtdock passes in VIRTDOCK_API_TOKEN.
package vd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	base  string
	token string
	http  *http.Client
}

func New(base, token string) *Client {
	return &Client{base: base, token: token, http: &http.Client{Timeout: 2 * time.Minute}}
}

// Node is the part of virtdock's node summary the plugin uses.
type Node struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Status   string    `json:"status"` // online, connecting, error
	Error    string    `json:"error,omitempty"`
	Since    time.Time `json:"since"`
	Endpoint struct {
		Kind string `json:"kind"` // ssh, local, tcp, mock
	} `json:"endpoint"`
	Info *struct {
		MemoryBytes uint64 `json:"memoryBytes"`
	} `json:"info"`
	Latest *struct {
		CPU      float64 `json:"cpu"`
		Mem      float64 `json:"mem"`
		MemTotal uint64  `json:"memTotal"`
	} `json:"latest"`
	Domains struct {
		Total       int    `json:"total"`
		Running     int    `json:"running"`
		MemAssigned uint64 `json:"memAssigned"`
	} `json:"domains"`
	Capabilities struct {
		Exec bool `json:"exec"`
	} `json:"capabilities"`
}

// Online reports whether virtdock is connected to the node.
func (n Node) Online() bool { return n.Status == "online" }

// MemTotal is the node's memory in bytes.
func (n Node) MemTotal() uint64 {
	if n.Latest != nil && n.Latest.MemTotal > 0 {
		return n.Latest.MemTotal
	}
	if n.Info != nil {
		return n.Info.MemoryBytes
	}
	return 0
}

type Domain struct {
	Name        string `json:"name"`
	UUID        string `json:"uuid"`
	State       string `json:"state"` // running, paused, shutoff, crashed…
	MemoryBytes uint64 `json:"memoryBytes"`
	Autostart   bool   `json:"autostart"`
	Persistent  bool   `json:"persistent"`
}

type Pool struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Path       string `json:"path"`
	Source     string `json:"source,omitempty"`
	Active     bool   `json:"active"`
	Autostart  bool   `json:"autostart"`
	Capacity   uint64 `json:"capacity"`
	Allocation uint64 `json:"allocation"`
	Available  uint64 `json:"available"`
}

type Job struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Title    string    `json:"title"`
	Node     string    `json:"node,omitempty"`
	Status   string    `json:"status"` // running, done, failed
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
	User     string    `json:"user,omitempty"`
}

// Error is an error answer from virtdock.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// IsNotFound reports whether err is a 404 from virtdock.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Requested-With", "virtdock-plugin")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) != nil || e.Error == "" {
			e.Error = resp.Status
		}
		return &Error{Status: resp.StatusCode, Msg: e.Error}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func esc(s string) string { return url.PathEscape(s) }

func (c *Client) Nodes(ctx context.Context) ([]Node, error) {
	var out []Node
	return out, c.do(ctx, http.MethodGet, "/api/nodes", nil, &out)
}

func (c *Client) Domains(ctx context.Context, node string) ([]Domain, error) {
	var out []Domain
	return out, c.do(ctx, http.MethodGet, "/api/nodes/"+esc(node)+"/domains", nil, &out)
}

func (c *Client) Pools(ctx context.Context, node string) ([]Pool, error) {
	var out []Pool
	return out, c.do(ctx, http.MethodGet, "/api/nodes/"+esc(node)+"/pools", nil, &out)
}

func (c *Client) Jobs(ctx context.Context) ([]Job, error) {
	var out []Job
	return out, c.do(ctx, http.MethodGet, "/api/jobs", nil, &out)
}

// Exec runs a shell command on a node as virtdock's SSH user and returns
// its standard output.
func (c *Client) Exec(ctx context.Context, node, cmd string, timeout time.Duration) (string, error) {
	var out struct {
		Output string `json:"output"`
		Error  string `json:"error"`
	}
	err := c.do(ctx, http.MethodPost, "/api/nodes/"+esc(node)+"/exec",
		map[string]any{"command": cmd, "timeoutSeconds": int(timeout.Seconds())}, &out)
	if err != nil {
		return "", err
	}
	if out.Error != "" {
		return out.Output, fmt.Errorf("%s", out.Error)
	}
	return out.Output, nil
}

// MaintenanceNodes returns the nodes the "Updates & maintenance" plugin is
// working on right now. A 404 means that plugin isn't installed: no nodes.
func (c *Client) MaintenanceNodes(ctx context.Context) (map[string]bool, error) {
	var out struct {
		Nodes []struct {
			ID   string `json:"id"`
			Busy bool   `json:"busy"`
		} `json:"nodes"`
	}
	err := c.do(ctx, http.MethodGet, "/api/plugins/maintenance/overview", nil, &out)
	if IsNotFound(err) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	busy := map[string]bool{}
	for _, n := range out.Nodes {
		if n.Busy {
			busy[n.ID] = true
		}
	}
	return busy, nil
}

// Notification is a problem virtdock shows in its bell.
type Notification struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`     // vm-autostart, pool-autostart, vm-crashed, task-failed…
	Severity string `json:"severity"` // error, warning
	Node     string `json:"node,omitempty"`
	Subject  struct {
		Type string `json:"type"` // vm, pool, network, task, node
		Name string `json:"name"`
	} `json:"subject"`
	Title       string    `json:"title"`
	Message     string    `json:"message,omitempty"`
	FirstSeen   time.Time `json:"firstSeen"`
	LastSeen    time.Time `json:"lastSeen"`
	Count       int       `json:"count"`
	State       string    `json:"state"` // open, dismissed
	DismissedBy string    `json:"dismissedBy,omitempty"`
}

// Open reports whether the notification still needs someone to act.
func (n Notification) Open() bool { return n.State == "open" }

// Notifications returns virtdock's notifications. ok is false when this
// virtdock is too old to have them (404).
func (c *Client) Notifications(ctx context.Context) (list []Notification, ok bool, err error) {
	err = c.do(ctx, http.MethodGet, "/api/notifications", nil, &list)
	if IsNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return list, true, nil
}

// DismissNotification dismisses a notification in virtdock, for everyone,
// on behalf of the named user.
func (c *Client) DismissNotification(ctx context.Context, id, by string) error {
	return c.do(ctx, http.MethodPost, "/api/notifications/"+esc(id)+"/dismiss", map[string]string{"by": by}, nil)
}
