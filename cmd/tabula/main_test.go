package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunServesAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	addrCh := make(chan net.Addr, 1)
	errCh := make(chan error, 1)
	go func() {
		dbPath := filepath.Join(t.TempDir(), "run.db")
		errCh <- run(ctx, "127.0.0.1:0", dbPath, io.Discard, func(a net.Addr) { addrCh <- a })
	}()

	// Wait until the server is listening, or fails, or takes too long.
	var addr net.Addr
	select {
	case addr = <-addrCh:
	case err := <-errCh:
		t.Fatalf("run exited before listening: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server to listen")
	}

	resp, err := http.Get("http://" + addr.String() + "/api/tasks")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "[]" {
		t.Errorf("GET /api/tasks = %d %q, want 200 []", resp.StatusCode, body)
	}

	// Stop it, the way Ctrl-C would, and check it shuts down cleanly.
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Errorf("run returned %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop after cancel")
	}
}

func TestRunPortInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") // occupy a port
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	dbPath := filepath.Join(t.TempDir(), "run.db")
	if err := run(t.Context(), ln.Addr().String(), dbPath, io.Discard, nil); err == nil {
		t.Fatal("run succeeded on a port already in use")
	}
}
