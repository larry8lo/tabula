package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/larry8lo/tabula/internal/store"
)

var errNoErrorField = errors.New("response has no error field")

func newTestAPI(t *testing.T, dbName string) *api {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), dbName))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return &api{
		store:  st,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func sameDay(t1, t2 time.Time) bool {
	return t1.Year() == t2.Year() && t1.Month() == t2.Month() && t1.Day() == t2.Day()
}

func errorMessage(rec *httptest.ResponseRecorder) (string, error) {
	var message map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &message); err != nil {
		return "", err
	}
	value, ok := message["error"]
	if ok {
		return value, nil
	} else {
		return "", errNoErrorField
	}
}

func TestCreateTask(t *testing.T) {

	router := newTestAPI(t, "test_create_task.db").routes()
	req := httptest.NewRequest("POST", "/api/tasks",
		strings.NewReader(`{"name": " Call dentist ", "due_time": "2026-11-18T15:00", "notes": ""}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
	}
	var result store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if result.Name != "Call dentist" {
		t.Errorf("expected task name to be 'Call dentist', got '%s'", result.Name)
	}
	if result.DueTime != "2026-11-18T15:00" {
		t.Errorf("expected task due time to be '2026-11-18T15:00', got '%s'", result.DueTime)
	}
	if result.Notes != nil {
		t.Errorf("expected task notes to be nil, got '%s'", *result.Notes)
	}
	if result.Status != "in_progress" {
		t.Errorf("expected task status to be 'in_progress', got '%s'", result.Status)
	}
}

func TestCreateTaskBadInput(t *testing.T) {

	router := newTestAPI(t, "test_create_task.db").routes()

	// missing name
	req := httptest.NewRequest("POST", "/api/tasks",
		strings.NewReader(`{"name": " ", "due_time": "2026-11-18T15:00", "notes": ""}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected %d for missing name, got %d", http.StatusBadRequest, rec.Code)
	}

	errMsg, err := errorMessage(rec)
	if err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if errMsg != errNameRequired.Error() {
		t.Errorf("expected error message '%s', got '%s'", errNameRequired.Error(), errMsg)
	}

	// missing due date
	req = httptest.NewRequest("POST", "/api/tasks",
		strings.NewReader(`{"name": " New Task ", "due_time": " ", "notes": ""}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected %d for missing name, got %d", http.StatusBadRequest, rec.Code)
	}
	errMsg, err = errorMessage(rec)
	if err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if errMsg != errDueTimeRequired.Error() {
		t.Errorf("expected error message '%s', got '%s'", errDueTimeRequired.Error(), errMsg)
	}

	// invalid due date
	req = httptest.NewRequest("POST", "/api/tasks",
		strings.NewReader(`{"name": " New Task ", "due_time": "2026-11-19", "notes": ""}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected %d for missing name, got %d", http.StatusBadRequest, rec.Code)
	}
	errMsg, err = errorMessage(rec)
	if err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if errMsg != errDueTimeInvalidFormat.Error() {
		t.Errorf("expected error message '%s', got '%s'", errDueTimeInvalidFormat.Error(), errMsg)
	}
}

func TestCreateQuickTask(t *testing.T) {

	router := newTestAPI(t, "test_create_quick_task.db").routes()

	t1 := time.Now()
	req := httptest.NewRequest("POST", "/api/tasks/quick",
		strings.NewReader(`{"name": "Call pharmacy", "preset": "eod", "notes": "Renew Rx"}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	t2 := time.Now()

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
	}
	var result store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if result.Name != "Call pharmacy" {
		t.Errorf("expected task name to be 'Call pharmacy', got '%s'", result.Name)
	}
	if *result.Notes != "Renew Rx" {
		t.Errorf("expected task notes to be 'Renew Rx', got '%s'", *result.Notes)
	}
	if sameDay(t1, t2) {
		eod := time.Date(t1.Year(), t1.Month(), t1.Day(), 23, 59, 59, 0, t1.Location())
		dueTime := eod.Format(store.TimeFormat)
		if result.DueTime != dueTime {
			t.Errorf("expected task due_time to be '%s', got '%s'", dueTime, result.DueTime)
		}
	} else {
		eod1 := time.Date(t1.Year(), t1.Month(), t1.Day(), 23, 59, 59, 0, t1.Location())
		eod2 := time.Date(t1.Year(), t1.Month(), t1.Day(), 23, 59, 59, 0, t1.Location())
		dueTime1 := eod1.Format(store.TimeFormat)
		dueTime2 := eod2.Format(store.TimeFormat)
		if result.DueTime != dueTime1 && result.DueTime != dueTime2 {
			t.Errorf("expected task due_time to be either '%s' or '%s', got '%s'", dueTime1, dueTime2, result.DueTime)
		}
	}
}

func TestCreateQuickTaskBadInput(t *testing.T) {

	router := newTestAPI(t, "test_create_quick_task.db").routes()
	req := httptest.NewRequest("POST", "/api/tasks/quick",
		strings.NewReader(`{"name": "Call pharmacy", "preset": "123x", "notes": "Renew Rx"}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected %d for bad preset, got %d", http.StatusBadRequest, rec.Code)
	}
	errMsg, err := errorMessage(rec)
	if err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if errMsg != errInvalidPreset.Error() {
		t.Errorf("expected error message '%s', got '%s'", errInvalidPreset.Error(), errMsg)
	}
}

func TestListTasks(t *testing.T) {

	router := newTestAPI(t, "test_list_tasks.db").routes()
	req := httptest.NewRequest("POST", "/api/tasks",
		strings.NewReader(`{"name": " Call dentist ", "due_time": "2026-11-18T15:00"}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
	}
	req = httptest.NewRequest("POST", "/api/tasks",
		strings.NewReader(`{"name": " Make cake ", "due_time": "2026-11-12T12:00", "notes": "Need to buy ingredients"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
	}

	req = httptest.NewRequest("GET", "/api/tasks", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusOK, rec.Code, rec.Body)
	}
	var tasks []store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &tasks); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
	if tasks[0].Name != "Make cake" {
		t.Errorf("expected first task name to be 'Make cake', got '%s'", tasks[0].Name)
	}
	if tasks[0].Notes == nil {
		t.Errorf("expected first task notes to be 'Need to buy ingredients', got nil")
	}
	if *tasks[0].Notes != "Need to buy ingredients" {
		t.Errorf("expected first task notes to be 'Need to buy ingredients', got '%v'", tasks[0].Notes)
	}
	if tasks[1].Name != "Call dentist" {
		t.Errorf("expected second task name to be 'Call dentist', got '%s'", tasks[1].Name)
	}
	if tasks[1].Notes != nil {
		t.Errorf("expected second task notes to be '', got '%v'", *tasks[1].Notes)
	}
}

func TestUpdateTask(t *testing.T) {
	router := newTestAPI(t, "test_update_task.db").routes()

	// create a task first and ensure we got 200
	req := httptest.NewRequest("POST", "/api/tasks",
		strings.NewReader(`{"name": " Call dentist ", "due_time": "2026-11-18T15:00", "notes": ""}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
	}
	var task store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &task); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	// update the task and validate
	req = httptest.NewRequest("PATCH", "/api/tasks/"+strconv.FormatInt(task.ID, 10),
		strings.NewReader(`{"name": " Call dentist again ", "due_time": "2026-11-18T17:00", "notes": "Change the appointment time"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusOK, rec.Code, rec.Body)
	}
	var result store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if result.Name != "Call dentist again" {
		t.Errorf("expected task name to be 'Call dentist again', got '%s'", result.Name)
	}
	if result.DueTime != "2026-11-18T17:00" {
		t.Errorf("expected task due time to be '2026-11-18T17:00', got '%s'", result.DueTime)
	}
	if result.Notes == nil {
		t.Errorf("expected task notes to be 'Change the appointment time', got nil")
	}
	if *result.Notes != "Change the appointment time" {
		t.Errorf("expected task notes to be 'Change the appointment time', got '%v'", result.Notes)
	}
	if result.Status != "in_progress" {
		t.Errorf("expected task status to be 'in_progress', got '%s'", result.Status)
	}

	tests := []struct {
		name, path, body string
		wantCode         int
		wantErr          string
	}{
		{
			name:     "unknown id",
			path:     "/api/tasks/9999",
			body:     `{"name": " Call dentist again ", "due_time": "2026-11-18T17:00", "notes": "Change the appointment time"}`,
			wantCode: http.StatusNotFound,
			wantErr:  "task not found",
		},
		{
			name:     "unparseable id",
			path:     "/api/tasks/abc",
			body:     `{"name": " Call dentist again ", "due_time": "2026-11-18T17:00", "notes": "Change the appointment time"}`,
			wantCode: http.StatusNotFound,
			wantErr:  "task not found",
		},
		{
			name:     "no updates provided",
			path:     "/api/tasks/" + strconv.FormatInt(task.ID, 10),
			body:     `{}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "no updates provided",
		},
		{
			name:     "invalid status",
			path:     "/api/tasks/" + strconv.FormatInt(task.ID, 10),
			body:     `{"status": "invalid_status"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  "invalid status",
		},
		{
			name:     "missing name",
			path:     "/api/tasks/" + strconv.FormatInt(task.ID, 10),
			body:     `{"name": " "}`,
			wantCode: http.StatusBadRequest,
			wantErr:  errNameRequired.Error(),
		},
		{
			name:     "invalid due time",
			path:     "/api/tasks/" + strconv.FormatInt(task.ID, 10),
			body:     `{"due_time": "2022-09-12"}`,
			wantCode: http.StatusBadRequest,
			wantErr:  errDueTimeInvalidFormat.Error(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("PATCH", tt.path, strings.NewReader(tt.body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tt.wantCode {
				t.Errorf("expected status code %d, got %d (body: %s)", tt.wantCode, rec.Code, rec.Body)
			}
			errMsg, err := errorMessage(rec)
			if err != nil {
				t.Fatalf("failed to unmarshal response: %v", err)
			}
			if errMsg != tt.wantErr {
				t.Errorf("expected error message '%s', got '%s'", tt.wantErr, errMsg)
			}
		})
	}

}

func TestComputePresetDue(t *testing.T) {

	tests := []struct {
		name        string
		preset      string
		now         time.Time
		wantDueDate string
		wantErr     error
	}{
		{
			name:        "15m in same day",
			preset:      "15m",
			now:         time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			wantDueDate: "2026-11-01T16:30",
		},
		{
			name:        "15m crossing day boundary",
			preset:      "15m",
			now:         time.Date(2026, time.November, 1, 23, 55, 0, 0, time.UTC),
			wantDueDate: "2026-11-02T00:10",
		},
		{
			name:        "1h",
			preset:      "1h",
			now:         time.Date(2026, time.November, 1, 23, 55, 0, 0, time.UTC),
			wantDueDate: "2026-11-02T00:55",
		},
		{
			name:        "4h",
			preset:      "4h",
			now:         time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			wantDueDate: "2026-11-01T20:15",
		},
		{
			name:        "eod",
			preset:      "eod",
			now:         time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			wantDueDate: "2026-11-01T23:59",
		},
		{
			name:        "eot",
			preset:      "eot",
			now:         time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			wantDueDate: "2026-11-02T23:59",
		},
		{
			name:        "eow from sunday",
			preset:      "eow",
			now:         time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			wantDueDate: "2026-11-01T23:59",
		},
		{
			name:        "eow from monday",
			preset:      "eow",
			now:         time.Date(2026, time.November, 2, 16, 15, 0, 0, time.UTC),
			wantDueDate: "2026-11-08T23:59",
		},
		{
			name:        "eow from saturday",
			preset:      "eow",
			now:         time.Date(2026, time.November, 7, 16, 15, 0, 0, time.UTC),
			wantDueDate: "2026-11-08T23:59",
		},
		{
			name:    "invalid preset",
			preset:  "2d",
			now:     time.Date(2026, time.November, 1, 23, 55, 0, 0, time.UTC),
			wantErr: errInvalidPreset,
		},
		{
			name:    "preset required",
			preset:  "",
			now:     time.Date(2026, time.November, 1, 23, 55, 0, 0, time.UTC),
			wantErr: errPresetRequired,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dueDate, err := convertPresetToDueTime(tt.preset, tt.now)
			if tt.wantErr != nil {
				if err == nil {
					t.Errorf("expected error %q, got %q", tt.wantErr, err)
				}
			} else {
				if err != nil {
					t.Fatalf("failed to compute due date: %v", err)
				}
				if dueDate != tt.wantDueDate {
					t.Errorf("expected due date %q, got %q", tt.wantDueDate, dueDate)
				}
			}
		})
	}

}

func TestDeleteTask(t *testing.T) {
	router := newTestAPI(t, "test_delete.db").routes()

	body := `{"name": "Work out", "due_time": "2026-11-01T15:00", "notes": ""}`
	req := httptest.NewRequest("POST", "/api/tasks", strings.NewReader(body))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
	}
	var task store.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &task); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	tests := []struct {
		name       string
		id         string
		wantStatus int
	}{
		{
			name:       "delete valid tasks",
			id:         strconv.FormatInt(task.ID, 10),
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "delete non-existing tasks",
			id:         strconv.FormatInt(task.ID+111, 10),
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "delete non-numeric tasks",
			id:         "abc",
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("DELETE", fmt.Sprintf("/api/tasks/%s", tt.id), strings.NewReader(body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Errorf("expected status code %d, got %d (body: %s)", tt.wantStatus, rec.Code, rec.Body)
			}
		})
	}
}

func TestBulkUpdate(t *testing.T) {
	router := newTestAPI(t, "test_bulk_update_task.db").routes()

	// create five tasks
	var tasks []store.Task
	for i := range 5 {
		name := fmt.Sprintf("Task %d", i+1)
		dueTime := fmt.Sprintf("2026-11-%02dT15:00", i+1)
		body := fmt.Sprintf(`{"name": "%s", "due_time": "%s", "notes": ""}`, name, dueTime)
		req := httptest.NewRequest("POST", "/api/tasks", strings.NewReader(body))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
		}
		var result store.Task
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatalf("failed to unmarshal response: %v", err)
		}
		tasks = append(tasks, result)
	}

	// test cases
	testCases := []struct {
		name       string
		ids        string
		action     string
		wantStatus int
	}{
		{
			name:       "complete tasks 0 and 2",
			ids:        fmt.Sprintf("%d,%d", tasks[0].ID, tasks[2].ID),
			action:     "complete",
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "cancel tasks 1 and 4",
			ids:        fmt.Sprintf("%d,%d", tasks[1].ID, tasks[4].ID),
			action:     "cancel",
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "delete task 3",
			ids:        fmt.Sprintf("%d", tasks[3].ID),
			action:     "delete",
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "invalid action",
			ids:        fmt.Sprintf("%d", tasks[1].ID),
			action:     "delay",
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "missing tasks",
			ids:        "",
			action:     "complete",
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "non-numeric task IDs",
			ids:        `"abc"`,
			action:     "cancel",
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"action": "%s", "ids": [%s]}`, tt.action, tt.ids)
			req := httptest.NewRequest("POST", "/api/tasks/bulk", strings.NewReader(body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("expected status code %d, got %d (body: %s, input: %s)", tt.wantStatus, rec.Code, rec.Body, body)
			}
		})
	}
}
