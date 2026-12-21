package kv

import (
	"context"
	"time"

	"github.com/virtdock/alerts/internal/vd"
)

// Timeout bounds each call to virtdock's storage API. virtdock is on the
// same machine, so a call that takes longer is stuck.
const Timeout = 10 * time.Second

// API keeps the values in virtdock's database, through its storage API,
// so whichever virtdock instance leads sees the same data.
type API struct {
	c *vd.Client
}

// NewAPI returns a store using c. Open checks that virtdock has the API.
func NewAPI(c *vd.Client) *API { return &API{c: c} }

func (a *API) Get(ctx context.Context, key string, v any) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	err := a.c.GetData(ctx, key, v)
	if vd.IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

func (a *API) Put(ctx context.Context, key string, v any) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	return a.c.PutData(ctx, key, v)
}

func (a *API) Delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	return a.c.DeleteData(ctx, key)
}

func (a *API) List(ctx context.Context, prefix string) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	list, err := a.c.ListData(ctx, prefix)
	out := make([]Entry, len(list))
	for i, e := range list {
		out[i] = Entry{Key: e.Key, Value: e.Value}
	}
	return out, err
}
