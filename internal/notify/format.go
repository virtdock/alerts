package notify

import (
	"fmt"
	"strings"
	"time"

	"github.com/virtdock/alerts/internal/rules"
)

// prefix is the word in front of an item's title.
func (it Item) prefix() string {
	switch it.Status {
	case Resolved:
		return "Resolved"
	case Reminder:
		return "Still open"
	case Test:
		return "Test"
	}
	if it.Severity == rules.Critical {
		if it.Escalated {
			return "Now critical"
		}
		return "Critical"
	}
	return "Warning"
}

func (it Item) emoji() string {
	switch it.Status {
	case Resolved:
		return "✅"
	case Test:
		return "🔔"
	}
	if it.Severity == rules.Critical {
		return "🔴"
	}
	return "🟠"
}

// when says how long the problem lasted, e.g. "for 12 min".
func (it Item) when(now time.Time) string {
	if it.Started.IsZero() || it.Status == Test {
		return ""
	}
	if it.Status == Resolved && !it.Resolved.IsZero() {
		return "lasted " + Dur(it.Resolved.Sub(it.Started))
	}
	d := now.Sub(it.Started)
	if d < time.Minute {
		return "just now"
	}
	return "for " + Dur(d)
}

// meta is the small print below an item: node, duration.
func (it Item) meta(now time.Time) string {
	var parts []string
	if it.NodeName != "" {
		parts = append(parts, it.NodeName)
	}
	if w := it.when(now); w != "" {
		parts = append(parts, w)
	}
	return strings.Join(parts, " · ")
}

// Dur is a duration for people: "45 s", "12 min", "3 h 5 min", "2 d 4 h".
func Dur(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		h, m := int(d.Hours()), int(d.Minutes())%60
		if m == 0 {
			return fmt.Sprintf("%d h", h)
		}
		return fmt.Sprintf("%d h %d min", h, m)
	}
	days, h := int(d.Hours())/24, int(d.Hours())%24
	if h == 0 {
		return fmt.Sprintf("%d d", days)
	}
	return fmt.Sprintf("%d d %d h", days, h)
}

// Title is a one-line summary of the message, for subjects and push titles.
func (m Message) Title() string {
	if len(m.Items) == 1 {
		it := m.Items[0]
		return it.prefix() + ": " + it.Title
	}
	var firing, resolved, reminders int
	for _, it := range m.Items {
		switch it.Status {
		case Resolved:
			resolved++
		case Reminder:
			reminders++
		default:
			firing++
		}
	}
	var parts []string
	if firing > 0 {
		parts = append(parts, plural(firing, "new alert", "new alerts"))
	}
	if reminders > 0 {
		parts = append(parts, plural(reminders, "alert still open", "alerts still open"))
	}
	if resolved > 0 {
		parts = append(parts, fmt.Sprintf("%d resolved", resolved))
	}
	return "virtdock: " + strings.Join(parts, ", ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Highest is the most severe firing item, for priorities and colours;
// "" when everything is resolved.
func (m Message) Highest() rules.Severity {
	var s rules.Severity
	for _, it := range m.Items {
		if it.Status != Resolved && it.Severity.Rank() > s.Rank() {
			s = it.Severity
		}
	}
	return s
}

// Text renders the message as plain text, one block per item. With
// single, a message of one item leaves out its title (shown elsewhere).
func (m Message) Text(single bool) string {
	var b strings.Builder
	for i, it := range m.Items {
		if i > 0 {
			b.WriteString("\n\n")
		}
		if !single || len(m.Items) != 1 {
			fmt.Fprintf(&b, "%s %s: %s\n", it.emoji(), it.prefix(), it.Title)
		}
		if it.Detail != "" {
			b.WriteString(it.Detail)
			b.WriteString("\n")
		}
		b.WriteString(it.meta(m.Now))
	}
	return strings.TrimSpace(b.String())
}
