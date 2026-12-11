package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"strings"
	"time"

	"github.com/virtdock/alerts/internal/rules"
)

var client = &http.Client{Timeout: 20 * time.Second}

// TelegramAPI is the Telegram Bot API's address; tests replace it.
var TelegramAPI = "https://api.telegram.org"

func postJSON(ctx context.Context, u string, body any, hdr map[string]string) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "virtdock-alerts")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		// Don't repeat the URL: for Slack, Discord and Telegram it holds the secret.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("sending failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		var e struct {
			Error       string `json:"error"`
			Message     string `json:"message"`
			Description string `json:"description"`
		}
		if json.Unmarshal(raw, &e) == nil {
			msg = strings.TrimSpace(e.Error + " " + e.Message + " " + e.Description)
		}
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		if msg == "" {
			return fmt.Errorf("the server answered %s", resp.Status)
		}
		return fmt.Errorf("the server answered %s: %s", resp.Status, msg)
	}
	return nil
}

func sendNtfy(ctx context.Context, c Channel, m Message) error {
	prio, tags := 3, []string{"bell"}
	switch m.Highest() {
	case rules.Critical:
		prio, tags = 5, []string{"rotating_light"}
	case rules.Warning:
		prio, tags = 4, []string{"warning"}
	default:
		if m.Items[0].Status == Resolved {
			prio, tags = 2, []string{"white_check_mark"}
		}
	}
	body := map[string]any{
		"topic":    c.Config["topic"],
		"title":    m.Title(),
		"message":  m.Text(true),
		"priority": prio,
		"tags":     tags,
	}
	if m.URL != "" {
		body["click"] = m.URL
	}
	hdr := map[string]string{}
	if t := c.Config["token"]; t != "" {
		hdr["Authorization"] = "Bearer " + t
	}
	return postJSON(ctx, strings.TrimSuffix(c.Config["server"], "/")+"/", body, hdr)
}

func slackEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func sendSlack(ctx context.Context, c Channel, m Message) error {
	var b strings.Builder
	for i, it := range m.Items {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "%s *%s: %s*", it.emoji(), it.prefix(), slackEsc(it.Title))
		if it.Detail != "" {
			b.WriteString("\n" + slackEsc(it.Detail))
		}
		if meta := it.meta(m.Now); meta != "" {
			b.WriteString("\n_" + slackEsc(meta) + "_")
		}
	}
	if m.URL != "" {
		fmt.Fprintf(&b, "\n<%s|Open alerts in virtdock>", m.URL)
	}
	return postJSON(ctx, c.Config["url"], map[string]any{"text": b.String()}, nil)
}

func discordEsc(s string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "~", `\~`, "`", "\\`", "|", `\|`, ">", `\>`, "[", `\[`, "]", `\]`).Replace(s)
}

func sendDiscord(ctx context.Context, c Channel, m Message) error {
	var b strings.Builder
	for i, it := range m.Items {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "%s **%s: %s**", it.emoji(), it.prefix(), discordEsc(it.Title))
		if it.Detail != "" {
			b.WriteString("\n" + discordEsc(it.Detail))
		}
		if meta := it.meta(m.Now); meta != "" {
			b.WriteString("\n-# " + discordEsc(meta))
		}
	}
	if m.URL != "" {
		fmt.Fprintf(&b, "\n[Open alerts in virtdock](<%s>)", m.URL)
	}
	text := b.String()
	if r := []rune(text); len(r) > 1900 {
		text = string(r[:1900]) + "\n…"
	}
	return postJSON(ctx, c.Config["url"], map[string]any{
		"username":         "virtdock",
		"content":          text,
		"allowed_mentions": map[string]any{"parse": []string{}},
	}, nil)
}

func sendTelegram(ctx context.Context, c Channel, m Message) error {
	var b strings.Builder
	for i, it := range m.Items {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "%s <b>%s: %s</b>", it.emoji(), it.prefix(), html.EscapeString(it.Title))
		if it.Detail != "" {
			b.WriteString("\n" + html.EscapeString(it.Detail))
		}
		if meta := it.meta(m.Now); meta != "" {
			b.WriteString("\n<i>" + html.EscapeString(meta) + "</i>")
		}
	}
	if m.URL != "" {
		fmt.Fprintf(&b, "\n<a href=\"%s\">Open alerts in virtdock</a>", html.EscapeString(m.URL))
	}
	text := b.String()
	if r := []rune(text); len(r) > 4000 {
		// Cut on a line break, so no HTML tag is left open.
		text = string(r[:4000])
		if i := strings.LastIndex(text, "\n"); i > 0 {
			text = text[:i]
		}
		text += "\n…"
	}
	u := strings.TrimSuffix(TelegramAPI, "/") + "/bot" + c.Config["token"] + "/sendMessage"
	return postJSON(ctx, u, map[string]any{
		"chat_id":                  c.Config["chat"],
		"text":                     text,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}, nil)
}

// WebhookBody is what a webhook receives.
type WebhookBody struct {
	Version int    `json:"version"`
	Source  string `json:"source"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	URL     string `json:"url,omitempty"`
	Alerts  []Item `json:"alerts"`
}

func sendWebhook(ctx context.Context, c Channel, m Message) error {
	hdr := map[string]string{}
	if a := c.Config["authorization"]; a != "" {
		hdr["Authorization"] = a
	}
	return postJSON(ctx, c.Config["url"], WebhookBody{
		Version: 1, Source: "virtdock", Title: m.Title(), Text: m.Text(false), URL: m.URL, Alerts: m.Items,
	}, hdr)
}

// emailBody builds the mail, headers included.
func emailBody(c Channel, m Message, to []*mail.Address) ([]byte, error) {
	from, err := mail.ParseAddress(c.Config["from"])
	if err != nil {
		return nil, err
	}
	if from.Name == "" {
		from.Name = "virtdock"
	}
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	host := "virtdock"
	if i := strings.LastIndex(from.Address, "@"); i >= 0 {
		host = from.Address[i+1:]
	}
	tos := make([]string, len(to))
	for i, a := range to {
		tos[i] = a.String()
	}
	var b bytes.Buffer
	hdr := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	hdr("From", from.String())
	hdr("To", strings.Join(tos, ", "))
	hdr("Subject", mime.QEncoding.Encode("utf-8", m.Title()))
	hdr("Date", m.Now.Format(time.RFC1123Z))
	hdr("Message-ID", "<"+hex.EncodeToString(id)+"@"+host+">")
	hdr("MIME-Version", "1.0")
	hdr("Content-Type", "text/plain; charset=utf-8")
	hdr("Content-Transfer-Encoding", "quoted-printable")
	hdr("Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	text := m.Text(false)
	if m.URL != "" {
		text += "\n\nOpen alerts in virtdock: " + m.URL
	}
	text += "\n\n-- \nSent by the virtdock alerts plugin. Change what you get under Alerts → Notifications.\n"
	qp := quotedprintable.NewWriter(&b)
	if _, err := qp.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func sendEmail(ctx context.Context, c Channel, m Message) error {
	to, err := mail.ParseAddressList(c.Config["to"])
	if err != nil {
		return err
	}
	msg, err := emailBody(c, m, to)
	if err != nil {
		return err
	}
	host := c.Config["host"]
	addr := net.JoinHostPort(host, c.Config["port"])
	tcfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	d := &net.Dialer{Timeout: 15 * time.Second}

	var conn net.Conn
	if c.Config["security"] == "tls" {
		conn, err = (&tls.Dialer{NetDialer: d, Config: tcfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("can't connect to %s: %w", addr, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	sc, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer func() { _ = sc.Close() }()
	if c.Config["security"] == "starttls" {
		if ok, _ := sc.Extension("STARTTLS"); !ok {
			return errors.New("the server doesn't offer STARTTLS; try TLS on port 465")
		}
		if err := sc.StartTLS(tcfg); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if user := c.Config["username"]; user != "" {
		// PlainAuth refuses to send the password over an unencrypted
		// connection (except to localhost).
		if err := sc.Auth(smtp.PlainAuth("", user, c.Config["password"], host)); err != nil {
			return fmt.Errorf("sign-in failed: %w", err)
		}
	}
	from, _ := mail.ParseAddress(c.Config["from"])
	if err := sc.Mail(from.Address); err != nil {
		return err
	}
	for _, a := range to {
		if err := sc.Rcpt(a.Address); err != nil {
			return fmt.Errorf("%s: %w", a.Address, err)
		}
	}
	w, err := sc.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return sc.Quit()
}
