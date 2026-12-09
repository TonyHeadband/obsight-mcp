package main

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TonyHeadband/obsight-mcp/internal/config"
	"github.com/TonyHeadband/obsight-mcp/internal/search"
	"github.com/TonyHeadband/obsight-mcp/internal/server"
	"github.com/TonyHeadband/obsight-mcp/internal/vault"
)

type auth struct{}

func (auth) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer tok")
	return http.DefaultTransport.RoundTrip(r)
}

func TestShutdownWithConnectedClient(t *testing.T) {
	v, err := vault.New(t.TempDir(), nil, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Agents: map[string]string{"tok": "hermes"}}
	srv := &http.Server{Handler: server.New(cfg, v, search.New(v, nil, "", "", nil), time.Now)}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, srv, ln, 5*time.Second) }()

	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: "http://" + ln.Addr().String() + "/mcp", HTTPClient: &http.Client{Transport: auth{}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	time.Sleep(300 * time.Millisecond) // let the standing GET stream open

	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil && err != http.ErrServerClosed {
			t.Fatalf("serve returned %v", err)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Fatalf("shutdown took %v", d)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("serve never returned")
	}
}
