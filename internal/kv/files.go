package kv

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Files keeps each value in a file in a directory: key "runs/1" is
// runs/1.json. It's what the plugin used before virtdock had a storage
// API, and still uses with an older virtdock.
type Files struct {
	dir string
}

// NewFiles returns a store in dir, which is created when needed.
func NewFiles(dir string) *Files { return &Files{dir: dir} }

func (f *Files) path(key string) string {
	return filepath.Join(f.dir, filepath.FromSlash(key)+".json")
}

func (f *Files) Get(_ context.Context, key string, v any) (bool, error) {
	if err := checkKey(key); err != nil {
		return false, err
	}
	b, err := os.ReadFile(f.path(key)) // #nosec G304 -- the plugin's own data directory; checkKey keeps keys inside it
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, &fs.PathError{Op: "decode", Path: f.path(key), Err: err}
	}
	return true, nil
}

// Put writes to a temporary file first and renames it, so a crash never
// leaves a half-written file.
func (f *Files) Put(_ context.Context, key string, v any) error {
	if err := checkKey(key); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "\t")
	if err != nil {
		return err
	}
	p := f.path(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (f *Files) Delete(_ context.Context, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	if err := os.Remove(f.path(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// List reads the *.json files under the directory the prefix names
// (all of them for ""). Other files, such as *.tmp and *.imported, are
// skipped.
func (f *Files) List(_ context.Context, prefix string) ([]Entry, error) {
	start := filepath.Join(f.dir, filepath.FromSlash(path.Dir(prefix+"x")))
	var out []Entry
	err := filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == start {
			return fs.SkipAll // nothing stored yet
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".json") {
			return err
		}
		rel, err := filepath.Rel(f.dir, p)
		if err != nil {
			return err
		}
		key := strings.TrimSuffix(filepath.ToSlash(rel), ".json")
		if !strings.HasPrefix(key, prefix) || checkKey(key) != nil {
			return nil
		}
		b, err := os.ReadFile(p) // #nosec G304 G122 -- a file found in the plugin's own data directory, which only it writes
		if err != nil {
			return err
		}
		out = append(out, Entry{Key: key, Value: b})
		return nil
	})
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Key, b.Key) })
	return out, err
}
