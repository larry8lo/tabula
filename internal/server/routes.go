// Package server implements the HTTP API for the Tabula application.
package server

import (
	"log/slog"
	"net/http"

	"github.com/larry8lo/tabula/internal/store"
	"github.com/larry8lo/tabula/web"
)

type api struct {
	store  *store.Store
	logger *slog.Logger
}

func (a *api) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.FileServerFS(web.FS))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, web.FS, "templates/index.html")
	})
	mux.HandleFunc("GET /api/tasks", a.listTasks)
	mux.HandleFunc("POST /api/tasks", a.createTask)
	mux.HandleFunc("POST /api/tasks/quick", a.createQuickTask)
	mux.HandleFunc("PATCH /api/tasks/{id}", a.updateTask)
	mux.HandleFunc("DELETE /api/tasks/{id}", a.deleteTask)
	mux.HandleFunc("POST /api/tasks/bulk", a.bulkUpdate)
	mux.HandleFunc("GET /api/recurring", a.listRecurringTasks)
	mux.HandleFunc("GET /api/recurring/{id}", a.getRecurringTask)
	mux.HandleFunc("POST /api/recurring", a.createRecurringTask)
	mux.HandleFunc("PATCH /api/recurring/{id}", a.updateRecurringTask)
	mux.HandleFunc("DELETE /api/recurring/{id}", a.deleteRecurringTask)
	return mux
}

// NewHandler returns an http.Handler that serves the API and static files.
func NewHandler(store *store.Store, logger *slog.Logger) http.Handler {
	a := &api{store: store, logger: logger}
	return logRequests(logger, recoverPanics(logger, a.routes()))
}
