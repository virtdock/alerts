// Command alerts is the backend of virtdock's "Alerts" plugin. virtdock
// starts it; see the README.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/virtdock/alerts/internal/engine"
	"github.com/virtdock/alerts/internal/kv"
	"github.com/virtdock/alerts/internal/server"
	"github.com/virtdock/alerts/internal/vd"
)

var version = "dev"

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("exiting", "err", err)
		os.Exit(1)
	}
}

func run() error {
	var vals [4]string
	for i, k := range []string{"VIRTDOCK_PLUGIN_ADDR", "VIRTDOCK_PLUGIN_SECRET", "VIRTDOCK_API_URL", "VIRTDOCK_API_TOKEN"} {
		vals[i] = os.Getenv(k)
		if vals[i] == "" {
			return errors.New(k + " isn't set; this program is started by virtdock")
		}
	}
	addr, secret, apiURL, token := vals[0], vals[1], vals[2], vals[3]
	data := os.Getenv("VIRTDOCK_PLUGIN_DATA")
	if data == "" {
		data = "data"
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	client := vd.New(apiURL, token)
	// virtdock's storage API, or the files in data with an older virtdock.
	store, err := kv.Open(ctx, client, data)
	if err != nil {
		return err
	}
	eng, err := engine.New(client, store)
	if err != nil {
		return err
	}
	srv := server.New(eng, secret, version)

	done := make(chan struct{})
	go func() {
		eng.Run(ctx)
		close(done)
	}()

	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	slog.Info("alerts plugin listening", "addr", addr, "version", version)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}
