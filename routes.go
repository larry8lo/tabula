package main

import (
	"log/slog"
	"net/http"

	"github.com/larry8lo/tabula/internal/store"
)

type api struct {
	store  *store.Store
	logger *slog.Logger
}

func (a *api) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.FileServerFS(content))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, content, "templates/index.html")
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
