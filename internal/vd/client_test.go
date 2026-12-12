package vd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNotifications(t *testing.T) {
	var got struct{ path, auth, by string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/notifications":
			_, _ = w.Write([]byte(`[{"id":"abc","kind":"vm-autostart","severity":"error","node":"virt2","subject":{"type":"vm","name":"alpine"},"title":"VM alpine didn't start at boot","message":"no such file","firstSeen":"2026-12-12T13:01:28Z","lastSeen":"2026-12-12T13:01:28Z","count":1,"state":"open"}]`))
		case r.Method == "POST":
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			got.path, got.auth, got.by = r.URL.Path, r.Header.Get("Authorization"), b["by"]
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	list, ok, err := c.Notifications(context.Background())
	if err != nil || !ok || len(list) != 1 {
		t.Fatalf("%v %v %+v", ok, err, list)
	}
	n := list[0]
	if n.ID != "abc" || n.Subject.Name != "alpine" || n.Subject.Type != "vm" || !n.Open() || n.FirstSeen.IsZero() || n.Message != "no such file" {
		t.Fatalf("decoded %+v", n)
	}
	if err := c.DismissNotification(context.Background(), "abc", "Roger"); err != nil {
		t.Fatal(err)
	}
	if got.path != "/api/notifications/abc/dismiss" || got.auth != "Bearer tok" || got.by != "Roger" {
		t.Fatalf("dismiss sent %+v", got)
	}
}

func TestNotificationsOldVirtdock(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	list, ok, err := New(srv.URL, "tok").Notifications(context.Background())
	if err != nil || ok || list != nil {
		t.Fatalf("404 should mean no notifications API: %v %v %v", list, ok, err)
	}
}
