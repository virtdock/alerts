// Package notify sends alerts to the places people read them: ntfy, email,
// Slack, Discord, Telegram or any webhook.
package notify

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/virtdock/alerts/internal/rules"
)

// Channel is somewhere alerts are sent.
type Channel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
	// MinSeverity: warning sends everything, critical only critical alerts.
	MinSeverity  rules.Severity    `json:"minSeverity"`
	SendResolved bool              `json:"sendResolved"`
	Config       map[string]string `json:"config"`

	// Secrets lists the secret fields that are set; only in answers to the
	// UI, which doesn't get their values.
	Secrets []string `json:"secrets,omitempty"`
	// Target summarises where messages go, for the UI.
	Target string `json:"target,omitempty"`

	LastSent    time.Time `json:"lastSent,omitzero"`
	LastError   string    `json:"lastError,omitempty"`
	LastErrorAt time.Time `json:"lastErrorAt,omitzero"`
}

// Field is a setting of a channel type, as the UI's form shows it.
type Field struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Kind        string   `json:"kind"` // text, url, email, number, password, select
	Placeholder string   `json:"placeholder,omitempty"`
	Help        string   `json:"help,omitempty"`
	Default     string   `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Secret      bool     `json:"secret,omitempty"`
}

// Type is a kind of channel.
type Type struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Help        string  `json:"help,omitempty"`
	Fields      []Field `json:"fields"`
}

// Types are the supported channel types, in the order the UI offers them.
var Types = []Type{
	{
		ID: "ntfy", Name: "ntfy", Description: "Push notifications on your phone with the free ntfy app.",
		Help: "Install the ntfy app, subscribe to a topic, and enter the same topic here. On ntfy.sh anyone who knows the topic can read it, so pick something hard to guess, or use your own server with a token.",
		Fields: []Field{
			{Key: "server", Label: "Server", Kind: "url", Default: "https://ntfy.sh", Required: true},
			{Key: "topic", Label: "Topic", Kind: "text", Placeholder: "virtdock-alerts-7f3k2q", Required: true},
			{Key: "token", Label: "Access token", Kind: "password", Secret: true, Help: "Only for servers that need sign-in."},
		},
	},
	{
		ID: "email", Name: "Email", Description: "Mail through your mail provider or your own SMTP server.",
		Help: "Gmail and most providers need an app password instead of your normal one.",
		Fields: []Field{
			{Key: "to", Label: "Send to", Kind: "text", Placeholder: "me@example.com, ops@example.com", Required: true},
			{Key: "host", Label: "SMTP server", Kind: "text", Placeholder: "smtp.example.com", Required: true},
			{Key: "port", Label: "Port", Kind: "number", Default: "587", Required: true},
			{Key: "security", Label: "Encryption", Kind: "select", Default: "starttls", Options: []string{"starttls", "tls", "none"},
				Help: "STARTTLS on port 587, TLS on port 465. \"none\" only for a relay on your own network."},
			{Key: "username", Label: "Username", Kind: "text"},
			{Key: "password", Label: "Password", Kind: "password", Secret: true},
			{Key: "from", Label: "From", Kind: "email", Placeholder: "virtdock@example.com", Required: true},
		},
	},
	{
		ID: "slack", Name: "Slack", Description: "A message in a Slack channel.",
		Help: "In Slack, create an app with an incoming webhook for the channel (api.slack.com/apps → Incoming Webhooks) and paste its URL.",
		Fields: []Field{
			{Key: "url", Label: "Webhook URL", Kind: "url", Placeholder: "https://hooks.slack.com/services/…", Required: true, Secret: true},
		},
	},
	{
		ID: "discord", Name: "Discord", Description: "A message in a Discord channel.",
		Help: "In Discord, open the channel's settings → Integrations → Webhooks → New Webhook, and copy its URL.",
		Fields: []Field{
			{Key: "url", Label: "Webhook URL", Kind: "url", Placeholder: "https://discord.com/api/webhooks/…", Required: true, Secret: true},
		},
	},
	{
		ID: "telegram", Name: "Telegram", Description: "A message from your own Telegram bot.",
		Help: "Create a bot with @BotFather and copy its token. Send your bot a message, then open api.telegram.org/bot<token>/getUpdates to find your chat ID.",
		Fields: []Field{
			{Key: "token", Label: "Bot token", Kind: "password", Placeholder: "123456:ABC-…", Required: true, Secret: true},
			{Key: "chat", Label: "Chat ID", Kind: "text", Placeholder: "123456789", Required: true},
		},
	},
	{
		ID: "webhook", Name: "Webhook", Description: "JSON to any URL, for your own scripts, Home Assistant, n8n and the like.",
		Help: "Each message is a POST with a JSON body listing the alerts; see the README for the format.",
		Fields: []Field{
			{Key: "url", Label: "URL", Kind: "url", Placeholder: "https://example.com/hooks/virtdock", Required: true},
			{Key: "authorization", Label: "Authorization header", Kind: "password", Secret: true, Placeholder: "Bearer …", Help: "Sent as the Authorization header, if set."},
		},
	},
}

// LookupType returns a channel type.
func LookupType(id string) (Type, bool) {
	i := slices.IndexFunc(Types, func(t Type) bool { return t.ID == id })
	if i < 0 {
		return Type{}, false
	}
	return Types[i], true
}

// Masked is the channel as the UI gets it: secrets left out.
func (c Channel) Masked() Channel {
	t, _ := LookupType(c.Type)
	out := c
	out.Config = map[string]string{}
	out.Secrets = nil
	for _, f := range t.Fields {
		v := c.Config[f.Key]
		if f.Secret {
			if v != "" {
				out.Secrets = append(out.Secrets, f.Key)
			}
			continue
		}
		out.Config[f.Key] = v
	}
	out.Target = c.target()
	return out
}

func (c Channel) target() string {
	host := func(s string) string {
		u, err := url.Parse(s)
		if err != nil {
			return ""
		}
		return u.Host
	}
	switch c.Type {
	case "ntfy":
		return strings.TrimSuffix(host(c.Config["server"]), "/") + "/" + c.Config["topic"]
	case "email":
		return c.Config["to"]
	case "slack", "discord", "webhook":
		return host(c.Config["url"])
	case "telegram":
		return "chat " + c.Config["chat"]
	}
	return ""
}

var idRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// Validate checks a channel from the UI. Secret fields left empty keep
// their value from old, the channel as saved before (nil for a new one).
func (c *Channel) Validate(old *Channel) error {
	t, ok := LookupType(c.Type)
	if !ok {
		return fmt.Errorf("unknown channel type %q", c.Type)
	}
	if old != nil && old.Type != c.Type {
		old = nil
	}
	if c.ID != "" && !idRe.MatchString(c.ID) {
		return errors.New("bad channel id")
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = t.Name
	}
	if len(c.Name) > 80 {
		return errors.New("the name is too long")
	}
	if c.MinSeverity != rules.Critical {
		c.MinSeverity = rules.Warning
	}
	cfg := map[string]string{}
	for _, f := range t.Fields {
		v := strings.TrimSpace(c.Config[f.Key])
		if f.Secret && v == "" && old != nil {
			v = old.Config[f.Key]
		}
		if v == "" {
			v = f.Default
		}
		if v == "" {
			if f.Required {
				return fmt.Errorf("%s is required", f.Label)
			}
			continue
		}
		if len(v) > 2000 {
			return fmt.Errorf("%s is too long", f.Label)
		}
		switch f.Kind {
		case "url":
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("%s must be an http:// or https:// address", f.Label)
			}
		case "number":
			if n, err := strconv.Atoi(v); err != nil || n <= 0 || n > 65535 {
				return fmt.Errorf("%s must be a number from 1 to 65535", f.Label)
			}
		case "select":
			if !slices.Contains(f.Options, v) {
				return fmt.Errorf("%s must be one of %s", f.Label, strings.Join(f.Options, ", "))
			}
		case "email":
			if _, err := mail.ParseAddress(v); err != nil {
				return fmt.Errorf("%s isn't an email address", f.Label)
			}
		}
		cfg[f.Key] = v
	}
	switch c.Type {
	case "email":
		if _, err := mail.ParseAddressList(cfg["to"]); err != nil {
			return errors.New("Send to must be email addresses, separated by commas")
		}
	case "ntfy":
		if strings.ContainsAny(cfg["topic"], "/ ?#") {
			return errors.New("the topic can't contain /, ?, # or spaces")
		}
	}
	c.Config = cfg
	c.Secrets, c.Target = nil, ""
	return nil
}

// Status of an alert in a message.
const (
	Firing   = "firing"
	Resolved = "resolved"
	Reminder = "reminder"
	Test     = "test"
)

// Item is one alert in a message.
type Item struct {
	Status   string         `json:"status"`
	Severity rules.Severity `json:"severity"`
	// Escalated: it was a warning before and is critical now.
	Escalated bool      `json:"escalated,omitempty"`
	Rule      string    `json:"rule"`
	Node      string    `json:"node,omitempty"`
	NodeName  string    `json:"nodeName,omitempty"`
	Subject   string    `json:"subject,omitempty"`
	Title     string    `json:"title"`
	Detail    string    `json:"detail,omitempty"`
	Started   time.Time `json:"startedAt"`
	Resolved  time.Time `json:"resolvedAt,omitzero"`
}

// Message is what one channel gets in one go.
type Message struct {
	Items []Item
	// URL links to the alerts page, when virtdock's address is known.
	URL string
	Now time.Time
}

// Accepts reports whether the channel wants an item.
func (c Channel) Accepts(it Item) bool {
	if it.Status == Test {
		return true
	}
	if it.Severity.Rank() < c.MinSeverity.Rank() {
		return false
	}
	return it.Status != Resolved || c.SendResolved
}

// Send delivers a message to a channel.
func Send(ctx context.Context, c Channel, m Message) error {
	if len(m.Items) == 0 {
		return nil
	}
	if m.Now.IsZero() {
		m.Now = time.Now()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	switch c.Type {
	case "ntfy":
		return sendNtfy(ctx, c, m)
	case "email":
		return sendEmail(ctx, c, m)
	case "slack":
		return sendSlack(ctx, c, m)
	case "discord":
		return sendDiscord(ctx, c, m)
	case "telegram":
		return sendTelegram(ctx, c, m)
	case "webhook":
		return sendWebhook(ctx, c, m)
	}
	return fmt.Errorf("unknown channel type %q", c.Type)
}
