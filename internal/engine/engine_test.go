package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/virtdock/alerts/internal/kv"
	"github.com/virtdock/alerts/internal/notify"
	"github.com/virtdock/alerts/internal/rules"
	"github.com/virtdock/alerts/internal/vd"
)

type fake struct {
	mu     sync.Mutex
	nodes  []vd.Node
	doms   map[string][]vd.Domain
	domErr map[string]bool
	pools  map[string][]vd.Pool
	jobs   []vd.Job
	maint  map[string]bool
	df     map[string]string
	// notes is virtdock's bell; notesErr makes reading it fail, oldVD
	// answers like a virtdock without notifications.
	notes      []vd.Notification
	notesErr   bool
	oldVD      bool
	dismissErr error
	dismissed  []string
}

func (f *fake) Notifications(context.Context) ([]vd.Notification, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.notesErr {
		return nil, false, errors.New("connection refused")
	}
	if f.oldVD {
		return nil, false, nil
	}
	return append([]vd.Notification(nil), f.notes...), true, nil
}

func (f *fake) DismissNotification(_ context.Context, id, by string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dismissErr != nil {
		return f.dismissErr
	}
	f.dismissed = append(f.dismissed, id+" by "+by)
	for i := range f.notes {
		if f.notes[i].ID == id {
			f.notes[i].State, f.notes[i].DismissedBy = "dismissed", by
		}
	}
	return nil
}

func (f *fake) Nodes(context.Context) ([]vd.Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]vd.Node(nil), f.nodes...), nil
}

func (f *fake) Domains(_ context.Context, n string) ([]vd.Domain, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.domErr[n] {
		return nil, errors.New("timeout")
	}
	return f.doms[n], nil
}

func (f *fake) Pools(_ context.Context, n string) ([]vd.Pool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pools[n], nil
}

func (f *fake) Jobs(context.Context) ([]vd.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.jobs, nil
}

func (f *fake) Exec(_ context.Context, n, _ string, _ time.Duration) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.df[n], nil
}

func (f *fake) MaintenanceNodes(context.Context) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.maint, nil
}

func node(id string, cpu, mem float64) vd.Node {
	n := vd.Node{ID: id, Name: id, Status: "online"}
	n.Latest = &struct {
		CPU      float64 `json:"cpu"`
		Mem      float64 `json:"mem"`
		MemTotal uint64  `json:"memTotal"`
	}{CPU: cpu, Mem: mem, MemTotal: 32 << 30}
	n.Capabilities.Exec = true
	n.Endpoint.Kind = "ssh"
	return n
}

type harness struct {
	t    *testing.T
	f    *fake
	e    *Engine
	now  time.Time
	sent []notify.Message
	mu   sync.Mutex
}

func newHarness(t *testing.T, dir string) *harness {
	t.Helper()
	h := &harness{t: t, f: &fake{doms: map[string][]vd.Domain{}, domErr: map[string]bool{}, pools: map[string][]vd.Pool{}, maint: map[string]bool{}, df: map[string]string{}},
		now: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	h.e = h.engine(dir)
	return h
}

// engine starts an engine keeping its data in files in dir ("": nowhere).
func (h *harness) engine(dir string) *Engine {
	var store kv.Store
	if dir != "" {
		store = kv.NewFiles(dir)
	}
	e, err := New(h.f, store)
	if err != nil {
		h.t.Fatal(err)
	}
	e.now = func() time.Time { return h.now }
	e.Retries = nil
	e.Send = func(_ context.Context, _ notify.Channel, m notify.Message) error {
		h.mu.Lock()
		h.sent = append(h.sent, m)
		h.mu.Unlock()
		return nil
	}
	return e
}

// pausedVM puts a VM "web" on node a in a state that alerts at once.
func (h *harness) pausedVM() {
	h.f.doms["a"] = []vd.Domain{{Name: "web", UUID: "u1", State: "paused"}}
	r := rules.Default(rules.VMPaused)
	r.For = 0
	h.e.mu.Lock()
	h.e.cfg.Rules[slices.IndexFunc(h.e.cfg.Rules, func(x rules.Rule) bool { return x.ID == r.ID })] = r
	h.e.mu.Unlock()
}

func (h *harness) addChannel(min rules.Severity, resolved bool) {
	h.e.mu.Lock()
	h.e.cfg.Channels = append(h.e.cfg.Channels, notify.Channel{ID: newID(), Name: "test", Type: "webhook", Enabled: true,
		MinSeverity: min, SendResolved: resolved, Config: map[string]string{"url": "http://x"}})
	h.e.mu.Unlock()
}

// tick advances the clock and checks once; it returns the messages sent.
func (h *harness) tick(d time.Duration) []notify.Message {
	h.now = h.now.Add(d)
	h.e.Tick(context.Background())
	h.e.Wait()
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.sent
	h.sent = nil
	return out
}

func (h *harness) open() []Alert { return h.e.Overview("").Alerts }

func titles(ms []notify.Message) string {
	var s []string
	for _, m := range ms {
		for _, it := range m.Items {
			s = append(s, it.Status+":"+it.Title)
		}
	}
	return strings.Join(s, "; ")
}

func TestNodeOfflineLifecycle(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Warning, true)
	down := node("fedora", 5, 20)
	down.Status, down.Since, down.Error = "error", h.now.Add(-time.Minute), "ssh: connection refused"
	h.f.nodes = []vd.Node{down, node("virt2", 5, 20)}

	if got := h.tick(0); len(got) != 0 || len(h.open()) != 0 {
		t.Fatalf("down for 1 min should only be pending: %s", titles(got))
	}
	got := h.tick(2 * time.Minute)
	if titles(got) != "firing:fedora is unreachable" {
		t.Fatalf("after 3 min: %q", titles(got))
	}
	if !strings.Contains(got[0].Items[0].Detail, "connection refused") {
		t.Errorf("detail: %q", got[0].Items[0].Detail)
	}
	if got := h.tick(30 * time.Second); len(got) != 0 {
		t.Fatalf("notified twice: %s", titles(got))
	}

	h.f.nodes[0] = node("fedora", 5, 20)
	if got := h.tick(30 * time.Second); len(got) != 0 || len(h.open()) != 1 {
		t.Fatalf("resolved too early: %s", titles(got))
	}
	h.tick(30 * time.Second)
	got = h.tick(30 * time.Second)
	if titles(got) != "resolved:fedora is unreachable" {
		t.Fatalf("resolve: %q", titles(got))
	}
	if len(h.open()) != 0 || len(h.e.History("", 0)) != 1 {
		t.Fatalf("open %d, history %d", len(h.open()), len(h.e.History("", 0)))
	}
}

func TestThresholdNeedsToLast(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Warning, false)
	h.f.nodes = []vd.Node{node("a", 95, 20)}
	for range 20 { // 10 minutes of high CPU, then a dip
		if got := h.tick(30 * time.Second); len(got) != 0 {
			t.Fatalf("fired before 15 min: %s", titles(got))
		}
	}
	h.f.nodes = []vd.Node{node("a", 50, 20)}
	h.tick(30 * time.Second)
	h.f.nodes = []vd.Node{node("a", 95, 20)}
	for range 30 { // 14.5 minutes since the dip
		if got := h.tick(30 * time.Second); len(got) != 0 {
			t.Fatalf("the dip should have reset the timer: %s", titles(got))
		}
	}
	if got := h.tick(30 * time.Second); titles(got) != "firing:High CPU use on a" {
		t.Fatalf("after 15 min: %q", titles(got))
	}
}

func TestEscalationAndBatching(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Warning, true)
	crit := rules.Default(rules.NodeMemory)
	crit.For = 0
	if _, err := h.e.SetRule(crit); err != nil {
		t.Fatal(err)
	}
	h.f.nodes = []vd.Node{node("a", 5, 92), node("b", 5, 93)}
	got := h.tick(0)
	if len(got) != 1 || len(got[0].Items) != 2 {
		t.Fatalf("two alerts in one check should be one message: %s", titles(got))
	}
	if d := got[0].Items[0].Detail; d != "92% of the memory is in use (limit 90%)." {
		t.Errorf("detail %q", d)
	}
	if got[0].Title() != "virtdock: 2 new alerts" {
		t.Errorf("title %q", got[0].Title())
	}
	h.f.nodes[0] = node("a", 5, 98)
	got = h.tick(30 * time.Second)
	if len(got) != 1 || !got[0].Items[0].Escalated || got[0].Items[0].Severity != rules.Critical {
		t.Fatalf("escalation: %+v", got)
	}
	if got[0].Title() != "Now critical: High memory use on a" {
		t.Errorf("title %q", got[0].Title())
	}
}

func TestChannelFilters(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Critical, false)
	r := rules.Default(rules.NodeMemory)
	r.For = 0
	_, _ = h.e.SetRule(r)
	h.f.nodes = []vd.Node{node("a", 5, 92)}
	if got := h.tick(0); len(got) != 0 {
		t.Fatalf("critical-only channel got a warning: %s", titles(got))
	}
	h.f.nodes = []vd.Node{node("a", 5, 99)}
	if got := h.tick(30 * time.Second); len(got) != 1 {
		t.Fatalf("critical not sent")
	}
	h.f.nodes = []vd.Node{node("a", 5, 10)}
	h.tick(30 * time.Second)
	h.tick(30 * time.Second)
	if got := h.tick(30 * time.Second); len(got) != 0 || len(h.open()) != 0 {
		t.Fatalf("resolved sent to a channel without SendResolved: %s", titles(got))
	}
}

func TestMissingDataKeepsAlerts(t *testing.T) {
	h := newHarness(t, "")
	h.f.nodes = []vd.Node{node("a", 5, 20)}
	h.pausedVM()
	h.tick(0)
	if len(h.open()) != 1 {
		t.Fatalf("crashed VM: %+v", h.open())
	}
	h.f.domErr["a"] = true
	for range 5 {
		h.tick(30 * time.Second)
	}
	if len(h.open()) != 1 {
		t.Fatal("an alert was resolved because its data was missing")
	}
}

func TestAutostartElsewhereAndMigration(t *testing.T) {
	h := newHarness(t, "")
	h.f.nodes = []vd.Node{node("a", 5, 20), node("b", 5, 20)}
	h.f.doms["a"] = []vd.Domain{
		{Name: "moved", UUID: "u1", State: "shutoff", Autostart: true},
		{Name: "down", UUID: "u2", State: "shutoff", Autostart: true},
		{Name: "copying", UUID: "u3", State: "paused"},
	}
	h.f.doms["b"] = []vd.Domain{{Name: "moved", UUID: "u1", State: "running"}}
	h.f.jobs = []vd.Job{{ID: "job-1", Kind: "migrate", Node: "a", Title: "Migrate copying: a → b", Status: "running"}}
	h.tick(0)
	h.tick(20 * time.Minute)
	var got []string
	for _, a := range h.open() {
		got = append(got, a.Title)
	}
	if strings.Join(got, "; ") != "VM down isn't running on a" {
		t.Fatalf("open: %q", got)
	}
}

func TestSharedPoolOnce(t *testing.T) {
	h := newHarness(t, "")
	nfs := vd.Pool{Name: "nas", Type: "netfs", Source: "nas.lan:/vms", Active: true, Autostart: true, Capacity: 1000, Allocation: 900, Available: 100}
	local := vd.Pool{Name: "default", Type: "dir", Active: true, Autostart: true, Capacity: 1000, Available: 500}
	h.f.nodes = []vd.Node{node("a", 5, 20), node("b", 5, 20)}
	h.f.pools["a"] = []vd.Pool{nfs, local}
	h.f.pools["b"] = []vd.Pool{nfs, {Name: "nas2", Type: "netfs", Source: "nas.lan:/iso", Autostart: true}}
	h.tick(0)
	h.tick(5 * time.Minute)
	open := h.open()
	if len(open) != 2 {
		t.Fatalf("want the shared pool once and the inactive one: %+v", open)
	}
	for _, a := range open {
		switch a.Rule {
		case rules.PoolSpace:
			if a.Scope != Shared || len(a.Nodes) != 2 || a.Title != "Storage pool nas is 90% full" {
				t.Errorf("shared pool alert: %+v", a)
			}
		case rules.PoolInactive:
			if a.Node != "b" || !strings.Contains(a.Detail, "nas.lan:/iso") {
				t.Errorf("inactive pool alert: %+v", a)
			}
		}
	}
	if n := len(h.e.Overview("b").Alerts); n != 2 {
		t.Errorf("node b should see both: %d", n)
	}
}

func TestMaintenanceAndSilence(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Warning, true)
	down := node("a", 5, 20)
	down.Status, down.Since = "error", h.now.Add(-time.Hour)
	h.f.nodes = []vd.Node{down, node("b", 5, 20)}
	h.f.maint["a"] = true
	if got := h.tick(0); len(got) != 0 {
		t.Fatalf("node in maintenance alerted: %s", titles(got))
	}
	if a := h.open(); len(a) != 1 || a[0].Muted == nil || a[0].Muted.Reason != "maintenance" {
		t.Fatalf("should show as muted: %+v", a)
	}
	// Maintenance ended but the node is still down: now it's news.
	h.f.maint["a"] = false
	if got := h.tick(30 * time.Second); len(got) != 1 {
		t.Fatalf("not sent after maintenance: %s", titles(got))
	}

	// Silence node b; its problem stays quiet until the silence ends.
	if _, err := h.e.AddSilence(SilenceRequest{Node: "b", Minutes: 60}, "Roger"); err != nil {
		t.Fatal(err)
	}
	r := rules.Default(rules.NodeCPU)
	r.For = 0
	_, _ = h.e.SetRule(r)
	h.f.nodes[1] = node("b", 99, 20)
	if got := h.tick(30 * time.Second); len(got) != 0 {
		t.Fatalf("silenced node alerted: %s", titles(got))
	}
	if got := h.tick(61 * time.Minute); titles(got) != "firing:High CPU use on b" {
		t.Fatalf("after the silence: %q", titles(got))
	}
}

func TestTaskFailedAndDismiss(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Warning, true)
	h.f.nodes = []vd.Node{node("a", 5, 20)}
	h.f.jobs = []vd.Job{{ID: "job-1", Node: "a", Title: "old", Status: "failed"}}
	if got := h.tick(0); len(got) != 0 {
		t.Fatalf("a task that failed before the plugin started alerted: %s", titles(got))
	}
	h.f.jobs = append(h.f.jobs, vd.Job{ID: "job-2", Node: "a", Title: "Migrate test: a → b", Status: "failed", Error: "unsupported configuration", User: "Roger"})
	got := h.tick(30 * time.Second)
	if titles(got) != "firing:Task failed: Migrate test: a → b" {
		t.Fatalf("got %q", titles(got))
	}
	if got := h.tick(30 * time.Second); len(got) != 0 || len(h.open()) != 1 {
		t.Fatal("a failed task should alert once and stay open")
	}
	id := h.open()[0].ID
	if err := h.e.Dismiss(context.Background(), id, "Roger"); err != nil {
		t.Fatal(err)
	}
	if len(h.open()) != 0 || h.e.History("", 0)[0].ResolvedNote != "Dismissed by Roger" {
		t.Fatal("dismiss")
	}
	if got := h.tick(30 * time.Second); len(got) != 0 {
		t.Fatalf("dismissed task came back: %s", titles(got))
	}
}

func TestRemindersAndAck(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Warning, true)
	if _, err := h.e.SetSettings(Settings{RemindMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	h.f.nodes = []vd.Node{node("a", 5, 20)}
	h.pausedVM()
	h.tick(0)
	if got := h.tick(61 * time.Minute); titles(got) != "reminder:VM web is paused on a" {
		t.Fatalf("reminder: %q", titles(got))
	}
	if _, err := h.e.Ack(h.open()[0].ID, "Roger", true); err != nil {
		t.Fatal(err)
	}
	if got := h.tick(61 * time.Minute); len(got) != 0 {
		t.Fatalf("acknowledged alert reminded: %s", titles(got))
	}
}

func TestPersistence(t *testing.T) {
	dir := t.TempDir()
	h := newHarness(t, dir)
	h.addChannel(rules.Warning, true)
	h.f.nodes = []vd.Node{node("a", 5, 20)}
	h.pausedVM()
	if got := h.tick(0); len(got) != 1 {
		t.Fatal("not sent")
	}
	h.e.mu.Lock()
	h.e.saveState()
	_ = h.e.saveConfig()
	h.e.mu.Unlock()

	h.e = h.engine(dir) // a restart
	if got := h.tick(30 * time.Second); len(got) != 0 {
		t.Fatalf("sent again after a restart: %s", titles(got))
	}
	if len(h.open()) != 1 || len(h.e.Channels().Channels) != 1 {
		t.Fatal("state or channels lost")
	}
}

func TestRuleOffResolvesQuietly(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Warning, true)
	h.f.nodes = []vd.Node{node("a", 5, 20)}
	h.pausedVM()
	h.tick(0)
	r := rules.Default(rules.VMPaused)
	r.Enabled = false
	_, _ = h.e.SetRule(r)
	if got := h.tick(30 * time.Second); len(got) != 0 || len(h.open()) != 0 {
		t.Fatalf("turning a rule off: sent %s, open %d", titles(got), len(h.open()))
	}
}

func TestParseDF(t *testing.T) {
	out := `Filesystem       1-blocks        Used   Available Capacity Mounted on
/dev/nvme0n1p3 510770802688 459693719552 50000000000      91% /home
/dev/nvme0n1p3 510770802688 459693719552 50000000000      91% /
/dev/nvme0n1p2   1020702720   300000000   650000000      32% /boot
/dev/sda1      1000000000      0      0       0% /mnt/my disk
`
	got := ParseDF(out)
	if len(got) != 3 || got[0].Mount != "/" || got[2].Mount != "/mnt/my disk" {
		t.Fatalf("%+v", got)
	}
	if p := got[0].UsedPct(); p < 90 || p > 91 {
		t.Errorf("used %.1f%%", p)
	}
}

func note(id, kind, sev, vm string, first time.Time) vd.Notification {
	n := vd.Notification{ID: id, Kind: kind, Severity: sev, Node: "a", Title: "VM " + vm + " didn't start at boot",
		Message: "Cannot access storage file", FirstSeen: first, LastSeen: first, Count: 1, State: "open"}
	n.Subject.Type, n.Subject.Name = "vm", vm
	return n
}

func TestVirtdockNotifications(t *testing.T) {
	h := newHarness(t, "")
	h.addChannel(rules.Warning, true)
	h.f.nodes = []vd.Node{node("a", 5, 20)}
	h.f.nodes[0].Name = "virt2"
	h.f.notes = []vd.Notification{note("old", "vm-autostart", "error", "before", h.now.Add(-time.Hour))}
	if got := h.tick(0); len(got) != 0 {
		t.Fatalf("a notification open before the plugin started was sent: %s", titles(got))
	}
	h.f.notes = append(h.f.notes,
		note("n1", "vm-autostart", "error", "alpine", h.now.Add(10*time.Second)),
		note("t1", "task-failed", "warning", "x", h.now.Add(10*time.Second)),
		note("u1", "node-unreachable", "error", "x", h.now.Add(10*time.Second)),
		note("ign", "vm-crashed", "error", "test-1", h.now.Add(10*time.Second)))
	r := rules.Default(rules.VirtdockNotifications)
	r.Ignore = []string{"test-*"}
	if _, err := h.e.SetRule(r); err != nil {
		t.Fatal(err)
	}
	got := h.tick(30 * time.Second)
	if titles(got) != "firing:VM alpine didn't start at boot on virt2" {
		t.Fatalf("sent %q", titles(got))
	}
	a := h.open()[0]
	if a.Severity != rules.Critical || a.Subject != "alpine" || a.Detail != "Cannot access storage file" || !a.Event {
		t.Fatalf("alert %+v", a)
	}

	// It doesn't expire after a day while virtdock still shows it, and
	// a failed read of the list doesn't close it.
	h.tick(25 * time.Hour)
	h.f.notesErr = true
	h.tick(30 * time.Second)
	h.f.notesErr = false
	if len(h.open()) != 1 {
		t.Fatalf("alert closed while still open in virtdock: %+v", h.open())
	}

	// Dismissed in virtdock's bell: the alert closes, quietly.
	h.f.mu.Lock()
	h.f.notes[1].State, h.f.notes[1].DismissedBy = "dismissed", "Roger"
	h.f.mu.Unlock()
	if got := h.tick(30 * time.Second); len(got) != 0 || len(h.open()) != 0 {
		t.Fatalf("sent %s, open %+v", titles(got), h.open())
	}
	if n := h.e.History("", 0)[0].ResolvedNote; n != "Dismissed in virtdock by Roger" {
		t.Fatalf("note %q", n)
	}

	// It happens again: virtdock reopens it with a new first-seen time.
	h.f.mu.Lock()
	h.f.notes[1] = note("n1", "vm-autostart", "error", "alpine", h.now.Add(10*time.Second))
	h.f.mu.Unlock()
	if got := h.tick(30 * time.Second); titles(got) != "firing:VM alpine didn't start at boot on virt2" {
		t.Fatalf("reopened: %q", titles(got))
	}
}

func TestDismissForwardedAlert(t *testing.T) {
	h := newHarness(t, "")
	h.f.nodes = []vd.Node{node("a", 5, 20)}
	h.tick(0)
	h.f.notes = []vd.Notification{note("n1", "vm-crashed", "warning", "web", h.now.Add(time.Second))}
	h.tick(30 * time.Second)
	if a := h.open(); len(a) != 1 || a[0].Severity != rules.Warning {
		t.Fatalf("%+v", a)
	}
	id := h.open()[0].ID

	h.f.dismissErr = errors.New("connection refused")
	if err := h.e.Dismiss(context.Background(), id, "Roger"); err == nil || len(h.open()) != 1 {
		t.Fatal("a dismissal virtdock didn't take must leave the alert open")
	}
	h.f.dismissErr = nil
	if err := h.e.Dismiss(context.Background(), id, "Roger"); err != nil {
		t.Fatal(err)
	}
	if len(h.open()) != 0 || strings.Join(h.f.dismissed, ",") != "n1 by Roger" {
		t.Fatalf("open %+v, dismissed in virtdock %v", h.open(), h.f.dismissed)
	}
	if got := h.tick(30 * time.Second); len(got) != 0 || len(h.open()) != 0 {
		t.Fatal("came back after dismissal")
	}
}

func TestOldVirtdockWithoutNotifications(t *testing.T) {
	h := newHarness(t, "")
	h.f.nodes = []vd.Node{node("a", 5, 20)}
	h.tick(0)
	h.f.notes = []vd.Notification{note("n1", "vm-crashed", "error", "web", h.now.Add(time.Second))}
	h.tick(30 * time.Second)
	h.f.oldVD = true // e.g. virtdock downgraded
	h.tick(30 * time.Second)
	if len(h.open()) != 1 {
		t.Fatal("no data from virtdock must not close the alert")
	}
}

func TestSavedRulesMigrated(t *testing.T) {
	dir := t.TempDir()
	store := kv.NewFiles(dir)
	if err := store.Put(context.Background(), configKey, config{Rules: []rules.Rule{
		{ID: rules.VMCrashed, Enabled: false, Severity: rules.Critical},
		{ID: rules.VMAutostart, Enabled: true, Severity: rules.Warning, For: 10},
	}}); err != nil {
		t.Fatal(err)
	}
	newHarness(t, dir)
	var saved config
	if _, err := store.Get(context.Background(), configKey, &saved); err != nil {
		t.Fatal(err)
	}
	for _, r := range saved.Rules {
		switch r.ID {
		case rules.VMCrashed:
			t.Fatal("vm-crashed still saved")
		case rules.VMAutostart:
			if r.For != 3 {
				t.Fatalf("autostart delay %d", r.For)
			}
		case rules.VirtdockNotifications:
			if r.Enabled {
				t.Fatal("turned-off crash alerts should stay off")
			}
		}
	}
}
