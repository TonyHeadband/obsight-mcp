package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"
)

// serve runs srv on ln until ctx is cancelled, then shuts it down.
//
// Shutdown does not cancel request contexts, so a connected client's standing
// SSE stream would hold it until the timeout. Cancelling the base context on
// shutdown ends those streams; vault writes are atomic, so cutting in-flight
// calls short is safe. If connections still linger, they are closed and the
// exit is treated as clean.
func serve(ctx context.Context, srv *http.Server, ln net.Listener, timeout time.Duration) error {
	base, cancelBase := context.WithCancel(context.Background())
	defer cancelBase()
	srv.BaseContext = func(net.Listener) context.Context { return base }
	srv.RegisterOnShutdown(cancelBase)

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	err := srv.Shutdown(sctx)
	if errors.Is(err, context.DeadlineExceeded) {
		_ = srv.Close()
		return nil
	}
	return err
}
