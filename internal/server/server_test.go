package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/virtdock/alerts/internal/engine"
)

func userHdr(role string) string {
	b, _ := json.Marshal(User{ID: "local:x", Login: "x", Role: role})
	return base64.RawURLEncoding.EncodeToString(b)
}

func TestAuth(t *testing.T) {
	e, err := engine.New(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := New(e, "s3cret", "test").Handler()

	cases := []struct {
		name, method, path, body, secret, role string
		want                                   int
	}{
		{"no secret", "GET", "/healthz", "", "", "", http.StatusForbidden},
		{"wrong secret", "GET", "/overview", "", "nope", "admin", http.StatusForbidden},
		{"health", "GET", "/healthz", "", "s3cret", "", http.StatusOK},
		{"not signed in", "GET", "/overview", "", "s3cret", "", http.StatusUnauthorized},
		{"pending can't read", "GET", "/overview", "", "s3cret", "pending", http.StatusForbidden},
		{"viewer reads", "GET", "/overview", "", "s3cret", "viewer", http.StatusOK},
		{"viewer reads rules", "GET", "/rules", "", "s3cret", "viewer", http.StatusOK},
		{"viewer can't ack", "POST", "/alerts/x/ack", "", "s3cret", "viewer", http.StatusForbidden},
		{"operator acks", "POST", "/alerts/x/ack", "", "s3cret", "operator", http.StatusNotFound},
		{"operator snoozes", "POST", "/silences", `{"alert":"x","minutes":60}`, "s3cret", "operator", http.StatusBadRequest},
		{"operator can't see channels", "GET", "/channels", "", "s3cret", "operator", http.StatusForbidden},
		{"operator can't change rules", "PUT", "/rules/node-cpu", `{}`, "s3cret", "operator", http.StatusForbidden},
		{"admin sees channels", "GET", "/channels", "", "s3cret", "admin", http.StatusOK},
		{"admin changes a rule", "PUT", "/rules/node-cpu", `{"enabled":true,"warn":80,"for":5}`, "s3cret", "admin", http.StatusOK},
		{"bad rule", "PUT", "/rules/node-cpu", `{"enabled":true,"for":5}`, "s3cret", "admin", http.StatusBadRequest},
		{"admin adds a channel", "POST", "/channels", `{"type":"ntfy","enabled":true,"config":{"topic":"vd-x"}}`, "s3cret", "admin", http.StatusOK},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		if c.secret != "" {
			req.Header.Set(secretHeader, c.secret)
		}
		if c.role != "" {
			req.Header.Set(userHeader, userHdr(c.role))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: %s %s = %d, want %d (%s)", c.name, c.method, c.path, rec.Code, c.want, rec.Body)
		}
	}
}
