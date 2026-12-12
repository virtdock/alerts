// Package rules describes what the plugin watches: the built-in rule
// types, and the user's settings for each.
package rules

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

type Severity string

const (
	Warning  Severity = "warning"
	Critical Severity = "critical"
)

// Rank orders severities; unknown ones rank lowest.
func (s Severity) Rank() int {
	switch s {
	case Critical:
		return 2
	case Warning:
		return 1
	}
	return 0
}

// Kinds of rules.
const (
	Threshold = "threshold" // a value above a warning and/or critical limit
	State     = "state"     // something is in a bad state
	Event     = "event"     // something happened once
)

// Rule IDs.
const (
	NodeOffline    = "node-offline"
	NodeCPU        = "node-cpu"
	NodeMemory     = "node-memory"
	NodeOvercommit = "node-overcommit"
	HostDisk       = "host-disk"
	PoolSpace      = "pool-space"
	PoolInactive   = "pool-inactive"
	// VMCrashed was a rule of its own; crashes now come through
	// VirtdockNotifications. Kept to carry saved settings over.
	VMCrashed   = "vm-crashed"
	VMPaused    = "vm-paused"
	VMAutostart = "vm-autostart"
	TaskFailed  = "task-failed"
	// VirtdockNotifications forwards the problems virtdock shows in its bell.
	VirtdockNotifications = "virtdock-notifications"
)

// Def is a built-in rule type, as the UI shows it.
type Def struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"` // Nodes, Storage, VMs, Tasks
	Kind        string `json:"kind"`
	Unit        string `json:"unit,omitempty"`
	// Subject is what one alert is about: node, filesystem, pool, vm, task.
	Subject string `json:"subject"`
	// IgnoreHint explains the ignore list; empty when the rule has none.
	IgnoreHint string `json:"ignoreHint,omitempty"`
	// NeedsExec: only for nodes virtdock reaches over SSH (or the local host).
	NeedsExec bool `json:"needsExec,omitempty"`
	Defaults  Rule `json:"defaults"`
}

// Rule is the user's settings for one rule type.
type Rule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
	// Warn and Crit are the limits of a threshold rule; nil means that
	// level is not used.
	Warn *float64 `json:"warn,omitempty"`
	Crit *float64 `json:"crit,omitempty"`
	// Severity of a state or event rule.
	Severity Severity `json:"severity,omitempty"`
	// For is how many minutes the problem must last before it alerts.
	For int `json:"for"`
	// Nodes limits the rule to these node IDs; empty means all nodes.
	Nodes []string `json:"nodes,omitempty"`
	// Ignore lists names (shell patterns like "test-*") of VMs, pools or
	// mount points the rule leaves alone.
	Ignore []string `json:"ignore,omitempty"`
}

func f(v float64) *float64 { return &v }

// Defs are the built-in rules, in the order the UI lists them.
var Defs = []Def{
	{
		ID: NodeOffline, Name: "Node unreachable", Category: "Nodes", Kind: State, Subject: "node",
		Description: "virtdock can't connect to a node: it's down, its network is, or SSH or libvirt stopped.",
		Defaults:    Rule{Enabled: true, Severity: Critical, For: 3},
	},
	{
		ID: NodeCPU, Name: "High CPU use", Category: "Nodes", Kind: Threshold, Unit: "%", Subject: "node",
		Description: "A node's processors are busy for a long time, so its VMs get slow.",
		Defaults:    Rule{Enabled: true, Warn: f(90), For: 15},
	},
	{
		ID: NodeMemory, Name: "High memory use", Category: "Nodes", Kind: Threshold, Unit: "%", Subject: "node",
		Description: "A node is running out of memory (page cache not counted). When it runs out, the kernel kills a VM.",
		Defaults:    Rule{Enabled: true, Warn: f(90), Crit: f(97), For: 5},
	},
	{
		ID: NodeOvercommit, Name: "Memory overcommitted", Category: "Nodes", Kind: Threshold, Unit: "%", Subject: "node",
		Description: "The running VMs on a node have been given more memory than the node has. Fine while the guests don't use it all.",
		Defaults:    Rule{Enabled: true, Warn: f(100), For: 0},
	},
	{
		ID: HostDisk, Name: "Host disk filling up", Category: "Storage", Kind: Threshold, Unit: "%", Subject: "filesystem",
		Description: "A local filesystem of a node (/, /var, …) is getting full. Checked every 5 minutes.",
		IgnoreHint:  "Mount points to leave alone, e.g. /boot/efi",
		NeedsExec:   true,
		Defaults:    Rule{Enabled: true, Warn: f(85), Crit: f(95), For: 0},
	},
	{
		ID: PoolSpace, Name: "Storage pool filling up", Category: "Storage", Kind: Threshold, Unit: "%", Subject: "pool",
		Description: "A libvirt storage pool is getting full. When it's full, VMs writing to it are paused. A pool shared by several nodes (NFS) alerts once.",
		IgnoreHint:  "Pool names to leave alone, e.g. iso",
		Defaults:    Rule{Enabled: true, Warn: f(85), Crit: f(95), For: 0},
	},
	{
		ID: PoolInactive, Name: "Storage pool inactive", Category: "Storage", Kind: State, Subject: "pool",
		Description: "A pool that should start with its node isn't active, for example because the NAS isn't mounted. VMs on it can't start.",
		IgnoreHint:  "Pool names to leave alone",
		Defaults:    Rule{Enabled: true, Severity: Critical, For: 2},
	},
	{
		ID: VMPaused, Name: "VM stuck paused", Category: "VMs", Kind: State, Subject: "vm",
		Description: "A VM is paused for a long time. libvirt pauses VMs whose disk is full or unreachable. Paused during a migration doesn't count.",
		IgnoreHint:  "VM names to leave alone",
		Defaults:    Rule{Enabled: true, Severity: Warning, For: 10},
	},
	{
		ID: VMAutostart, Name: "Autostart VM not running", Category: "VMs", Kind: State, Subject: "vm",
		Description: "A VM set to start with its node is shut off, and isn't running on another node either.",
		IgnoreHint:  "VM names to leave alone",
		Defaults:    Rule{Enabled: true, Severity: Warning, For: autostartFor},
	},
	{
		ID: TaskFailed, Name: "Task failed", Category: "Tasks", Kind: Event, Subject: "task",
		Description: "A migration, download or other virtdock task failed. Stays in the list until dismissed (or for a day).",
		Defaults:    Rule{Enabled: true, Severity: Warning},
	},
	{
		ID: VirtdockNotifications, Name: "virtdock notifications", Category: "virtdock", Kind: Event, Subject: "notification",
		Description: "Problems virtdock found that need attention, as its bell shows them: VMs or storage pools that didn't start at boot, crashed VMs, and similar. " +
			"Failed tasks and unreachable nodes have their own rules. Errors get the severity set here; warnings stay warnings. " +
			"Dismissing the alert dismisses it in virtdock too, for everyone.",
		IgnoreHint: "VM, pool or network names to leave alone",
		Defaults:   Rule{Enabled: true, Severity: Critical},
	},
}

// autostartFor is the default delay of VMAutostart; oldAutostartFor the
// old default, moved to the new one when still saved.
const (
	autostartFor    = 3
	oldAutostartFor = 10
)

// Lookup returns the definition of a rule.
func Lookup(id string) (Def, bool) {
	for _, d := range Defs {
		if d.ID == id {
			return d, true
		}
	}
	return Def{}, false
}

// Default returns a rule's default settings.
func Default(id string) Rule {
	d, _ := Lookup(id)
	r := d.Defaults
	r.ID = id
	if r.Warn != nil {
		r.Warn = f(*r.Warn)
	}
	if r.Crit != nil {
		r.Crit = f(*r.Crit)
	}
	return r
}

// Complete returns settings for every rule: the saved ones, and defaults
// for rules added since. changed reports that saved settings were carried
// over to a newer form (retired rules, old defaults), so they should be
// saved again.
func Complete(saved []Rule) (out []Rule, changed bool) {
	find := func(id string) int { return slices.IndexFunc(saved, func(r Rule) bool { return r.ID == id }) }
	out = make([]Rule, 0, len(Defs))
	for _, d := range Defs {
		i := find(d.ID)
		var r Rule
		switch {
		case i >= 0:
			r = saved[i]
		case d.ID == VirtdockNotifications && find(VMCrashed) >= 0:
			// "VM crashed" became part of this rule: keep what the user set.
			old := saved[find(VMCrashed)]
			r = Default(d.ID)
			r.Enabled, r.Severity, r.Nodes, r.Ignore = old.Enabled, old.Severity, old.Nodes, old.Ignore
			if r.Severity == "" {
				r.Severity = d.Defaults.Severity
			}
		default:
			r = Default(d.ID)
		}
		if d.ID == VMAutostart && i >= 0 && r.For == oldAutostartFor {
			r.For, changed = autostartFor, true
		}
		out = append(out, r)
	}
	if find(VMCrashed) >= 0 {
		changed = true
	}
	return out, changed
}

// Validate checks and tidies settings from the UI.
func (r *Rule) Validate() error {
	d, ok := Lookup(r.ID)
	if !ok {
		return fmt.Errorf("unknown rule %q", r.ID)
	}
	if r.For < 0 || r.For > 24*60 {
		return fmt.Errorf("the time must be between 0 and %d minutes", 24*60)
	}
	switch d.Kind {
	case Threshold:
		r.Severity = ""
		for _, v := range []*float64{r.Warn, r.Crit} {
			if v != nil && (*v <= 0 || *v > 1000) {
				return fmt.Errorf("limits must be between 0 and 1000")
			}
		}
		if r.Warn == nil && r.Crit == nil {
			return fmt.Errorf("set a warning or a critical limit, or turn the rule off")
		}
		if r.Warn != nil && r.Crit != nil && *r.Crit <= *r.Warn {
			return fmt.Errorf("the critical limit must be above the warning limit")
		}
	default:
		r.Warn, r.Crit = nil, nil
		if r.Severity != Warning && r.Severity != Critical {
			return fmt.Errorf("severity must be warning or critical")
		}
		if d.Kind == Event {
			r.For = 0
		}
	}
	var ign []string
	for _, p := range r.Ignore {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, err := path.Match(p, ""); err != nil {
			return fmt.Errorf("bad pattern %q", p)
		}
		ign = append(ign, p)
	}
	if d.IgnoreHint == "" {
		ign = nil
	}
	r.Ignore = ign
	r.Nodes = slices.Compact(slices.Sorted(slices.Values(r.Nodes)))
	return nil
}

// AppliesTo reports whether the rule covers a node.
func (r Rule) AppliesTo(node string) bool {
	return len(r.Nodes) == 0 || slices.Contains(r.Nodes, node)
}

// Ignores reports whether a name is on the rule's ignore list.
func (r Rule) Ignores(name string) bool {
	for _, p := range r.Ignore {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

// Level returns the severity for a value of a threshold rule, or "" when
// the value is below both limits.
func (r Rule) Level(v float64) Severity {
	if r.Crit != nil && v >= *r.Crit {
		return Critical
	}
	if r.Warn != nil && v >= *r.Warn {
		return Warning
	}
	return ""
}

// Limit is the limit a value crossed, for messages.
func (r Rule) Limit(s Severity) float64 {
	if s == Critical && r.Crit != nil {
		return *r.Crit
	}
	if r.Warn != nil {
		return *r.Warn
	}
	if r.Crit != nil {
		return *r.Crit
	}
	return 0
}
