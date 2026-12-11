package notify

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/virtdock/alerts/internal/rules"
)

var now = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func msg(items ...Item) Message {
	return Message{Items: items, URL: "https://vd.example.com/plugins/alerts", Now: now}
}

var crit = Item{Status: Firing, Severity: rules.Critical, Rule: rules.NodeOffline, Node: "n1", NodeName: "fedora",
	Title: "fedora is unreachable", Detail: "virtdock can't connect to the node: <refused> & *gone*", Started: now.Add(-12 * time.Minute)}

type capture struct {
	path, auth string
	body       map[string]any
}

func server(t *testing.T, code int) (*httptest.Server, *capture) {
	t.Helper()
	c := &capture{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.path, c.auth = r.URL.Path, r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &c.body)
		w.WriteHeader(code)
		if code >= 300 {
			_, _ = w.Write([]byte(`{"error":"topic is reserved"}`))
		}
	}))
	t.Cleanup(s.Close)
	return s, c
}

func TestNtfy(t *testing.T) {
	s, c := server(t, 200)
	ch := Channel{Type: "ntfy", Config: map[string]string{"server": s.URL, "topic": "vd", "token": "tk"}}
	if err := Send(context.Background(), ch, msg(crit)); err != nil {
		t.Fatal(err)
	}
	if c.path != "/" || c.auth != "Bearer tk" || c.body["topic"] != "vd" || c.body["priority"] != float64(5) {
		t.Fatalf("%+v", c)
	}
	if c.body["title"] != "Critical: fedora is unreachable" || c.body["click"] != "https://vd.example.com/plugins/alerts" {
		t.Errorf("title/click: %v", c.body)
	}
	if !strings.Contains(c.body["message"].(string), "fedora · for 12 min") {
		t.Errorf("message: %q", c.body["message"])
	}
}

func TestErrorsDontLeakURL(t *testing.T) {
	s, _ := server(t, 400)
	ch := Channel{Type: "slack", Config: map[string]string{"url": s.URL + "/services/SECRET"}}
	err := Send(context.Background(), ch, msg(crit))
	if err == nil || !strings.Contains(err.Error(), "topic is reserved") || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("err %v", err)
	}
	ch.Config["url"] = "http://127.0.0.1:1/services/SECRET"
	if err := Send(context.Background(), ch, msg(crit)); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("connection error leaks the URL: %v", err)
	}
}

func TestSlackDiscordTelegramEscape(t *testing.T) {
	s, c := server(t, 200)
	if err := Send(context.Background(), Channel{Type: "slack", Config: map[string]string{"url": s.URL}}, msg(crit)); err != nil {
		t.Fatal(err)
	}
	if txt := c.body["text"].(string); !strings.Contains(txt, "&lt;refused&gt; &amp;") || !strings.Contains(txt, "<https://vd.example.com/plugins/alerts|") {
		t.Errorf("slack: %q", txt)
	}
	if err := Send(context.Background(), Channel{Type: "discord", Config: map[string]string{"url": s.URL}}, msg(crit)); err != nil {
		t.Fatal(err)
	}
	if txt := c.body["content"].(string); !strings.Contains(txt, `\*gone\*`) {
		t.Errorf("discord: %q", txt)
	}
	TelegramAPI = s.URL
	if err := Send(context.Background(), Channel{Type: "telegram", Config: map[string]string{"token": "123:abc", "chat": "42"}}, msg(crit)); err != nil {
		t.Fatal(err)
	}
	if c.path != "/bot123:abc/sendMessage" || c.body["chat_id"] != "42" || !strings.Contains(c.body["text"].(string), "&lt;refused&gt;") {
		t.Errorf("telegram: %+v", c)
	}
}

func TestWebhook(t *testing.T) {
	s, c := server(t, 204)
	ch := Channel{Type: "webhook", Config: map[string]string{"url": s.URL + "/hook", "authorization": "Bearer x"}}
	res := crit
	res.Status, res.Resolved = Resolved, now
	if err := Send(context.Background(), ch, msg(crit, res)); err != nil {
		t.Fatal(err)
	}
	alerts := c.body["alerts"].([]any)
	if c.auth != "Bearer x" || len(alerts) != 2 || c.body["title"] != "virtdock: 1 new alert, 1 resolved" {
		t.Fatalf("%+v", c)
	}
	if a := alerts[1].(map[string]any); a["status"] != "resolved" || a["nodeName"] != "fedora" {
		t.Errorf("%v", a)
	}
}

func TestEmailBody(t *testing.T) {
	ch := Channel{Type: "email", Config: map[string]string{"from": "vd@example.com", "to": "a@example.com"}}
	to, _ := mail.ParseAddressList("a@example.com, b@example.com")
	b, err := emailBody(ch, msg(crit), to)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	subj, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if subj != "Critical: fedora is unreachable" || !strings.Contains(m.Header.Get("To"), "b@example.com") {
		t.Fatalf("headers: %v", m.Header)
	}
}

func TestValidateKeepsSecretsAndMasks(t *testing.T) {
	old := Channel{ID: "c1", Type: "telegram", Config: map[string]string{"token": "123:secret", "chat": "42"}}
	c := Channel{ID: "c1", Type: "telegram", Name: " Phone ", Config: map[string]string{"chat": "43"}}
	if err := c.Validate(&old); err != nil {
		t.Fatal(err)
	}
	if c.Config["token"] != "123:secret" || c.Config["chat"] != "43" || c.Name != "Phone" || c.MinSeverity != rules.Warning {
		t.Fatalf("%+v", c)
	}
	m := c.Masked()
	if _, ok := m.Config["token"]; ok || !slices.Contains(m.Secrets, "token") || m.Target != "chat 43" {
		t.Fatalf("masked: %+v", m)
	}
	// A new channel of the same type doesn't inherit secrets.
	n := Channel{Type: "telegram", Config: map[string]string{"chat": "1"}}
	if err := n.Validate(nil); err == nil {
		t.Fatal("token should be required")
	}
	bad := []Channel{
		{Type: "ntfy", Config: map[string]string{"topic": "a/b"}},
		{Type: "email", Config: map[string]string{"to": "nope", "host": "h", "from": "a@b.c"}},
		{Type: "webhook", Config: map[string]string{"url": "file:///etc/passwd"}},
		{Type: "email", Config: map[string]string{"to": "a@b.c", "host": "h", "from": "a@b.c", "security": "maybe"}},
	}
	for _, b := range bad {
		if err := b.Validate(nil); err == nil {
			t.Errorf("accepted %+v", b.Config)
		}
	}
	ok := Channel{Type: "ntfy", Config: map[string]string{"topic": "vd-x"}}
	if err := ok.Validate(nil); err != nil || ok.Config["server"] != "https://ntfy.sh" {
		t.Errorf("defaults: %v %v", err, ok.Config)
	}
}

func TestAccepts(t *testing.T) {
	c := Channel{MinSeverity: rules.Critical}
	warn := crit
	warn.Severity = rules.Warning
	res := crit
	res.Status = Resolved
	if c.Accepts(warn) || !c.Accepts(crit) || c.Accepts(res) {
		t.Fatal("filters")
	}
	c.SendResolved = true
	if !c.Accepts(res) || !c.Accepts(Item{Status: Test}) {
		t.Fatal("resolved / test")
	}
}

func TestDur(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Second: "30 s", 12 * time.Minute: "12 min", 2 * time.Hour: "2 h",
		125 * time.Minute: "2 h 5 min", 50 * time.Hour: "2 d 2 h",
	} {
		if got := Dur(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}
