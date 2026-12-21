package kv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/virtdock/alerts/internal/vd"
)

// Open returns the store to use: virtdock's storage API when virtdock has
// it, after importing the files in dir that an earlier version of the
// plugin wrote; otherwise (an older virtdock) the files in dir.
//
// Any other error, such as virtdock not answering, is returned rather
// than falling back to files: the data would then be split between two
// places. The plugin exits and virtdock starts it again.
func Open(ctx context.Context, c *vd.Client, dir string) (Store, error) {
	api, files := NewAPI(c), NewFiles(dir)
	// A prefix no key has: a small answer that shows the API is there.
	_, err := api.List(ctx, "__probe/")
	if noAPI(err) {
		slog.Warn("this virtdock has no storage API; keeping the plugin's data in files, which only this virtdock instance sees", "dir", dir)
		return files, nil
	}
	if err != nil {
		return nil, fmt.Errorf("virtdock's storage API: %w", err)
	}
	if err := importFiles(ctx, files, api); err != nil {
		return nil, err
	}
	return api, nil
}

// noAPI reports whether err is how a virtdock without the storage API
// answers: 404, or something that isn't JSON (such as a web page).
func noAPI(err error) bool {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	return vd.IsNotFound(err) || errors.As(err, &syntax) || errors.As(err, &typ)
}

// importFiles copies the values in files to api, once. A key api already
// has keeps its value. Each file is then renamed to *.imported, so it
// isn't imported again but stays as a backup.
//
// It stops at the first error from virtdock, so the plugin doesn't start
// with only part of its data; the next start tries again.
func importFiles(ctx context.Context, files *Files, api *API) error {
	entries, err := files.List(ctx, "")
	if err != nil {
		return fmt.Errorf("reading the files to import: %w", err)
	}
	for _, e := range entries {
		file := files.path(e.Key)
		if !json.Valid(e.Value) {
			slog.Warn("not importing a file that isn't valid JSON", "file", file)
			continue
		}
		var existing json.RawMessage
		had, err := api.Get(ctx, e.Key, &existing)
		if err != nil {
			return fmt.Errorf("importing %s: %w", file, err)
		}
		if had {
			slog.Info("virtdock already has this value; not importing the file", "key", e.Key, "file", file)
		} else {
			if err := api.Put(ctx, e.Key, e.Value); err != nil {
				return fmt.Errorf("importing %s: %w", file, err)
			}
			slog.Info("imported a file into virtdock's storage", "key", e.Key, "file", file)
		}
		if err := os.Rename(file, file+".imported"); err != nil {
			return err
		}
	}
	return nil
}
