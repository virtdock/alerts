package rules

import (
	"slices"
	"testing"
)

func find(rs []Rule, id string) (Rule, bool) {
	i := slices.IndexFunc(rs, func(r Rule) bool { return r.ID == id })
	if i < 0 {
		return Rule{}, false
	}
	return rs[i], true
}

func TestNewRuleDefaults(t *testing.T) {
	d, ok := Lookup(VirtdockNotifications)
	if !ok || d.Category != "virtdock" || d.Kind != Event || !d.Defaults.Enabled || d.Defaults.Severity != Critical {
		t.Fatalf("%+v", d)
	}
	if Default(VMAutostart).For != 3 {
		t.Fatal("autostart alerts should wait 3 minutes")
	}
	if _, ok := Lookup(VMCrashed); ok {
		t.Fatal("vm-crashed is retired")
	}
	if out, changed := Complete(nil); changed || len(out) != len(Defs) {
		t.Fatal("fresh install")
	}
}

func TestCompleteMigratesAutostartDelay(t *testing.T) {
	out, changed := Complete([]Rule{{ID: VMAutostart, Enabled: true, Severity: Warning, For: 10}})
	if r, _ := find(out, VMAutostart); r.For != 3 || !changed {
		t.Fatalf("old default: %+v %v", r, changed)
	}
	out, changed = Complete([]Rule{{ID: VMAutostart, Enabled: true, Severity: Warning, For: 5}})
	if r, _ := find(out, VMAutostart); r.For != 5 || changed {
		t.Fatalf("chosen value: %+v %v", r, changed)
	}
}

func TestCompleteRetiresVMCrashed(t *testing.T) {
	out, changed := Complete([]Rule{{ID: VMCrashed, Enabled: false, Severity: Warning, Ignore: []string{"test-*"}, Nodes: []string{"a"}}})
	if _, ok := find(out, VMCrashed); ok || !changed {
		t.Fatal("vm-crashed should be gone, and the change saved")
	}
	r, _ := find(out, VirtdockNotifications)
	if r.Enabled || r.Severity != Warning || !slices.Equal(r.Ignore, []string{"test-*"}) || !slices.Equal(r.Nodes, []string{"a"}) {
		t.Fatalf("settings not carried over: %+v", r)
	}
	// Once the new rule is saved, it wins.
	out, _ = Complete([]Rule{{ID: VMCrashed, Enabled: false}, {ID: VirtdockNotifications, Enabled: true, Severity: Critical}})
	if r, _ := find(out, VirtdockNotifications); !r.Enabled {
		t.Fatalf("saved rule lost: %+v", r)
	}
}
