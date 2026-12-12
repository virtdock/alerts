package engine

import (
	"bufio"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/virtdock/alerts/internal/rules"
	"github.com/virtdock/alerts/internal/vd"
)

// Snapshot is what the plugin knows about the cluster at one moment.
type Snapshot struct {
	Now   time.Time
	Nodes []vd.Node
	// Domains, Pools and FS hold only nodes whose data is current; a node
	// that's missing wasn't checked, so its alerts stay as they are.
	Domains map[string][]vd.Domain
	Pools   map[string][]vd.Pool
	FS      map[string][]FS
	// Running are virtdock's running jobs; Failed the ones that failed
	// since the last look.
	Running []vd.Job
	Failed  []vd.Job
	// Notifications are virtdock's open notifications that are news (not
	// open already when the plugin started). NotificationsOK says the list
	// was read; then OpenNotifications holds the noteKey of every open one,
	// and DismissedBy who dismissed the ones that aren't.
	Notifications     []vd.Notification
	NotificationsOK   bool
	OpenNotifications map[string]bool
	DismissedBy       map[string]string
}

// FS is a filesystem of a node, from df.
type FS struct {
	Device string `json:"device"`
	Mount  string `json:"mount"`
	Size   uint64 `json:"size"`
	Used   uint64 `json:"used"`
	Avail  uint64 `json:"avail"`
}

// Obs is a problem seen in a snapshot.
type Obs struct {
	Key      string
	Rule     string
	Scope    string // node ID, or "shared" for pools on several nodes
	Severity rules.Severity
	Node     string
	NodeName string
	Nodes    []string
	Subject  string
	Title    string
	Detail   string
	Value    float64
	// Since is when the problem started, when known (zero: now).
	Since time.Time
	Event bool
}

// Shared is the scope of alerts about storage several nodes share.
const Shared = "shared"

func scopeKey(rule, scope string) string { return rule + "|" + scope }

// DFCommand lists a node's local filesystems with sizes in bytes.
const DFCommand = "LC_ALL=C df -P -l -B1 -x tmpfs -x devtmpfs -x squashfs -x overlay -x efivarfs 2>/dev/null || true"

// ParseDF reads DFCommand's output. Filesystems mounted more than once
// (btrfs subvolumes on Fedora) are listed once, under the shortest mount
// point.
func ParseDF(out string) []FS {
	var list []FS
	byDev := map[string]int{}
	sc := bufio.NewScanner(strings.NewReader(out))
	first := true
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if first {
			first = false
			if len(f) > 0 && f[0] == "Filesystem" {
				continue
			}
		}
		if len(f) < 6 {
			continue
		}
		size, e1 := strconv.ParseUint(f[1], 10, 64)
		used, e2 := strconv.ParseUint(f[2], 10, 64)
		avail, e3 := strconv.ParseUint(f[3], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil || size == 0 {
			continue
		}
		fs := FS{Device: f[0], Mount: strings.Join(f[5:], " "), Size: size, Used: used, Avail: avail}
		if i, ok := byDev[fs.Device]; ok {
			if len(fs.Mount) < len(list[i].Mount) {
				list[i] = fs
			}
			continue
		}
		byDev[fs.Device] = len(list)
		list = append(list, fs)
	}
	return list
}

// UsedPct is how full the filesystem is, as df counts it (space reserved
// for root counts as used).
func (f FS) UsedPct() float64 {
	if f.Used+f.Avail == 0 {
		return 0
	}
	return float64(f.Used) * 100 / float64(f.Used+f.Avail)
}

func gib(b uint64) string {
	g := float64(b) / (1 << 30)
	switch {
	case g >= 1024:
		return fmt.Sprintf("%.1f TiB", g/1024)
	case g >= 10:
		return fmt.Sprintf("%.0f GiB", g)
	}
	return fmt.Sprintf("%.1f GiB", g)
}

func pct(v float64) string { return strconv.FormatFloat(v, 'f', 0, 64) + "%" }

// Evaluate finds the problems in a snapshot. checked holds the rule and
// scope pairs that were looked at: an alert whose pair isn't in it is left
// alone, rather than resolved for lack of data.
func Evaluate(s Snapshot, rs []rules.Rule) (obs []Obs, checked map[string]bool) {
	checked = map[string]bool{}
	byID := map[string]vd.Node{}
	for _, n := range s.Nodes {
		byID[n.ID] = n
	}
	// VMs running anywhere, so an autostart VM that moved isn't missed.
	runningVM := map[string]bool{}
	for _, doms := range s.Domains {
		for _, d := range doms {
			if d.State == "running" || d.State == "paused" {
				runningVM[d.UUID] = true
			}
		}
	}

	for _, r := range rs {
		if !r.Enabled {
			continue
		}
		switch r.ID {
		case rules.NodeOffline, rules.NodeCPU, rules.NodeMemory, rules.NodeOvercommit:
			for _, n := range s.Nodes {
				if !r.AppliesTo(n.ID) {
					continue
				}
				if o, ok := nodeRule(r, n); ok {
					obs = append(obs, o)
				}
				if r.ID == rules.NodeOffline || (n.Online() && n.Latest != nil) {
					checked[scopeKey(r.ID, n.ID)] = true
				}
			}
		case rules.HostDisk:
			for _, n := range s.Nodes {
				list, ok := s.FS[n.ID]
				if !r.AppliesTo(n.ID) || !ok {
					continue
				}
				checked[scopeKey(r.ID, n.ID)] = true
				for _, fs := range list {
					if r.Ignores(fs.Mount) {
						continue
					}
					v := fs.UsedPct()
					lvl := r.Level(v)
					if lvl == "" {
						continue
					}
					obs = append(obs, Obs{
						Key: scopeKey(r.ID, n.ID) + "|" + fs.Mount, Rule: r.ID, Scope: n.ID, Severity: lvl,
						Node: n.ID, NodeName: n.Name, Subject: fs.Mount, Value: v,
						Title:  fmt.Sprintf("Disk %s on %s is %s full", fs.Mount, n.Name, pct(v)),
						Detail: fmt.Sprintf("%s free of %s (limit %s). Device %s.", gib(fs.Avail), gib(fs.Size), pct(r.Limit(lvl)), fs.Device),
					})
				}
			}
		case rules.PoolSpace:
			obs = append(obs, poolSpace(r, s, byID, checked)...)
		case rules.PoolInactive:
			for _, n := range s.Nodes {
				pools, ok := s.Pools[n.ID]
				if !r.AppliesTo(n.ID) || !ok {
					continue
				}
				checked[scopeKey(r.ID, n.ID)] = true
				for _, p := range pools {
					if !p.Autostart || p.Active || r.Ignores(p.Name) {
						continue
					}
					detail := "It's set to start with the node, but isn't active. VMs with disks on it can't start."
					if p.Source != "" {
						detail = fmt.Sprintf("It's set to start with the node, but isn't active: is %s reachable? VMs with disks on it can't start.", p.Source)
					}
					obs = append(obs, Obs{
						Key: scopeKey(r.ID, n.ID) + "|" + p.Name, Rule: r.ID, Scope: n.ID, Severity: r.Severity,
						Node: n.ID, NodeName: n.Name, Subject: p.Name,
						Title: fmt.Sprintf("Storage pool %s is inactive on %s", p.Name, n.Name), Detail: detail,
					})
				}
			}
		case rules.VMPaused, rules.VMAutostart:
			for _, n := range s.Nodes {
				doms, ok := s.Domains[n.ID]
				if !r.AppliesTo(n.ID) || !ok {
					continue
				}
				checked[scopeKey(r.ID, n.ID)] = true
				for _, d := range doms {
					if r.Ignores(d.Name) {
						continue
					}
					if o, ok := vmRule(r, n, d, s.Running, runningVM); ok {
						obs = append(obs, o)
					}
				}
			}
		case rules.VirtdockNotifications:
			for _, n := range s.Notifications {
				if o, ok := notificationObs(r, n, byID); ok {
					obs = append(obs, o)
				}
			}
		case rules.TaskFailed:
			for _, j := range s.Failed {
				if j.Node != "" && !r.AppliesTo(j.Node) {
					continue
				}
				o := Obs{
					Key: scopeKey(r.ID, j.ID) + "|" + strconv.FormatInt(j.Started.Unix(), 10), Rule: r.ID, Scope: j.Node,
					Severity: r.Severity, Node: j.Node, Subject: j.Title, Event: true, Since: j.Finished,
					Title: "Task failed: " + j.Title, Detail: j.Error,
				}
				if j.User != "" {
					o.Detail = strings.TrimSpace(j.Error + " (started by " + j.User + ")")
				}
				if n, ok := byID[j.Node]; ok {
					o.NodeName = n.Name
				}
				obs = append(obs, o)
			}
		}
	}
	return obs, checked
}

// noteKey names one occurrence of a notification: one that's dismissed and
// happens again gets a new first-seen time, so a new alert.
func noteKey(n vd.Notification) string {
	return n.ID + "|" + strconv.FormatInt(n.FirstSeen.Unix(), 10)
}

// noteAlertPrefix starts the keys of alerts forwarded from virtdock's bell.
const noteAlertPrefix = rules.VirtdockNotifications + "|"

// notForwarded are the kinds other rules already cover.
var notForwarded = map[string]string{
	"task-failed":      rules.TaskFailed,
	"node-unreachable": rules.NodeOffline,
}

func notificationObs(r rules.Rule, n vd.Notification, byID map[string]vd.Node) (Obs, bool) {
	if _, covered := notForwarded[n.Kind]; covered {
		return Obs{}, false
	}
	if n.Node != "" && !r.AppliesTo(n.Node) || r.Ignores(n.Subject.Name) {
		return Obs{}, false
	}
	o := Obs{
		Key: noteAlertPrefix + noteKey(n), Rule: r.ID, Scope: n.Node, Severity: rules.Warning,
		Node: n.Node, Subject: n.Subject.Name, Title: n.Title, Detail: n.Message, Event: true, Since: n.FirstSeen,
	}
	if n.Severity == "error" {
		o.Severity = r.Severity
	}
	if nd, ok := byID[n.Node]; ok {
		o.NodeName = nd.Name
		// Say where, like the other alerts do.
		if !hasWord(o.Title, nd.Name) && !hasWord(o.Title, n.Node) {
			o.Title += " on " + nd.Name
		}
	}
	if n.Count > 1 {
		o.Detail = strings.TrimSpace(fmt.Sprintf("%s (%d times)", o.Detail, n.Count))
	}
	return o, true
}

// hasWord reports whether s contains w as a whole word.
func hasWord(s, w string) bool {
	return w != "" && regexp.MustCompile(`(^|\W)`+regexp.QuoteMeta(w)+`($|\W)`).MatchString(s)
}

func nodeRule(r rules.Rule, n vd.Node) (Obs, bool) {
	o := Obs{Key: scopeKey(r.ID, n.ID), Rule: r.ID, Scope: n.ID, Node: n.ID, NodeName: n.Name, Subject: n.Name}
	if r.ID == rules.NodeOffline {
		if n.Online() {
			return o, false
		}
		o.Severity, o.Since = r.Severity, n.Since
		o.Title = n.Name + " is unreachable"
		o.Detail = "virtdock can't connect to the node."
		if n.Error != "" {
			o.Detail = "virtdock can't connect to the node: " + n.Error
		}
		return o, true
	}
	if !n.Online() || n.Latest == nil {
		return o, false
	}
	var total uint64
	switch r.ID {
	case rules.NodeCPU:
		o.Value = n.Latest.CPU
		o.Title = fmt.Sprintf("High CPU use on %s", n.Name)
	case rules.NodeMemory:
		o.Value = n.Latest.Mem
		o.Title = fmt.Sprintf("High memory use on %s", n.Name)
	case rules.NodeOvercommit:
		if total = n.MemTotal(); total == 0 {
			return o, false
		}
		o.Value = float64(n.Domains.MemAssigned) * 100 / float64(total)
		o.Title = fmt.Sprintf("Memory overcommitted on %s", n.Name)
	}
	o.Severity = r.Level(o.Value)
	if o.Severity == "" {
		return o, false
	}
	limit := pct(r.Limit(o.Severity))
	switch r.ID {
	case rules.NodeCPU:
		o.Detail = fmt.Sprintf("The processors are %s busy (limit %s).", pct(o.Value), limit)
	case rules.NodeMemory:
		o.Detail = fmt.Sprintf("%s of the memory is in use (limit %s).", pct(o.Value), limit)
	case rules.NodeOvercommit:
		o.Detail = fmt.Sprintf("Running VMs have %s of the node's %s (%s, limit %s).", gib(n.Domains.MemAssigned), gib(total), pct(o.Value), limit)
	}
	return o, true
}

func vmRule(r rules.Rule, n vd.Node, d vd.Domain, jobs []vd.Job, runningVM map[string]bool) (Obs, bool) {
	o := Obs{Key: scopeKey(r.ID, n.ID) + "|" + d.Name, Rule: r.ID, Scope: n.ID, Severity: r.Severity,
		Node: n.ID, NodeName: n.Name, Subject: d.Name}
	switch r.ID {
	case rules.VMPaused:
		if d.State != "paused" || migrating(jobs, n.ID, d.Name) {
			return o, false
		}
		o.Title = fmt.Sprintf("VM %s is paused on %s", d.Name, n.Name)
		o.Detail = "libvirt pauses a VM when its disk is full or can't be reached. If someone paused it on purpose, resume it or add it to the rule's ignore list."
	case rules.VMAutostart:
		if !d.Autostart || d.State != "shutoff" || runningVM[d.UUID] {
			return o, false
		}
		o.Title = fmt.Sprintf("VM %s isn't running on %s", d.Name, n.Name)
		o.Detail = "It's set to start with the node, but is shut off. Start it, or turn off its autostart."
	default:
		return o, false
	}
	return o, true
}

// migrating reports whether a VM is being migrated (it's paused meanwhile
// when its disks are copied).
func migrating(jobs []vd.Job, node, vm string) bool {
	return slices.ContainsFunc(jobs, func(j vd.Job) bool {
		return j.Kind == "migrate" && j.Node == node && strings.HasPrefix(j.Title, "Migrate "+vm+":")
	})
}

func poolSpace(r rules.Rule, s Snapshot, byID map[string]vd.Node, checked map[string]bool) []Obs {
	type group struct {
		pool  vd.Pool
		nodes []string
	}
	groups := map[string]*group{}
	var order []string
	for _, n := range s.Nodes {
		pools, ok := s.Pools[n.ID]
		if !r.AppliesTo(n.ID) || !ok {
			continue
		}
		checked[scopeKey(r.ID, n.ID)] = true
		checked[scopeKey(r.ID, Shared)] = true
		for _, p := range pools {
			if !p.Active || p.Capacity == 0 || r.Ignores(p.Name) {
				continue
			}
			k := n.ID + "|" + p.Name
			if p.Source != "" {
				k = Shared + "|" + p.Type + ":" + p.Source
			}
			g, ok := groups[k]
			if !ok {
				g = &group{pool: p}
				groups[k] = g
				order = append(order, k)
			}
			g.nodes = append(g.nodes, n.ID)
		}
	}
	var out []Obs
	for _, k := range order {
		g := groups[k]
		p := g.pool
		free := min(p.Available, p.Capacity)
		v := float64(p.Capacity-free) * 100 / float64(p.Capacity)
		lvl := r.Level(v)
		if lvl == "" {
			continue
		}
		names := make([]string, len(g.nodes))
		for i, id := range g.nodes {
			names[i] = byID[id].Name
		}
		o := Obs{Rule: r.ID, Severity: lvl, Subject: p.Name, Value: v, Node: g.nodes[0], NodeName: names[0],
			Detail: fmt.Sprintf("%s free of %s (limit %s). When it's full, VMs writing to it are paused.", gib(free), gib(p.Capacity), pct(r.Limit(lvl)))}
		if strings.HasPrefix(k, Shared+"|") {
			o.Key, o.Scope = scopeKey(r.ID, Shared)+"|"+strings.TrimPrefix(k, Shared+"|"), Shared
			o.Nodes = g.nodes
			o.Title = fmt.Sprintf("Storage pool %s is %s full", p.Name, pct(v))
			o.Detail = fmt.Sprintf("%s Shared by %s (%s).", o.Detail, strings.Join(names, ", "), p.Source)
		} else {
			o.Key, o.Scope = scopeKey(r.ID, g.nodes[0])+"|"+p.Name, g.nodes[0]
			o.Title = fmt.Sprintf("Storage pool %s on %s is %s full", p.Name, names[0], pct(v))
		}
		out = append(out, o)
	}
	return out
}
