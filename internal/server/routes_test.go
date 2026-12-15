package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/larry8lo/tabula/internal/store"
)

func TestStaticFiles(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "static_test.db"))
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := NewHandler(st, logger)

	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET / want 200, got %d", rec.Code)
	}
	body := rec.Body.String()
	if len(body) == 0 {
		t.Errorf("GET / returned empty body")
	}
	if !strings.Contains(strings.ToLower(body), "<html") {
		t.Errorf("GET / returned body without <html>: %q", body)
	}

	req = httptest.NewRequest("GET", "/static/app.js", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /static/app.js want 200, got %d", rec.Code)
	}
}
