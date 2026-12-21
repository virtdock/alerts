// Package kv keeps the plugin's data: JSON values under path-like keys
// such as "config" or "runs/<id>".
//
// virtdock can run as several instances, and plugins run only on the one
// that leads. The leader can change, and the next one doesn't see the
// files the last one wrote, so the data lives in virtdock's database,
// through its storage API (API). An older virtdock doesn't have that API;
// then the values are files in the plugin's data directory (Files), as
// before. Open picks one.
package kv

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Store is where the plugin keeps its data.
type Store interface {
	// Get decodes key's value into v. ok is false when there's no value.
	Get(ctx context.Context, key string, v any) (ok bool, err error)
	// Put stores v, encoded as JSON, under key.
	Put(ctx context.Context, key string, v any) error
	// Delete removes key; removing a missing key isn't an error.
	Delete(ctx context.Context, key string) error
	// List returns the keys starting with prefix and their values, sorted
	// by key.
	List(ctx context.Context, prefix string) ([]Entry, error)
}

// Entry is a key and its value.
type Entry struct {
	Key   string
	Value json.RawMessage
}

// keyRe is what virtdock's storage API accepts: parts of letters, digits
// and . _ : @ - separated by "/". Files uses the same rule, which also
// keeps keys inside its directory.
var keyRe = regexp.MustCompile(`^[A-Za-z0-9._:@-]+(/[A-Za-z0-9._:@-]+)*$`)

func checkKey(key string) error {
	if len(key) > 200 || !keyRe.MatchString(key) || strings.Contains(key, "..") {
		return fmt.Errorf("bad key %q", key)
	}
	return nil
}
