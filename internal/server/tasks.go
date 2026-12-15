package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/larry8lo/tabula/internal/store"
)

// createTaskRequest is payload from UI to create a task.
type createTaskRequest struct {
	Name    string  `json:"name"`
	DueTime string  `json:"due_time"`
	Notes   *string `json:"notes"`
}

// createQuickTaskRequest is payload from UI to quick-create a task.
type createQuickTaskRequest struct {
	Name   string `json:"name"`
	Preset string `json:"preset"`
	Notes  string `json:"notes"`
}

// updateTaskRequest is payload from UI to update a task.
type updateTaskRequest struct {
	Name    store.Optional[string]  `json:"name"`
	DueTime store.Optional[string]  `json:"due_time"`
	Notes   store.Optional[*string] `json:"notes"`
	Status  store.Optional[string]  `json:"status"`
}

// bulkUpdateTaskRequest is payload from UI to bulk-update a task.
type bulkUpdateTaskRequest struct {
	IDs    []int64 `json:"ids"`
	Action string  `json:"action"`
}

// decodeJSON limits the request body to 1MB and parse into JSON.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// pathID parses the {id} path value; on failure it writes a 404 and returns false.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid ID")
		return 0, false
	}
	return id, true
}

// listTasks handles request to get the list of all tasks.
func (a *api) listTasks(w http.ResponseWriter, r *http.Request) {
	tasks, err := a.store.ListTasks(r.Context())
	if err != nil {
		a.logger.Error("failed to list tasks", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, tasks)
}

// createTask handles request to create new task.
func (a *api) createTask(w http.ResponseWriter, r *http.Request) {
	var req createTaskRequest
	if !decodeJSON(w, r, &req) {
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

	task, err := a.store.CreateTask(r.Context(), name, dueTime, notes, time.Now())
	if err != nil {
		a.logger.Error("failed to create task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusCreated, task)
}

// createQuickTask handles request to create new task with preset instead of due time.
func (a *api) createQuickTask(w http.ResponseWriter, r *http.Request) {
	var req createQuickTaskRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	// validate input fields
	name, err := validateName(req.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	dueTime, err := presetDueTime(req.Preset, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	notes := cleanNotes(&req.Notes)

	task, err := a.store.CreateTask(r.Context(), name, dueTime, notes, time.Now())
	if err != nil {
		a.logger.Error("failed to create task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusCreated, task)
}

// updateTask handles request to update fields in a task.
func (a *api) updateTask(w http.ResponseWriter, r *http.Request) {
	// parse the task ID from the URL path
	id, ok := pathID(w, r)
	if !ok {
		return
	}

	// decode json payload
	var req updateTaskRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	// validate fields and build TaskUpdate
	var tu store.TaskUpdate
	hasUpdates := false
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
		status, err := validateStatus(req.Status.Value)
		if err != nil {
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

// deleteTasks handles request to delete a task.
func (a *api) deleteTask(w http.ResponseWriter, r *http.Request) {
	// parse the task ID from the URL path
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	err := a.store.DeleteTask(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		a.logger.Error("failed to delete task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// bulkUpdate handles bulk update and delete requests.
func (a *api) bulkUpdate(w http.ResponseWriter, r *http.Request) {
	// decode body
	var req bulkUpdateTaskRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	if !slices.Contains([]string{"delete", "complete", "cancel"}, req.Action) {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	var err error
	switch req.Action {
	case "delete":
		err = a.store.DeleteTasks(r.Context(), req.IDs)
	case "complete":
		err = a.store.SetTasksStatus(r.Context(), req.IDs, store.StatusComplete)
	case "cancel":
		err = a.store.SetTasksStatus(r.Context(), req.IDs, store.StatusCanceled)
	}
	if err != nil {
		a.logger.Error("failed to bulk update tasks", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
