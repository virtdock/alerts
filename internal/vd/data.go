package vd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// virtdock's storage API: a key-value store of JSON values for each
// plugin, kept in virtdock's database. Each plugin sees only its own keys.
// An older virtdock answers 404 (see package kv).

// DataEntry is a key and its value, as ListData returns them.
type DataEntry struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// dataPath is the URL path of a key. Keys look like paths ("runs/1"), so
// each part is escaped on its own and the slashes are kept.
func dataPath(key string) string {
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = esc(p)
	}
	return "/api/plugin-data/" + strings.Join(parts, "/")
}

// GetData decodes key's value into v. A missing key is a 404 (IsNotFound).
func (c *Client) GetData(ctx context.Context, key string, v any) error {
	return c.do(ctx, http.MethodGet, dataPath(key), nil, v)
}

// PutData stores v, encoded as JSON, under key.
func (c *Client) PutData(ctx context.Context, key string, v any) error {
	return c.do(ctx, http.MethodPut, dataPath(key), v, nil)
}

// DeleteData removes key; removing a missing key isn't an error.
func (c *Client) DeleteData(ctx context.Context, key string) error {
	return c.do(ctx, http.MethodDelete, dataPath(key), nil, nil)
}

// ListData returns the keys starting with prefix and their values, sorted
// by key.
func (c *Client) ListData(ctx context.Context, prefix string) ([]DataEntry, error) {
	var out []DataEntry
	return out, c.do(ctx, http.MethodGet, "/api/plugin-data?prefix="+url.QueryEscape(prefix), nil, &out)
}
