// Command obsight-mcp serves a Markdown vault to AI agents over MCP.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/TonyHeadband/obsight-mcp/internal/config"
	"github.com/TonyHeadband/obsight-mcp/internal/hindsight"
	"github.com/TonyHeadband/obsight-mcp/internal/indexer"
	"github.com/TonyHeadband/obsight-mcp/internal/search"
	"github.com/TonyHeadband/obsight-mcp/internal/server"
	"github.com/TonyHeadband/obsight-mcp/internal/vault"
)

// version is set with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	v, err := vault.New(cfg.VaultDir, cfg.Ignore, cfg.DefaultFolder)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var backend hindsight.Backend
	var wg sync.WaitGroup
	if cfg.Hindsight != nil {
		hc := hindsight.New(cfg.Hindsight.URL, cfg.Hindsight.APIKey, nil)
		backend = hc
		// Best effort: the indexer creates missing banks again on its next pass.
		if err := hc.EnsureKnowledgeBank(ctx, cfg.Hindsight.KnowledgeBank); err != nil {
			log.Warn("knowledge bank not ready; will retry", "err", err)
		}
		if err := hc.EnsureMemoryBank(ctx, cfg.Hindsight.MemoryBank); err != nil {
			log.Warn("memory bank not ready; will retry", "err", err)
		}
		ix, err := indexer.New(v, hc, cfg, cfg.StateFile, log)
		if err != nil {
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ix.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				log.Error("indexer stopped", "err", err)
			}
		}()
	}

	var knowledge, memory string
	if cfg.Hindsight != nil {
		knowledge, memory = cfg.Hindsight.KnowledgeBank, cfg.Hindsight.MemoryBank
	}
	server.Version = version
	srv := &http.Server{
		Handler:           server.New(cfg, v, search.New(v, backend, knowledge, memory, cfg.FolderDefaults), time.Now),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	log.Info("listening", "addr", cfg.Listen, "version", version, "hindsight", cfg.Hindsight != nil)
	err = serve(ctx, srv, ln, 10*time.Second)
	log.Info("shutting down")
	stop()
	wg.Wait()
	return err
}
