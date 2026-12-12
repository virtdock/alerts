// Package server is the plugin's HTTP API. virtdock proxies
// /api/plugins/alerts/* here, with the signed-in user in a header.
package server

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/virtdock/alerts/internal/engine"
	"github.com/virtdock/alerts/internal/notify"
	"github.com/virtdock/alerts/internal/rules"
)

const (
	secretHeader = "X-Virtdock-Plugin-Secret" // #nosec G101 -- a header name, not a credential
	userHeader   = "X-Virtdock-User"
)

type User struct {
	ID    string `json:"id"`
	Login string `json:"login"`
	Name  string `json:"name"`
	Role  string `json:"role"`
}

func (u User) display() string {
	if u.Name != "" {
		return u.Name
	}
	return u.Login
}

var rank = map[string]int{"viewer": 1, "operator": 2, "admin": 3}

type Server struct {
	e       *engine.Engine
	secret  string
	version string
}

func New(e *engine.Engine, secret, version string) *Server {
	return &Server{e: e, secret: secret, version: version}
}

// Who may do what: everyone sees alerts; operators acknowledge and snooze
// them; admins change rules and where alerts go (channels hold secrets).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.version})
	})
	mux.HandleFunc("GET /overview", s.need("viewer", func(w http.ResponseWriter, r *http.Request, _ User) {
		writeJSON(w, http.StatusOK, s.e.Overview(r.URL.Query().Get("node")))
	}))
	mux.HandleFunc("GET /history", s.need("viewer", func(w http.ResponseWriter, r *http.Request, _ User) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		writeJSON(w, http.StatusOK, s.e.History(r.URL.Query().Get("node"), limit))
	}))
	mux.HandleFunc("POST /alerts/{id}/{action}", s.need("operator", s.alertAction))
	mux.HandleFunc("POST /silences", s.need("operator", func(w http.ResponseWriter, r *http.Request, u User) {
		var req engine.SilenceRequest
		if !readJSON(w, r, &req) {
			return
		}
		sil, err := s.e.AddSilence(req, u.display())
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		slog.Info("silenced", "node", sil.Node, "alert", sil.Title, "until", sil.Until, "user", u.Login)
		writeJSON(w, http.StatusOK, sil)
	}))
	mux.HandleFunc("DELETE /silences/{id}", s.need("operator", func(w http.ResponseWriter, r *http.Request, u User) {
		if err := s.e.RemoveSilence(r.PathValue("id")); err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		slog.Info("silence ended", "id", r.PathValue("id"), "user", u.Login)
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("GET /rules", s.need("viewer", func(w http.ResponseWriter, _ *http.Request, _ User) {
		writeJSON(w, http.StatusOK, s.e.Rules())
	}))
	mux.HandleFunc("PUT /rules/{id}", s.need("admin", func(w http.ResponseWriter, r *http.Request, u User) {
		var rule rules.Rule
		if !readJSON(w, r, &rule) {
			return
		}
		rule.ID = r.PathValue("id")
		out, err := s.e.SetRule(rule)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		slog.Info("rule changed", "rule", out.ID, "enabled", out.Enabled, "user", u.Login)
		writeJSON(w, http.StatusOK, out)
	}))
	mux.HandleFunc("POST /rules/{id}/reset", s.need("admin", func(w http.ResponseWriter, r *http.Request, u User) {
		out, err := s.e.ResetRule(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		slog.Info("rule reset", "rule", out.ID, "user", u.Login)
		writeJSON(w, http.StatusOK, out)
	}))
	mux.HandleFunc("GET /channels", s.need("admin", func(w http.ResponseWriter, _ *http.Request, _ User) {
		writeJSON(w, http.StatusOK, s.e.Channels())
	}))
	mux.HandleFunc("POST /channels", s.need("admin", s.saveChannel))
	mux.HandleFunc("PUT /channels/{id}", s.need("admin", s.saveChannel))
	mux.HandleFunc("DELETE /channels/{id}", s.need("admin", func(w http.ResponseWriter, r *http.Request, u User) {
		if err := s.e.DeleteChannel(r.PathValue("id")); err != nil {
			writeError(w, http.StatusNotFound, err)
			return
		}
		slog.Info("channel removed", "id", r.PathValue("id"), "user", u.Login)
		w.WriteHeader(http.StatusNoContent)
	}))
	mux.HandleFunc("POST /channels/test", s.need("admin", func(w http.ResponseWriter, r *http.Request, u User) {
		var c notify.Channel
		if !readJSON(w, r, &c) {
			return
		}
		if err := s.e.TestChannel(r.Context(), c, u.display()); err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("PUT /settings", s.need("admin", func(w http.ResponseWriter, r *http.Request, u User) {
		var st engine.Settings
		if !readJSON(w, r, &st) {
			return
		}
		out, err := s.e.SetSettings(st)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		slog.Info("settings changed", "user", u.Login)
		writeJSON(w, http.StatusOK, out)
	}))
	return s.verify(mux)
}

func (s *Server) alertAction(w http.ResponseWriter, r *http.Request, u User) {
	id := r.PathValue("id")
	var err error
	switch r.PathValue("action") {
	case "ack":
		_, err = s.e.Ack(id, u.display(), true)
	case "unack":
		_, err = s.e.Ack(id, u.display(), false)
	case "dismiss":
		err = s.e.Dismiss(r.Context(), id, u.display())
	default:
		writeError(w, http.StatusNotFound, errors.New("unknown action"))
		return
	}
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, engine.ErrNotFound) {
			code = http.StatusNotFound
		}
		writeError(w, code, err)
		return
	}
	slog.Info("alert action", "alert", id, "action", r.PathValue("action"), "user", u.Login)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) saveChannel(w http.ResponseWriter, r *http.Request, u User) {
	var c notify.Channel
	if !readJSON(w, r, &c) {
		return
	}
	c.ID = r.PathValue("id")
	out, err := s.e.SaveChannel(c)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, engine.ErrNotFound) {
			code = http.StatusNotFound
		}
		writeError(w, code, err)
		return
	}
	slog.Info("channel saved", "channel", out.Name, "type", out.Type, "user", u.Login)
	writeJSON(w, http.StatusOK, out)
}

// verify only lets requests from virtdock through.
func (s *Server) verify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.secret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(secretHeader)), []byte(s.secret)) != 1 {
			writeError(w, http.StatusForbidden, errors.New("requests must come through virtdock"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) need(role string, h func(http.ResponseWriter, *http.Request, User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var u User
		b, err := base64.RawURLEncoding.DecodeString(r.Header.Get(userHeader))
		if err == nil {
			err = json.Unmarshal(b, &u)
		}
		if err != nil || u.ID == "" {
			writeError(w, http.StatusUnauthorized, errors.New("not signed in"))
			return
		}
		if rank[u.Role] < rank[role] {
			writeError(w, http.StatusForbidden, errors.New("this needs the "+role+" role"))
			return
		}
		h(w, r, u)
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}
