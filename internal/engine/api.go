package engine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/virtdock/alerts/internal/notify"
	"github.com/virtdock/alerts/internal/rules"
	"github.com/virtdock/alerts/internal/vd"
)

// NodeInfo is a node as the alerts UI shows it.
type NodeInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Status      string   `json:"status"`
	Exec        bool     `json:"exec"`
	Maintenance bool     `json:"maintenance,omitempty"`
	Silence     *Silence `json:"silence,omitempty"`
}

// Overview is the alerts page's data.
type Overview struct {
	Alerts   []Alert    `json:"alerts"`
	Silences []Silence  `json:"silences"`
	Nodes    []NodeInfo `json:"nodes"`
	// Channels and Rules count the ones turned on.
	Channels int       `json:"channels"`
	Rules    int       `json:"rules"`
	LastEval time.Time `json:"lastEval,omitzero"`
	Interval int       `json:"interval"` // seconds
	Error    string    `json:"error,omitempty"`
}

func sortAlerts(list []Alert) {
	slices.SortStableFunc(list, func(a, b Alert) int {
		if d := b.Severity.Rank() - a.Severity.Rank(); d != 0 {
			return d
		}
		return b.Fired.Compare(a.Fired)
	})
}

// Overview returns the open alerts, all or one node's.
func (e *Engine) Overview(node string) Overview {
	e.mu.Lock()
	defer e.mu.Unlock()
	o := Overview{Alerts: []Alert{}, Silences: []Silence{}, Nodes: []NodeInfo{}, LastEval: e.lastEval,
		Interval: int(e.Interval.Seconds()), Error: e.lastErr}
	for _, a := range e.active {
		if a.firing() && (node == "" || a.Node == node || slices.Contains(a.Nodes, node)) {
			o.Alerts = append(o.Alerts, *a)
		}
	}
	sortAlerts(o.Alerts)
	now := e.now()
	for _, s := range e.cfg.Silences {
		if now.Before(s.Until) && (node == "" || s.Node == node) {
			o.Silences = append(o.Silences, s)
		}
	}
	for _, n := range e.nodes {
		ni := NodeInfo{ID: n.ID, Name: n.Name, Status: n.Status, Exec: n.Capabilities.Exec && n.Endpoint.Kind != "mock", Maintenance: e.maint[n.ID]}
		for _, s := range e.cfg.Silences {
			if s.Node == n.ID && now.Before(s.Until) {
				ni.Silence = &s
				break
			}
		}
		o.Nodes = append(o.Nodes, ni)
	}
	for _, c := range e.cfg.Channels {
		if c.Enabled {
			o.Channels++
		}
	}
	for _, r := range e.cfg.Rules {
		if r.Enabled {
			o.Rules++
		}
	}
	return o
}

// History returns resolved alerts, newest first: all or one node's.
func (e *Engine) History(node string, limit int) []Alert {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []Alert{}
	for _, a := range e.history {
		if node != "" && a.Node != node && !slices.Contains(a.Nodes, node) {
			continue
		}
		out = append(out, a)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out
}

// ErrNotFound: no such alert, silence or channel.
var ErrNotFound = errors.New("not found; it may have been resolved meanwhile")

func (e *Engine) byID(id string) *Alert {
	for _, a := range e.active {
		if a.ID == id && a.firing() {
			return a
		}
	}
	return nil
}

// Ack marks an alert as taken on (on) or not (off). Acknowledged alerts
// aren't repeated by reminders.
func (e *Engine) Ack(id, by string, on bool) (Alert, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	a := e.byID(id)
	if a == nil {
		return Alert{}, ErrNotFound
	}
	if on {
		a.Acked = &Ack{By: by, At: e.now()}
	} else {
		a.Acked = nil
	}
	e.saveState()
	return *a, nil
}

// Dismiss closes a one-off alert (a failed task, a notification from
// virtdock). One from virtdock's bell is dismissed there first, for
// everyone; if virtdock can't be told, the alert stays open.
func (e *Engine) Dismiss(ctx context.Context, id, by string) error {
	e.mu.Lock()
	a := e.byID(id)
	if a == nil {
		e.mu.Unlock()
		return ErrNotFound
	}
	if !a.Event {
		e.mu.Unlock()
		return errors.New("this alert closes by itself once the problem is gone; snooze it to stop hearing about it")
	}
	key := a.Key
	e.mu.Unlock()

	if note, ok := strings.CutPrefix(key, noteAlertPrefix); ok {
		noteID, _, _ := strings.Cut(note, "|")
		if err := e.src.DismissNotification(ctx, noteID, by); err != nil && !vd.IsNotFound(err) {
			return fmt.Errorf("virtdock didn't take the dismissal: %w", err)
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	a = e.active[key]
	if a == nil || a.ID != id {
		return nil // closed meanwhile
	}
	a.Resolved, a.ResolvedNote, a.Muted = e.now(), "Dismissed by "+by, nil
	delete(e.active, a.Key)
	e.history = append([]Alert{*a}, e.history...)
	e.saveState()
	return nil
}

// SilenceRequest asks to keep a node or an alert quiet for a while.
type SilenceRequest struct {
	Node    string `json:"node,omitempty"`
	Alert   string `json:"alert,omitempty"` // alert ID
	Minutes int    `json:"minutes"`
	Comment string `json:"comment,omitempty"`
}

// AddSilence keeps a node's alerts, or one alert, quiet. A new silence for
// the same node or alert replaces the old one.
func (e *Engine) AddSilence(req SilenceRequest, by string) (Silence, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if req.Minutes < 1 || req.Minutes > 30*24*60 {
		return Silence{}, errors.New("choose between 1 minute and 30 days")
	}
	if len(req.Comment) > 500 {
		return Silence{}, errors.New("the comment is too long")
	}
	now := e.now()
	s := Silence{ID: newID(), Until: now.Add(time.Duration(req.Minutes) * time.Minute), By: by,
		Comment: strings.TrimSpace(req.Comment), Created: now}
	switch {
	case req.Alert != "":
		a := e.byID(req.Alert)
		if a == nil {
			return Silence{}, ErrNotFound
		}
		s.Key, s.Title, s.Node, s.NodeName = a.Key, a.Title, "", a.NodeName
	case req.Node != "":
		i := slices.IndexFunc(e.nodes, func(n vd.Node) bool { return n.ID == req.Node })
		if i < 0 {
			return Silence{}, errors.New("no such node")
		}
		s.Node, s.NodeName = req.Node, e.nodes[i].Name
	default:
		return Silence{}, errors.New("say which node or alert to silence")
	}
	e.cfg.Silences = slices.DeleteFunc(e.cfg.Silences, func(o Silence) bool {
		return (s.Key != "" && o.Key == s.Key) || (s.Node != "" && o.Node == s.Node)
	})
	e.cfg.Silences = append(e.cfg.Silences, s)
	e.remute()
	return s, e.saveConfig()
}

// RemoveSilence ends a silence early.
func (e *Engine) RemoveSilence(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := len(e.cfg.Silences)
	e.cfg.Silences = slices.DeleteFunc(e.cfg.Silences, func(s Silence) bool { return s.ID == id })
	if len(e.cfg.Silences) == n {
		return ErrNotFound
	}
	e.remute()
	e.Kick()
	return e.saveConfig()
}

// remute updates the open alerts' mutes after silences changed; call with
// mu held.
func (e *Engine) remute() {
	offline := map[string]bool{}
	for _, a := range e.active {
		if a.Rule == rules.NodeOffline && a.firing() {
			offline[a.Node] = true
		}
	}
	for _, a := range e.active {
		a.Muted = e.muteFor(a, offline)
	}
}

// RuleSet is the rules page's data.
type RuleSet struct {
	Defs  []rules.Def  `json:"defs"`
	Rules []rules.Rule `json:"rules"`
	// Open counts open alerts per rule.
	Open map[string]int `json:"open"`
}

func (e *Engine) Rules() RuleSet {
	e.mu.Lock()
	defer e.mu.Unlock()
	rs := RuleSet{Defs: rules.Defs, Rules: slices.Clone(e.cfg.Rules), Open: map[string]int{}}
	for _, a := range e.active {
		if a.firing() {
			rs.Open[a.Rule]++
		}
	}
	return rs
}

// SetRule saves a rule's settings.
func (e *Engine) SetRule(r rules.Rule) (rules.Rule, error) {
	if err := r.Validate(); err != nil {
		return r, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	i := slices.IndexFunc(e.cfg.Rules, func(o rules.Rule) bool { return o.ID == r.ID })
	if i < 0 {
		return r, ErrNotFound
	}
	e.cfg.Rules[i] = r
	e.Kick()
	return r, e.saveConfig()
}

// ResetRule restores a rule's defaults.
func (e *Engine) ResetRule(id string) (rules.Rule, error) {
	if _, ok := rules.Lookup(id); !ok {
		return rules.Rule{}, ErrNotFound
	}
	return e.SetRule(rules.Default(id))
}

// ChannelSet is the notifications page's data.
type ChannelSet struct {
	Types    []notify.Type    `json:"types"`
	Channels []notify.Channel `json:"channels"`
	Settings Settings         `json:"settings"`
}

func (e *Engine) Channels() ChannelSet {
	e.mu.Lock()
	defer e.mu.Unlock()
	cs := ChannelSet{Types: notify.Types, Channels: []notify.Channel{}, Settings: e.cfg.Settings}
	for _, c := range e.cfg.Channels {
		cs.Channels = append(cs.Channels, c.Masked())
	}
	return cs
}

// prepare validates a channel from the UI, filling in kept secrets and
// keeping its delivery status; call with mu held.
func (e *Engine) prepare(c notify.Channel) (notify.Channel, int, error) {
	i := -1
	var old *notify.Channel
	if c.ID != "" {
		i = slices.IndexFunc(e.cfg.Channels, func(o notify.Channel) bool { return o.ID == c.ID })
		if i < 0 {
			return c, -1, ErrNotFound
		}
		old = &e.cfg.Channels[i]
	}
	if err := c.Validate(old); err != nil {
		return c, i, err
	}
	if old != nil {
		c.LastSent, c.LastError, c.LastErrorAt = old.LastSent, old.LastError, old.LastErrorAt
	}
	return c, i, nil
}

// SaveChannel adds (no ID) or changes a channel.
func (e *Engine) SaveChannel(c notify.Channel) (notify.Channel, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, i, err := e.prepare(c)
	if err != nil {
		return c, err
	}
	if i < 0 {
		if len(e.cfg.Channels) >= 50 {
			return c, errors.New("that's a lot of channels; remove some first")
		}
		c.ID = newID()
		e.cfg.Channels = append(e.cfg.Channels, c)
	} else {
		e.cfg.Channels[i] = c
	}
	return c.Masked(), e.saveConfig()
}

// DeleteChannel removes a channel.
func (e *Engine) DeleteChannel(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := len(e.cfg.Channels)
	e.cfg.Channels = slices.DeleteFunc(e.cfg.Channels, func(c notify.Channel) bool { return c.ID == id })
	if len(e.cfg.Channels) == n {
		return ErrNotFound
	}
	return e.saveConfig()
}

// TestChannel sends a test message, to a saved channel or to one being
// set up (secrets left empty are taken from the saved one).
func (e *Engine) TestChannel(ctx context.Context, c notify.Channel, by string) error {
	e.mu.Lock()
	c, i, err := e.prepare(c)
	link, send, now := e.link(), e.Send, e.now()
	e.mu.Unlock()
	if err != nil {
		return err
	}
	m := notify.Message{URL: link, Now: now, Items: []notify.Item{{
		Status: notify.Test, Severity: rules.Warning, Rule: "test",
		Title:  "Test from virtdock",
		Detail: fmt.Sprintf("%s sent this from the alerts plugin. If you can read it, the channel works.", by),
	}}}
	err = send(ctx, c, m)
	if i >= 0 {
		e.mu.Lock()
		e.recordSend(c.ID, err)
		e.mu.Unlock()
	}
	return err
}

// Settings returns the general settings.
func (e *Engine) Settings() Settings {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg.Settings
}

// checkBaseURL says what is wrong with an address for virtdock, as
// precisely as it can: a missing slash is easy to miss in a short field.
func checkBaseURL(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return fmt.Errorf("%q is not a valid address: %w", raw, err)
	case u.Scheme == "":
		return fmt.Errorf("%q has no http:// or https:// in front, e.g. https://%s", raw, strings.TrimLeft(raw, "/"))
	case u.Scheme != "http" && u.Scheme != "https":
		return fmt.Errorf("%q must start with http:// or https://, not %s://", raw, u.Scheme)
	case u.Host == "" && u.Opaque == "" && strings.HasPrefix(u.Path, "/"):
		// "https:/virtdock.example.com": one slash short.
		return fmt.Errorf("%q is missing a slash: it should start with %s://, e.g. %s://%s", raw, u.Scheme, u.Scheme, strings.TrimLeft(u.Path, "/"))
	case u.Host == "":
		return fmt.Errorf("%q has no host name after %s://", raw, u.Scheme)
	}
	return nil
}

// SetSettings saves the general settings.
func (e *Engine) SetSettings(s Settings) (Settings, error) {
	s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	if s.BaseURL != "" {
		if err := checkBaseURL(s.BaseURL); err != nil {
			return s, err
		}
	}
	if s.RemindMinutes < 0 || s.RemindMinutes > 7*24*60 {
		return s, errors.New("reminders can be at most a week apart")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg.Settings = s
	return s, e.saveConfig()
}
