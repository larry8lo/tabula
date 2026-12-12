// Command tabula serves the Tabula task and reminder app.
package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/larry8lo/tabula/internal/store"
)

//go:embed static templates
var content embed.FS

// buildVersion returns build vcs.revision and vcs.modified settings
func buildVersion() (string, string) {
	info, ok := debug.ReadBuildInfo()
	if ok {
		var revision, modified string
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				modified = setting.Value
			}
		}
		return revision, modified
	}
	return "", ""
}

func run(ctx context.Context, addr string, dbPath string, stderr io.Writer, ready func(net.Addr)) error {
	logger := slog.New(slog.NewTextHandler(stderr, nil))

	// open database
	s, err := store.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}
	defer s.Close()
	a := &api{store: s, logger: logger}
	srv := &http.Server{
		Addr:              addr,
		Handler:           logRequests(logger, recoverPanics(logger, a.routes())),
		ReadHeaderTimeout: 5 * time.Second,  // client must send headers within 5s
		ReadTimeout:       10 * time.Second, // ...and the whole request within 10s
		WriteTimeout:      10 * time.Second, // from end of request headers to end of response
		IdleTimeout:       60 * time.Second, // keep-alive connections closed after 60s idle
	}

	// open port now so we can fail fast if the port is already in use
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}
	if ready != nil {
		ready(ln.Addr())
	}

	// desktop notification only works on MacOS
	notifyFn := osascriptNotify
	if runtime.GOOS != "darwin" {
		notifyFn = func(ctx context.Context, title, message string) error {
			logger.Info("notification skipped (not macOS)", "title", title, "message", message)
			return nil
		}
	}

	// Start generator
	gen := Generator{
		store:  s,
		logger: logger,
		now:    time.Now,
		notify: notifyFn,
	}
	genCtx, stopGen := context.WithCancel(context.Background())
	ticker := time.NewTicker(30 * time.Second)
	var wg sync.WaitGroup
	wg.Go(func() { gen.Run(genCtx, ticker.C) })
	defer func() {
		stopGen()
		wg.Wait()
		ticker.Stop()
	}()

	// run server in a goroutine so we can shut it down gracefully
	revision, modified := buildVersion()
	logger.Info("listening", "addr", ln.Addr(), "vcs.revision", revision, "vcs.modified", modified)
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	// wait for fatal error or graceful shutdown
	select {
	case err := <-errCh:
		return fmt.Errorf("server error: %w", err)
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	// stop accepting connections and wait for existing connections to finish
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	<-errCh // serve
	logger.Info("stopped")

	return nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:5050", "address to listen on")
	dbPath := flag.String("db", "", "SQLite database path (default ~/.tabula/tabula.db)")
	flag.Parse()

	// open in home directory
	path := *dbPath
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, "tabula:", err)
			os.Exit(1)
		}
		dir := filepath.Join(home, ".tabula")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "tabula:", err)
			os.Exit(1)
		}
		path = filepath.Join(dir, "tabula.db")
	}

	// catch signal for shut down
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, *addr, path, os.Stderr, nil); err != nil {
		fmt.Fprintln(os.Stderr, "tabula:", err)
		os.Exit(1)
	}
}
