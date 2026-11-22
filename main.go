// Command tabula serves the Tabula task and reminder app.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/larry8lo/tabula/internal/store"
)

var validStatuses = []string{
	store.StatusInProgress,
	store.StatusComplete,
	store.StatusCanceled,
}

var errNameRequired = errors.New("name is required")
var errDueTimeRequired = errors.New("due_time is required")
var errDueTimeInvalidFormat = errors.New("invalid due_time format")
var errPresetRequired = errors.New("preset is required")
var errInvalidPreset = errors.New("invalid preset")

//go:embed static templates
var content embed.FS

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// logRequests logs the method, path, status, and duration of each request.
func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r) // run the real handler, with our wrapped writer

		logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration", time.Since(start),
		)
	})
}

type api struct {
	store  *store.Store
	logger *slog.Logger
}

type createTaskRequest struct {
	Name    string  `json:"name"`
	DueTime string  `json:"due_time"`
	Notes   *string `json:"notes"`
}

type createQuickTaskRequest struct {
	Name   string `json:"name"`
	Preset string `json:"preset"`
	Notes  string `json:"notes"`
}

type updateTaskRequest struct {
	Name    store.Optional[string]  `json:"name"`
	DueTime store.Optional[string]  `json:"due_time"`
	Notes   store.Optional[*string] `json:"notes"`
	Status  store.Optional[string]  `json:"status"`
}

type bulkUpdateTaskRequest struct {
	Ids    []int64 `json:"ids"`
	Action string  `json:"action"`
}

func validateName(name string) (string, error) {
	s := strings.TrimSpace(name)
	if s == "" {
		return s, errNameRequired
	}
	return s, nil
}

func validateDueTime(dueTime string) (string, error) {
	s := strings.TrimSpace(dueTime)
	if s == "" {
		return s, errDueTimeRequired
	}
	if _, err := time.Parse(time.RFC3339, s); err == nil {
		return s, nil // RFC3339 also accepts the browser's fractional seconds
	}
	if _, err := time.Parse(store.TimeFormat, s); err == nil {
		return s, nil
	}
	return s, errDueTimeInvalidFormat
}

func convertPresetToDueTime(preset string, now time.Time) (string, error) {
	s := strings.TrimSpace(preset)
	if s == "" {
		return s, errPresetRequired
	}

	var dueDate time.Time
	switch s {
	case "15m":
		dueDate = now.Add(15 * time.Minute)
	case "1h":
		dueDate = now.Add(1 * time.Hour)
	case "4h":
		dueDate = now.Add(4 * time.Hour)
	case "eod":
		dueDate = time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
	case "eot":
		tomorrow := now.AddDate(0, 0, 1)
		dueDate = time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 23, 59, 59, 0, now.Location())
	case "eow":
		// sunday is end of week
		daysToSunday := (7 - int(now.Weekday())) % 7
		nextSunday := now.AddDate(0, 0, daysToSunday)
		dueDate = time.Date(nextSunday.Year(), nextSunday.Month(), nextSunday.Day(), 23, 59, 59, 0, now.Location())
	default:
		return s, errInvalidPreset
	}
	return dueDate.Format(store.TimeFormat), nil
}

func cleanNotes(notes *string) *string {
	if notes == nil {
		return nil
	}
	s := strings.TrimSpace(*notes)
	if s == "" {
		return nil
	}
	return &s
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
	return mux
}

func (a *api) listTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := a.store.ListTasks(r.Context())
	if err != nil {
		a.logger.Error("failed to list tasks", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (a *api) createTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		a.logger.Error("failed to decode request body", "error", err)
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// validate input fields
	name, err := validateName(req.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dueTime, err := validateDueTime(req.DueTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	notes := cleanNotes(req.Notes)

	task, err := a.store.CreateTask(r.Context(), name, dueTime, notes)
	if err != nil {
		a.logger.Error("failed to create task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusCreated, task)
}

func (a *api) createQuickTask(w http.ResponseWriter, r *http.Request) {
	var req createQuickTaskRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		a.logger.Error("failed to decode request body", "error", err)
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// validate input fields
	name, err := validateName(req.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dueTime, err := convertPresetToDueTime(req.Preset, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	notes := cleanNotes(&req.Notes)

	task, err := a.store.CreateTask(r.Context(), name, dueTime, notes)
	if err != nil {
		a.logger.Error("failed to create task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusCreated, task)
}

func (a *api) updateTask(w http.ResponseWriter, r *http.Request) {

	// parse the task ID from the URL path
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}

	// decode json payload
	var req updateTaskRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		a.logger.Error("failed to decode request body", "error", err)
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// validate fields and build TaskUpdate
	var tu store.TaskUpdate
	var hasUpdates = false
	if req.Name.Set {
		name, err := validateName(req.Name.Value)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		tu.Name = store.NewOptional(name)
		hasUpdates = true
	}
	if req.DueTime.Set {
		dueTime, err := validateDueTime(req.DueTime.Value)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		tu.DueTime = store.NewOptional(dueTime)
		hasUpdates = true
	}
	if req.Notes.Set {
		notes := cleanNotes(req.Notes.Value)
		tu.Notes = store.NewOptional(notes)
		hasUpdates = true
	}
	if req.Status.Set {
		status := strings.TrimSpace(req.Status.Value)
		if !slices.Contains(validStatuses, status) {
			writeError(w, http.StatusBadRequest, "invalid status")
			return
		}
		tu.Status = store.NewOptional(status)
		hasUpdates = true
	}

	// no updates return error
	if !hasUpdates {
		writeError(w, http.StatusBadRequest, "no updates provided")
		return
	}

	// update in DB
	task, err := a.store.UpdateTask(r.Context(), id, tu)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "task not found")
			return
		}
		a.logger.Error("failed to update task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, task)
}

func (a *api) deleteTask(w http.ResponseWriter, r *http.Request) {
	// parse the task ID from the URL path
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	err = a.store.DeleteTask(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		a.logger.Error("failed to delete task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) bulkUpdate(w http.ResponseWriter, r *http.Request) {

	// decode body
	var req bulkUpdateTaskRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		a.logger.Error("failed to decode request body", "error", err)
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if !slices.Contains([]string{"delete", "complete", "cancel"}, req.Action) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	if len(req.Ids) == 0 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	var err error
	switch req.Action {
	case "delete":
		err = a.store.BulkDeleteTask(r.Context(), req.Ids)
	case "complete":
		err = a.store.BulkUpdateTaskStatus(r.Context(), req.Ids, store.StatusComplete)
	case "cancel":
		err = a.store.BulkUpdateTaskStatus(r.Context(), req.Ids, store.StatusCanceled)
	}
	if err != nil {
		a.logger.Error("failed to bulk update tasks", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func run(addr string, dbPath string) error {

	// create logger
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	// catch signal for shut down
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// open database
	s, err := store.Open(ctx, dbPath)
	if err != nil {
		logger.Error("failed to open database", "error", err)
		return fmt.Errorf("failed to open database: %w", err)
	}
	defer s.Close()
	a := &api{store: s, logger: logger}
	srv := &http.Server{Addr: addr, Handler: logRequests(logger, a.routes())}

	// open port now so we can fail fast if the port is already in use
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		logger.Error("failed to listen", "error", err)
		return fmt.Errorf("failed to listen: %w", err)
	}

	// run server in a goroutine so we can shut it down gracefully
	logger.Info("listening", "addr", srv.Addr)
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	// wait for fatal error or graceful shutdown
	select {
	case err := <-errCh:
		logger.Error("server error", "error", err)
		return fmt.Errorf("server error: %w", err)
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	// stop accepting connections and wait for existing connections to finish
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown timed out", "error", err)
		return fmt.Errorf("shutdown timed out: %w", err)
	}
	<-errCh // wait for ListenAndServe to return
	logger.Info("stopped")

	return nil
}

func main() {
	addr := flag.String("addr", "127.0.0.1:5050", "address to listen on")
	dbPath := flag.String("db", "", "SQLite database path (default ~/.tabula/tabula.db)")
	flag.Parse()
	if err := run(*addr, *dbPath); err != nil {
		fmt.Fprintln(os.Stderr, "tabula:", err)
		os.Exit(1)
	}
}
