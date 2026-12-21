package kv

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/virtdock/alerts/internal/vd"
)

// fakeVirtdock emulates virtdock's storage API for one plugin.
type fakeVirtdock struct {
	mu   sync.Mutex
	data map[string]json.RawMessage
	puts int
}

func newFakeVirtdock(t *testing.T) (*fakeVirtdock, *vd.Client) {
	f := &fakeVirtdock{data: map[string]json.RawMessage{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/plugin-data", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		out := []vd.DataEntry{}
		for k, v := range f.data {
			if strings.HasPrefix(k, r.URL.Query().Get("prefix")) {
				out = append(out, vd.DataEntry{Key: k, Value: v})
			}
		}
		slices.SortFunc(out, func(a, b vd.DataEntry) int { return strings.Compare(a.Key, b.Key) })
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /api/plugin-data/{key...}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		v, ok := f.data[r.PathValue("key")]
		if !ok {
			http.Error(w, `{"error":"no value"}`, http.StatusNotFound)
			return
		}
		_, _ = w.Write(v)
	})
	mux.HandleFunc("PUT /api/plugin-data/{key...}", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if !json.Valid(b) {
			http.Error(w, `{"error":"not JSON"}`, http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.data[r.PathValue("key")] = b
		f.puts++
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /api/plugin-data/{key...}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		delete(f.data, r.PathValue("key"))
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, `{"error":"who are you"}`, http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return f, vd.New(srv.URL, "tok")
}

type value struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

// testStore checks what every Store must do.
func testStore(t *testing.T, s Store) {
	ctx := context.Background()
	var v value
	if ok, err := s.Get(ctx, "config", &v); ok || err != nil {
		t.Fatalf("missing key: %v %v", ok, err)
	}
	for _, k := range []string{"config", "runs/2", "runs/1", "runs:x/3"} {
		if err := s.Put(ctx, k, value{Name: k, N: len(k)}); err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := s.Get(ctx, "runs/1", &v); !ok || err != nil || v.Name != "runs/1" || v.N != 6 {
		t.Fatalf("get: %v %v %+v", ok, err, v)
	}
	list, err := s.List(ctx, "runs/")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, e := range list {
		keys = append(keys, e.Key)
	}
	if !slices.Equal(keys, []string{"runs/1", "runs/2"}) {
		t.Fatalf("list runs/: %v", keys)
	}
	if err := json.Unmarshal(list[1].Value, &v); err != nil || v.Name != "runs/2" {
		t.Fatalf("listed value: %v %+v", err, v)
	}
	if err := s.Delete(ctx, "runs/1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, "runs/1"); err != nil {
		t.Fatalf("deleting twice: %v", err)
	}
	if ok, _ := s.Get(ctx, "runs/1", &v); ok {
		t.Fatal("deleted key still there")
	}
	if all, _ := s.List(ctx, ""); len(all) != 3 {
		t.Fatalf("list all: %v", all)
	}
}

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	s := NewFiles(dir)
	testStore(t, s)

	// The same file names as before the storage API.
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "runs", "2.json")); err != nil {
		t.Fatal(err)
	}
	// Leftovers and imported files aren't values.
	_ = os.WriteFile(filepath.Join(dir, "runs", "9.json.tmp"), []byte("{"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "runs", "8.json.imported"), []byte("{}"), 0o600)
	if list, _ := s.List(context.Background(), "runs/"); len(list) != 1 {
		t.Fatalf("list: %v", list)
	}
	for _, k := range []string{"../x", "a/../../x", "/etc/passwd", "a b", ""} {
		if err := s.Put(context.Background(), k, 1); err == nil {
			t.Errorf("key %q accepted", k)
		}
	}
	if list, err := NewFiles(filepath.Join(dir, "nothing")).List(context.Background(), ""); err != nil || len(list) != 0 {
		t.Fatalf("missing dir: %v %v", list, err)
	}
}

func TestAPI(t *testing.T) {
	_, c := newFakeVirtdock(t)
	testStore(t, NewAPI(c))
}

func TestOpenOldVirtdock(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"404": http.NotFound,
		"html": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<!doctype html><title>virtdock</title>"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(h)
			defer srv.Close()
			dir := t.TempDir()
			_ = os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"name":"old"}`), 0o600)
			s, err := Open(context.Background(), vd.New(srv.URL, "tok"), dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := s.(*Files); !ok {
				t.Fatalf("got %T, want files", s)
			}
			var v value
			if ok, _ := s.Get(context.Background(), "config", &v); !ok || v.Name != "old" {
				t.Fatalf("existing file not read: %+v", v)
			}
		})
	}
}

func TestOpenVirtdockFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"database is down"}`, http.StatusInternalServerError)
	}))
	defer srv.Close()
	if _, err := Open(context.Background(), vd.New(srv.URL, "tok"), t.TempDir()); err == nil {
		t.Fatal("an error from virtdock should stop the plugin, not fall back to files")
	}
}

func TestOpenImportsFiles(t *testing.T) {
	f, c := newFakeVirtdock(t)
	f.data["state"] = json.RawMessage(`{"name":"newer"}`)
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("config.json", `{"name":"config"}`)
	write("state.json", `{"name":"older"}`)
	write("runs/1.json", `{"name":"run"}`)
	write("broken.json", `{`)

	s, err := Open(context.Background(), c, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.(*API); !ok {
		t.Fatalf("got %T, want the API", s)
	}
	want := map[string]string{"config": `{"name":"config"}`, "state": `{"name":"newer"}`, "runs/1": `{"name":"run"}`}
	for k, v := range want {
		if string(f.data[k]) != v {
			t.Errorf("%s: %s, want %s", k, f.data[k], v)
		}
	}
	for _, name := range []string{"config.json.imported", "state.json.imported", "runs/1.json.imported", "broken.json"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Error(err)
		}
	}

	// Imported once: a restart finds nothing new.
	puts := f.puts
	if _, err := Open(context.Background(), c, dir); err != nil || f.puts != puts {
		t.Fatalf("second open: %v, %d more puts", err, f.puts-puts)
	}
}
