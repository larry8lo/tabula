package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/larry8lo/tabula/internal/schedule"
	"github.com/larry8lo/tabula/internal/store"
)

// createRecurringTaskRequest represents payload from UI to create a recurring task.
type createRecurringTaskRequest struct {
	Name         string                   `json:"name"`
	Notes        *string                  `json:"notes"`
	ScheduleType string                   `json:"schedule_type"`
	Schedule     schedule.ScheduleDetails `json:"schedule"`
}

// updateRecurringTaskRequest represents payload from UI to update a recurring task.
type updateRecurringTaskRequest struct {
	Name         store.Optional[string]                   `json:"name"`
	Notes        store.Optional[*string]                  `json:"notes"`
	ScheduleType store.Optional[string]                   `json:"schedule_type"`
	Schedule     store.Optional[schedule.ScheduleDetails] `json:"schedule"`
}

// listRecurringTasks returns all recurring tasks.
func (a *api) listRecurringTasks(w http.ResponseWriter, r *http.Request) {
	rts, err := a.store.ListRecurringTasks(r.Context())
	if err != nil {
		a.logger.Error("failed to list recurring tasks", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, rts)
}

// createRecurringTask inserts a new recurring task into database
func (a *api) createRecurringTask(w http.ResponseWriter, r *http.Request) {
	var req createRecurringTaskRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	// validate input fields
	name, err := validateName(req.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	notes := cleanNotes(req.Notes)
	sch, err := schedule.CreateSchedule(req.ScheduleType, req.Schedule)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	rt, err := a.store.CreateRecurringTask(r.Context(), name, notes, sch, time.Now())
	if err != nil {
		a.logger.Error("failed to create recurring task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusCreated, rt)
}

// getRecurringTask returns a recurring task
func (a *api) getRecurringTask(w http.ResponseWriter, r *http.Request) {
	// parse the task ID from the URL path
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rt, err := a.store.GetRecurringTask(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "recurring task not found")
			return
		}
		a.logger.Error("failed to get recurring task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, rt)
}

// updateRecurringTask modifies a recurring task in the database, which has
// side effect of replacing previously schedule instances with new ones.
func (a *api) updateRecurringTask(w http.ResponseWriter, r *http.Request) {
	// parse the task ID from the URL path
	id, ok := pathID(w, r)
	if !ok {
		return
	}

	// decode json payload
	var req updateRecurringTaskRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	rt, err := a.store.GetRecurringTask(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "recurring task not found")
		} else {
			a.logger.Error("failed to get recurring task", "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	// validate fields and build TaskUpdate
	hasUpdates := req.Name.Set || req.Notes.Set || req.ScheduleType.Set || req.Schedule.Set
	if !hasUpdates {
		writeError(w, http.StatusBadRequest, "no updates provided")
		return
	}
	if !req.Name.Set {
		req.Name = store.NewOptional(rt.Name)
	}
	if !req.Notes.Set {
		req.Notes = store.NewOptional(rt.Notes)
	}
	if !req.ScheduleType.Set {
		req.ScheduleType = store.NewOptional(rt.Schedule.Type)
	}
	if !req.Schedule.Set {
		req.Schedule = store.NewOptional(rt.Schedule.Details)
	}
	name, err := validateName(req.Name.Value)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	notes := cleanNotes(req.Notes.Value)
	sch, err := schedule.CreateSchedule(req.ScheduleType.Value, req.Schedule.Value)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	rtu := store.RecurringTaskUpdate{
		Name:            name,
		Notes:           notes,
		ScheduleType:    sch.Type,
		ScheduleDetails: sch.Details,
	}

	// update in DB
	task, err := a.store.UpdateRecurringTask(r.Context(), id, rtu, time.Now())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "recurring task not found")
			return
		}
		a.logger.Error("failed to update recurring task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, task)
}

// deleteRecurringTask removes a recurring task from database.
func (a *api) deleteRecurringTask(w http.ResponseWriter, r *http.Request) {
	// parse the task ID from the URL path
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	err := a.store.DeleteRecurringTask(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		a.logger.Error("failed to delete recurring task", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
