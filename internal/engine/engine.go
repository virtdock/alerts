// Package engine watches the cluster through virtdock's API, turns
// problems into alerts, and sends them to the notification channels.
package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/virtdock/alerts/internal/notify"
	"github.com/virtdock/alerts/internal/rules"
	"github.com/virtdock/alerts/internal/vd"
)

// Source is the part of virtdock's API the engine reads.
type Source interface {
	Nodes(ctx context.Context) ([]vd.Node, error)
	Domains(ctx context.Context, node string) ([]vd.Domain, error)
	Pools(ctx context.Context, node string) ([]vd.Pool, error)
	Jobs(ctx context.Context) ([]vd.Job, error)
	Exec(ctx context.Context, node, cmd string, timeout time.Duration) (string, error)
	MaintenanceNodes(ctx context.Context) (map[string]bool, error)
	Notifications(ctx context.Context) ([]vd.Notification, bool, error)
	DismissNotification(ctx context.Context, id, by string) error
}

// Settings are the plugin's general settings.
type Settings struct {
	// BaseURL is virtdock's address as people open it, for links in
	// messages. Empty: no links.
	BaseURL string `json:"baseURL"`
	// RemindMinutes repeats open, unacknowledged alerts this often; 0: never.
	RemindMinutes int `json:"remindMinutes"`
}

// Silence keeps alerts quiet until a time: all of a node's, or one alert's.
type Silence struct {
	ID       string    `json:"id"`
	Node     string    `json:"node,omitempty"`
	NodeName string    `json:"nodeName,omitempty"`
	Key      string    `json:"key,omitempty"`
	Title    string    `json:"title,omitempty"`
	Until    time.Time `json:"until"`
	By       string    `json:"by"`
	Comment  string    `json:"comment,omitempty"`
	Created  time.Time `json:"created"`
}

// Ack records who took an alert on.
type Ack struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

// Mute says why an alert isn't sent.
type Mute struct {
	Reason  string    `json:"reason"` // silenced, maintenance, offline
	Until   time.Time `json:"until,omitzero"`
	By      string    `json:"by,omitempty"`
	Comment string    `json:"comment,omitempty"`
}

// Alert is a problem: open while Resolved is zero.
type Alert struct {
	ID       string         `json:"id"`
	Key      string         `json:"key"`
	Rule     string         `json:"rule"`
	RuleName string         `json:"ruleName"`
	Scope    string         `json:"scope,omitempty"`
	Severity rules.Severity `json:"severity"`
	Node     string         `json:"node,omitempty"`
	NodeName string         `json:"nodeName,omitempty"`
	Nodes    []string       `json:"nodes,omitempty"`
	Subject  string         `json:"subject,omitempty"`
	Title    string         `json:"title"`
	Detail   string         `json:"detail,omitempty"`
	Value    float64        `json:"value,omitempty"`
	Event    bool           `json:"event,omitempty"`
	// Peak is the worst severity it reached.
	Peak         rules.Severity `json:"peak"`
	Started      time.Time      `json:"started"`
	Fired        time.Time      `json:"fired,omitzero"`
	Resolved     time.Time      `json:"resolved,omitzero"`
	ResolvedNote string         `json:"resolvedNote,omitempty"`
	Acked        *Ack           `json:"acked,omitempty"`
	Muted        *Mute          `json:"muted,omitempty"`
	Notified     bool           `json:"notified,omitempty"`
	LastNotified time.Time      `json:"lastNotified,omitzero"`

	clearSince time.Time
	escalated  bool
}

func (a *Alert) firing() bool { return !a.Fired.IsZero() && a.Resolved.IsZero() }

type config struct {
	Rules    []rules.Rule     `json:"rules"`
	Channels []notify.Channel `json:"channels"`
	Settings Settings         `json:"settings"`
	Silences []Silence        `json:"silences"`
}

type state struct {
	Active  []*Alert `json:"active"`
	History []Alert  `json:"history"`
}

type cached[T any] struct {
	v  T
	at time.Time
}

// Engine is the plugin's core. Its methods are safe for concurrent use.
type Engine struct {
	src Source
	dir string

	// Send delivers messages; tests replace it.
	Send func(context.Context, notify.Channel, notify.Message) error
	// Interval between checks; ResolveAfter is how long a problem must be
	// gone before its alert is resolved.
	Interval     time.Duration
	ResolveAfter time.Duration
	// Retries are the waits before sending again after a failure.
	Retries []time.Duration
	now     func() time.Time

	mu       sync.Mutex
	cfg      config
	active   map[string]*Alert
	history  []Alert
	nodes    []vd.Node
	maint    map[string]bool
	lastEval time.Time
	lastErr  string
	lastSave time.Time
	dirty    bool
	ctx      context.Context
	kick     chan struct{}
	sending  sync.WaitGroup

	// Used only by the checking goroutine.
	pools      map[string]cached[[]vd.Pool]
	fs         map[string]cached[[]FS]
	seenJobs   map[string]bool
	jobsPrimed bool
	oldNotes   map[string]bool
	notesReady bool
	maintAt    time.Time
}

const (
	historyMax = 1000
	historyAge = 90 * 24 * time.Hour
	eventTTL   = 24 * time.Hour
	poolsEvery = 2 * time.Minute
	fsEvery    = 5 * time.Minute
)

// New loads the engine's settings and state from dir ("" keeps nothing).
func New(src Source, dir string) (*Engine, error) {
	e := &Engine{
		src: src, dir: dir, Send: notify.Send,
		Interval: 30 * time.Second, ResolveAfter: time.Minute,
		Retries: []time.Duration{20 * time.Second, 2 * time.Minute},
		now:     time.Now, active: map[string]*Alert{}, maint: map[string]bool{},
		ctx: context.Background(), kick: make(chan struct{}, 1),
		pools: map[string]cached[[]vd.Pool]{}, fs: map[string]cached[[]FS]{}, seenJobs: map[string]bool{},
	}
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := readJSON(filepath.Join(dir, "config.json"), &e.cfg); err != nil {
			return nil, err
		}
		var st state
		if err := readJSON(filepath.Join(dir, "state.json"), &st); err != nil {
			return nil, err
		}
		for _, a := range st.Active {
			e.active[a.Key] = a
		}
		e.history = st.History
	}
	var changed bool
	e.cfg.Rules, changed = rules.Complete(e.cfg.Rules)
	if changed {
		if err := e.saveConfig(); err != nil {
			return nil, err
		}
	}
	return e, nil
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path) // #nosec G304 -- the plugin's own data directory
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "\t")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// saveConfig writes the settings; call with mu held.
func (e *Engine) saveConfig() error {
	if e.dir == "" {
		return nil
	}
	return writeJSON(filepath.Join(e.dir, "config.json"), e.cfg)
}

// saveState writes the alerts; call with mu held.
func (e *Engine) saveState() {
	e.dirty, e.lastSave = false, e.now()
	if e.dir == "" {
		return
	}
	st := state{History: e.history}
	for _, a := range e.active {
		st.Active = append(st.Active, a)
	}
	slices.SortFunc(st.Active, func(a, b *Alert) int { return a.Started.Compare(b.Started) })
	if err := writeJSON(filepath.Join(e.dir, "state.json"), st); err != nil {
		slog.Error("saving alerts", "err", err)
	}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Run checks the cluster until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	e.mu.Lock()
	e.ctx = ctx
	e.mu.Unlock()
	t := time.NewTimer(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.mu.Lock()
			e.saveState()
			e.mu.Unlock()
			return
		case <-t.C:
		case <-e.kick:
			t.Stop()
		}
		e.Tick(ctx)
		t.Reset(e.Interval)
	}
}

// Kick asks for a check soon, e.g. after rules changed.
func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// Tick checks the cluster once.
func (e *Engine) Tick(ctx context.Context) {
	s, err := e.collect(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		e.lastErr = "Can't read the cluster's state from virtdock: " + err.Error()
		slog.Warn("check failed", "err", err)
		return
	}
	e.lastErr = ""
	obs, checked := Evaluate(s, e.cfg.Rules)
	e.apply(s, obs, checked)
}

func (e *Engine) enabled() map[string]bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	on := map[string]bool{}
	for _, r := range e.cfg.Rules {
		if r.Enabled {
			on[r.ID] = true
		}
	}
	return on
}

// collect gathers a snapshot. Only the checking goroutine calls it.
func (e *Engine) collect(ctx context.Context) (Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	nodes, err := e.src.Nodes(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	on := e.enabled()
	now := e.now()
	s := Snapshot{Now: now, Nodes: nodes, Domains: map[string][]vd.Domain{}, Pools: map[string][]vd.Pool{}, FS: map[string][]FS{}}
	needDomains := on[rules.VMPaused] || on[rules.VMAutostart]
	needPools := on[rules.PoolSpace] || on[rules.PoolInactive]

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	// Decide what's due before the workers start writing the caches.
	type work struct {
		n               vd.Node
		poolsDue, fsDue bool
	}
	var todo []work
	for _, n := range nodes {
		if n.Online() {
			todo = append(todo, work{n,
				needPools && now.Sub(e.pools[n.ID].at) >= poolsEvery,
				on[rules.HostDisk] && n.Capabilities.Exec && n.Endpoint.Kind != "mock" && now.Sub(e.fs[n.ID].at) >= fsEvery})
		}
	}
	for _, w := range todo {
		n, poolsDue, fsDue := w.n, w.poolsDue, w.fsDue
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			if needDomains {
				c, cancel := context.WithTimeout(ctx, 30*time.Second)
				doms, err := e.src.Domains(c, n.ID)
				cancel()
				if err == nil {
					mu.Lock()
					s.Domains[n.ID] = doms
					mu.Unlock()
				}
			}
			if poolsDue {
				c, cancel := context.WithTimeout(ctx, 30*time.Second)
				pools, err := e.src.Pools(c, n.ID)
				cancel()
				if err == nil {
					mu.Lock()
					e.pools[n.ID] = cached[[]vd.Pool]{pools, now}
					mu.Unlock()
				} else {
					slog.Debug("pools", "node", n.Name, "err", err)
				}
			}
			if fsDue {
				c, cancel := context.WithTimeout(ctx, 40*time.Second)
				out, err := e.src.Exec(c, n.ID, DFCommand, 30*time.Second)
				cancel()
				if list := ParseDF(out); err == nil || len(list) > 0 {
					mu.Lock()
					e.fs[n.ID] = cached[[]FS]{list, now}
					mu.Unlock()
				} else {
					slog.Debug("df", "node", n.Name, "err", err)
				}
			}
		})
	}
	wg.Wait()

	// Data a few rounds old still counts; older means the node stopped
	// answering these questions, and its alerts are left alone.
	online := map[string]bool{}
	for _, n := range nodes {
		online[n.ID] = n.Online()
	}
	for id, c := range e.pools {
		if !online[id] {
			delete(e.pools, id)
		} else if now.Sub(c.at) < 3*poolsEvery {
			s.Pools[id] = c.v
		}
	}
	for id, c := range e.fs {
		if !online[id] {
			delete(e.fs, id)
		} else if now.Sub(c.at) < 3*fsEvery {
			s.FS[id] = c.v
		}
	}

	if jobs, err := e.src.Jobs(ctx); err == nil {
		seen := map[string]bool{}
		for _, j := range jobs {
			k := j.ID + "|" + j.Started.String()
			seen[k] = true
			switch j.Status {
			case "running":
				s.Running = append(s.Running, j)
			case "failed":
				if e.jobsPrimed && !e.seenJobs[k] {
					s.Failed = append(s.Failed, j)
				}
			}
		}
		// Jobs that failed before the plugin started aren't news.
		e.seenJobs, e.jobsPrimed = seen, true
	}

	if on[rules.VirtdockNotifications] {
		e.collectNotifications(ctx, &s)
	}

	if m, err := e.src.MaintenanceNodes(ctx); err == nil {
		e.mu.Lock()
		e.maint = m
		e.mu.Unlock()
		e.maintAt = now
	} else if now.Sub(e.maintAt) > 5*time.Minute {
		e.mu.Lock()
		e.maint = map[string]bool{}
		e.mu.Unlock()
	}
	return s, nil
}

// collectNotifications reads virtdock's bell. Only the checking goroutine
// calls it.
func (e *Engine) collectNotifications(ctx context.Context, s *Snapshot) {
	list, ok, err := e.src.Notifications(ctx)
	if err != nil {
		slog.Debug("notifications", "err", err)
		return
	}
	if !ok {
		return // a virtdock without notifications: nothing to forward or close
	}
	s.NotificationsOK = true
	s.OpenNotifications = map[string]bool{}
	s.DismissedBy = map[string]string{}
	old := map[string]bool{}
	for _, n := range list {
		k := noteKey(n)
		if !n.Open() {
			s.DismissedBy[k] = n.DismissedBy
			continue
		}
		s.OpenNotifications[k] = true
		// Problems already open when the plugin started aren't news.
		if !e.notesReady || e.oldNotes[k] {
			old[k] = true
			continue
		}
		s.Notifications = append(s.Notifications, n)
	}
	e.oldNotes, e.notesReady = old, true
}

func (e *Engine) rule(id string) (rules.Rule, bool) {
	i := slices.IndexFunc(e.cfg.Rules, func(r rules.Rule) bool { return r.ID == id })
	if i < 0 {
		return rules.Rule{}, false
	}
	return e.cfg.Rules[i], true
}

// apply turns a check's findings into alerts and notifications; call with
// mu held.
func (e *Engine) apply(s Snapshot, obs []Obs, checked map[string]bool) {
	now := s.Now
	e.nodes, e.lastEval = s.Nodes, now
	exists := map[string]bool{}
	for _, n := range s.Nodes {
		exists[n.ID] = true
	}

	seen := map[string]bool{}
	for _, o := range obs {
		seen[o.Key] = true
		r, _ := e.rule(o.Rule)
		a := e.active[o.Key]
		if a == nil {
			d, _ := rules.Lookup(o.Rule)
			a = &Alert{ID: newID(), Key: o.Key, Rule: o.Rule, RuleName: d.Name, Event: o.Event, Started: now}
			if !o.Since.IsZero() && o.Since.Before(now) {
				a.Started = o.Since
			}
			e.active[o.Key] = a
		}
		if a.firing() && o.Severity.Rank() > a.Severity.Rank() {
			a.escalated, e.dirty = true, true
		}
		a.Scope, a.Severity, a.Node, a.NodeName, a.Nodes = o.Scope, o.Severity, o.Node, o.NodeName, o.Nodes
		a.Subject, a.Title, a.Detail, a.Value = o.Subject, o.Title, o.Detail, o.Value
		a.clearSince = time.Time{}
		if a.Fired.IsZero() && (o.Event || now.Sub(a.Started) >= time.Duration(r.For)*time.Minute) {
			a.Fired, e.dirty = now, true
			slog.Info("alert", "severity", a.Severity, "title", a.Title)
		}
		if a.Fired.IsZero() {
			continue
		}
		if a.Severity.Rank() > a.Peak.Rank() {
			a.Peak = a.Severity
		}
	}

	var resolved []*Alert
	resolve := func(a *Alert, note string, tell bool) {
		a.Resolved, a.ResolvedNote, a.Muted = now, note, nil
		delete(e.active, a.Key)
		e.dirty = true
		if a.Fired.IsZero() {
			return
		}
		e.history = append([]Alert{*a}, e.history...)
		if tell && a.Notified && !a.Event {
			resolved = append(resolved, a)
		}
		slog.Info("resolved", "title", a.Title, "note", note)
	}
	for key, a := range e.active {
		if seen[key] {
			continue
		}
		r, ok := e.rule(a.Rule)
		switch {
		case a.Rule == rules.VirtdockNotifications:
			// Open as long as virtdock shows it, not for a day.
			k := strings.TrimPrefix(key, noteAlertPrefix)
			switch {
			case !ok || !r.Enabled:
				resolve(a, "Rule turned off", false)
			case !s.NotificationsOK || s.OpenNotifications[k]:
				// No current data, or still open.
			case s.DismissedBy[k] != "":
				resolve(a, "Dismissed in virtdock by "+s.DismissedBy[k], false)
			default:
				resolve(a, "Dismissed in virtdock", false)
			}
		case a.Event:
			if now.Sub(a.Fired) > eventTTL {
				resolve(a, "Cleared after a day", false)
			}
		case !ok || !r.Enabled:
			resolve(a, "Rule turned off", false)
		case a.Scope != Shared && !exists[a.Scope]:
			resolve(a, "Node removed from virtdock", false)
		case !checked[scopeKey(a.Rule, a.Scope)]:
			// No current data; leave it as it is.
		case a.Fired.IsZero():
			delete(e.active, key)
		default:
			if a.clearSince.IsZero() {
				a.clearSince = now
			}
			if now.Sub(a.clearSince) >= e.ResolveAfter {
				resolve(a, "", true)
			}
		}
	}
	e.pruneHistory(now)

	// Silences that ran out.
	e.cfg.Silences = slices.DeleteFunc(e.cfg.Silences, func(s Silence) bool {
		if now.Before(s.Until) {
			return false
		}
		e.dirty = true
		return true
	})
	offline := map[string]bool{}
	for _, a := range e.active {
		if a.Rule == rules.NodeOffline && a.firing() {
			offline[a.Node] = true
		}
	}
	for _, a := range e.active {
		a.Muted = e.muteFor(a, offline)
	}

	e.notify(now, resolved)
	if e.dirty || now.Sub(e.lastSave) > 5*time.Minute {
		e.saveState()
		if err := e.saveConfig(); err != nil {
			slog.Error("saving settings", "err", err)
		}
	}
}

func (e *Engine) pruneHistory(now time.Time) {
	if len(e.history) > historyMax {
		e.history = e.history[:historyMax]
	}
	for len(e.history) > 0 && now.Sub(e.history[len(e.history)-1].Resolved) > historyAge {
		e.history = e.history[:len(e.history)-1]
	}
}

// muteFor says why an alert shouldn't be sent, or nil.
func (e *Engine) muteFor(a *Alert, offline map[string]bool) *Mute {
	for _, s := range e.cfg.Silences {
		if s.Key == a.Key || (s.Node != "" && s.Node == a.Node) {
			return &Mute{Reason: "silenced", Until: s.Until, By: s.By, Comment: s.Comment}
		}
	}
	if a.Node != "" && e.maint[a.Node] {
		return &Mute{Reason: "maintenance"}
	}
	// A node that's down takes its VMs and tasks with it: one alert is enough.
	if a.Rule != rules.NodeOffline && offline[a.Node] && !a.Notified {
		return &Mute{Reason: "offline"}
	}
	return nil
}

func item(a *Alert, status string) notify.Item {
	return notify.Item{
		Status: status, Severity: a.Severity, Rule: a.Rule, Node: a.Node, NodeName: a.NodeName,
		Subject: a.Subject, Title: a.Title, Detail: a.Detail, Started: a.Started, Resolved: a.Resolved,
	}
}

// notify sends what's new to the channels; call with mu held.
func (e *Engine) notify(now time.Time, resolved []*Alert) {
	var items []notify.Item
	remind := time.Duration(e.cfg.Settings.RemindMinutes) * time.Minute
	for _, a := range e.active {
		if !a.firing() {
			continue
		}
		esc := a.escalated
		a.escalated = false
		if a.Muted != nil {
			continue
		}
		switch {
		case !a.Notified:
			items = append(items, item(a, notify.Firing))
		case esc:
			it := item(a, notify.Firing)
			it.Escalated = true
			items = append(items, it)
		case remind > 0 && a.Acked == nil && !a.Event && now.Sub(a.LastNotified) >= remind:
			items = append(items, item(a, notify.Reminder))
		default:
			continue
		}
		a.Notified, a.LastNotified, e.dirty = true, now, true
	}
	for _, a := range resolved {
		items = append(items, item(a, notify.Resolved))
	}
	if len(items) == 0 {
		return
	}
	order := map[string]int{notify.Firing: 0, notify.Reminder: 1, notify.Resolved: 2}
	slices.SortStableFunc(items, func(a, b notify.Item) int {
		return cmp.Or(
			cmp.Compare(order[a.Status], order[b.Status]),
			cmp.Compare(b.Severity.Rank(), a.Severity.Rank()),
			a.Started.Compare(b.Started),
			// Alerts from one check start together; keep their order
			// stable instead of following map iteration.
			cmp.Compare(a.Title, b.Title),
		)
	})
	for _, ch := range e.cfg.Channels {
		if !ch.Enabled {
			continue
		}
		var mine []notify.Item
		for _, it := range items {
			if ch.Accepts(it) {
				mine = append(mine, it)
			}
		}
		if len(mine) > 0 {
			e.dispatch(ch, notify.Message{Items: mine, URL: e.link(), Now: now})
		}
	}
}

func (e *Engine) link() string {
	if e.cfg.Settings.BaseURL == "" {
		return ""
	}
	return e.cfg.Settings.BaseURL + "/plugins/alerts"
}

// dispatch sends in the background, trying again a few times; call with
// mu held.
func (e *Engine) dispatch(ch notify.Channel, m notify.Message) {
	ctx, send, retries := e.ctx, e.Send, e.Retries
	e.sending.Go(func() {
		var err error
		for i := 0; ; i++ {
			if err = send(ctx, ch, m); err == nil || i >= len(retries) {
				break
			}
			slog.Warn("sending failed, trying again", "channel", ch.Name, "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(retries[i]):
			}
		}
		if err != nil {
			slog.Error("sending failed", "channel", ch.Name, "err", err)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		e.recordSend(ch.ID, err)
	})
}

// recordSend notes a delivery on the channel; call with mu held.
func (e *Engine) recordSend(id string, err error) {
	i := slices.IndexFunc(e.cfg.Channels, func(c notify.Channel) bool { return c.ID == id })
	if i < 0 {
		return
	}
	c := &e.cfg.Channels[i]
	if err != nil {
		c.LastError, c.LastErrorAt = err.Error(), e.now()
	} else {
		c.LastSent, c.LastError, c.LastErrorAt = e.now(), "", time.Time{}
	}
	if err := e.saveConfig(); err != nil {
		slog.Error("saving settings", "err", err)
	}
}

// Wait waits for messages being sent; for tests and shutdown.
func (e *Engine) Wait() { e.sending.Wait() }
