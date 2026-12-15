package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/larry8lo/tabula/internal/schedule"
)

type recurringTask struct {
	ID           int64                    `json:"id"`
	Name         string                   `json:"name"`
	Notes        *string                  `json:"notes"`
	ScheduleType string                   `json:"schedule_type"`
	Schedule     schedule.ScheduleDetails `json:"schedule"`
}

func pclock(h, m int) *schedule.Clock {
	c := schedule.Clock{Hour: h, Minute: m}
	return &c
}

func TestCreateRecurringTask(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantResult recurringTask
	}{
		{
			name:       "successful create",
			body:       `{"name": " Make dinner ", "notes": "Ask for protein", "schedule_type": "daily", "schedule": {"times": ["18:30"]}}`,
			wantStatus: http.StatusCreated,
			wantResult: recurringTask{
				Name:         "Make dinner",
				Notes:        new("Ask for protein"),
				ScheduleType: schedule.ScheduleTypeDaily,
				Schedule: schedule.ScheduleDetails{
					Times: []schedule.Clock{{Hour: 18, Minute: 30}},
				},
			},
		},
		{
			name:       "empty name",
			body:       `{"name": "  ", "notes": "Ask for protein", "schedule_type": "daily", "schedule": {"times": ["18:30"]}}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid schedule type",
			body:       `{"name": "Make dinner", "notes": "Ask for protein", "schedule_type": "biweekly", "schedule": {"times": ["18:30"]}}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid schedule combination",
			body:       `{"name": "Make dinner", "notes": "Ask for protein", "schedule_type": "daily", "schedule": {"days": [3, 5]}}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid schedule value",
			body:       `{"name": "Make dinner", "notes": "Ask for protein", "schedule_type": "weekly", "schedule": {"days": [15, 30]}}`,
			wantStatus: http.StatusBadRequest,
		},
	}

	router := newTestAPI(t, "test_create_recurring_task.db").routes()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/recurring", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("want status code %d, got %d (body: %s)", tt.wantStatus, rec.Code, rec.Body)
			}
			if tt.wantStatus != http.StatusCreated {
				return
			}
			var result recurringTask
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatalf("failed to unmarshal response: %v", err)
			}
			if result.Name != tt.wantResult.Name {
				t.Errorf("want recurring task name to be '%s', got '%s'", tt.wantResult.Name, result.Name)
			}
			if !reflect.DeepEqual(result.Notes, tt.wantResult.Notes) {
				t.Errorf("want recurring task notes to be %v, got %v", tt.wantResult.Notes, result.Notes)
			}
			if result.ScheduleType != tt.wantResult.ScheduleType {
				t.Errorf("want task status to be '%s', got '%s'", tt.wantResult.ScheduleType, result.ScheduleType)
			}
			if !reflect.DeepEqual(result.Schedule, tt.wantResult.Schedule) {
				t.Errorf("want task status to be %v, got %v", tt.wantResult.Schedule, result.Schedule)
			}
		})
	}
}

func TestGetRecurringTask(t *testing.T) {
	router := newTestAPI(t, "test_get_recurring_task.db").routes()
	req := httptest.NewRequest("POST", "/api/recurring",
		strings.NewReader(`
		{"name": "Make dinner", 
		"notes": "Ask for protein", 
		"schedule_type": "daily", 
		"schedule": {"times": ["18:30"]}}
		`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("want status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
	}
	var rt recurringTask
	if err := json.Unmarshal(rec.Body.Bytes(), &rt); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantResult recurringTask
	}{
		{
			name:       "successful get",
			path:       "/api/recurring/" + strconv.FormatInt(rt.ID, 10),
			wantStatus: http.StatusOK,
			wantResult: recurringTask{
				Name:         "Make dinner",
				Notes:        new("Ask for protein"),
				ScheduleType: schedule.ScheduleTypeDaily,
				Schedule: schedule.ScheduleDetails{
					Times: []schedule.Clock{{Hour: 18, Minute: 30}},
				},
			},
		},
		{
			name:       "invalid ID",
			path:       "/api/recurring/" + strconv.FormatInt(rt.ID+999, 10),
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "nonnumeric ID",
			path:       "/api/recurring/abc",
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req = httptest.NewRequest("GET", tt.path, nil)
			rec = httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("want status code %d, got %d (body: %s)", tt.wantStatus, rec.Code, rec.Body)
			}
			if tt.wantStatus != http.StatusOK {
				return
			}
			var result recurringTask
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatalf("failed to unmarshal response: %v", err)
			}
			if result.Name != tt.wantResult.Name {
				t.Errorf("want recurring task name to be '%s', got '%s'", tt.wantResult.Name, result.Name)
			}
			if !reflect.DeepEqual(result.Notes, tt.wantResult.Notes) {
				t.Errorf("want recurring task notes to be %v, got %v", tt.wantResult.Notes, result.Notes)
			}
			if result.ScheduleType != tt.wantResult.ScheduleType {
				t.Errorf("want task status to be '%s', got '%s'", tt.wantResult.ScheduleType, result.ScheduleType)
			}
			if !reflect.DeepEqual(result.Schedule, tt.wantResult.Schedule) {
				t.Errorf("want task status to be %v, got %v", tt.wantResult.Schedule, result.Schedule)
			}
		})
	}
}

func createRecurringTasks(t *testing.T, router http.Handler, payloads []string) ([]int64, error) {
	ids := make([]int64, len(payloads))
	for i, s := range payloads {
		req := httptest.NewRequest("POST", "/api/recurring", strings.NewReader(s))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			return nil, fmt.Errorf("want status code %d, got %d (body: %s)", http.StatusCreated, rec.Code, rec.Body)
		}
		var rt recurringTask
		if err := json.Unmarshal(rec.Body.Bytes(), &rt); err != nil {
			return nil, err
		}
		ids[i] = rt.ID
	}
	return ids, nil
}

func idToMap(ids []int64) map[int64]int {
	m := make(map[int64]int)
	for i := range ids {
		m[ids[i]] = i
	}
	return m
}

func mapFunc[T, U any](s []T, f func(T) U) []U {
	r := make([]U, len(s))
	for i, e := range s {
		r[i] = f(e)
	}
	return r
}

func TestListRecurringTask(t *testing.T) {
	type inputInfo struct {
		body       string
		wantStatus int
		wantResult recurringTask
	}
	seeds := []inputInfo{
		{
			body:       `{"name": " Make dinner ", "notes": "Ask for protein", "schedule_type": "daily", "schedule": {"times": ["18:30"]}}`,
			wantStatus: http.StatusCreated,
			wantResult: recurringTask{
				Name:         "Make dinner",
				Notes:        new("Ask for protein"),
				ScheduleType: schedule.ScheduleTypeDaily,
				Schedule: schedule.ScheduleDetails{
					Times: []schedule.Clock{{Hour: 18, Minute: 30}},
				},
			},
		},
		{
			body:       `{"name": "Call Paul", "notes": "Get update", "schedule_type": "weekly", "schedule": {"days": [4], "time": "9:00"}}`,
			wantStatus: http.StatusCreated,
			wantResult: recurringTask{
				Name:         "Call Paul",
				Notes:        new("Get update"),
				ScheduleType: schedule.ScheduleTypeWeekly,
				Schedule: schedule.ScheduleDetails{
					Days: []int{schedule.Friday},
					Time: pclock(9, 0),
				},
			},
		},
		{
			body:       `{"name": "Pay Bills", "notes": "Check bank", "schedule_type": "monthly", "schedule": {"days": [1], "time": "16:30"}}`,
			wantStatus: http.StatusCreated,
			wantResult: recurringTask{
				Name:         "Pay Bills",
				Notes:        new("Check bank"),
				ScheduleType: schedule.ScheduleTypeMonthly,
				Schedule: schedule.ScheduleDetails{
					Days: []int{1},
					Time: pclock(16, 30),
				},
			},
		},
	}

	router := newTestAPI(t, "test_list_recurring_task.db").routes()
	ids, err := createRecurringTasks(t, router, mapFunc(seeds, func(s inputInfo) string { return s.body }))
	if err != nil {
		t.Fatal(err)
	}
	idmap := idToMap(ids)

	req := httptest.NewRequest("GET", "/api/recurring", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("want status code %d, got %d (body: %s)", http.StatusOK, rec.Code, rec.Body)
	}
	var results []recurringTask
	if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("want 3 recurring tasks, got %d", len(results))
	}
	for _, result := range results {
		match, ok := idmap[result.ID]
		if !ok {
			t.Fatalf("unknown recurring task %v", result)
		}
		want := seeds[match].wantResult
		if result.Name != want.Name {
			t.Errorf("want recurring task name to be '%s', got '%s'", want.Name, result.Name)
		}
		if !reflect.DeepEqual(result.Notes, want.Notes) {
			t.Errorf("want recurring task notes to be %v, got %v", want.Notes, result.Notes)
		}
		if result.ScheduleType != want.ScheduleType {
			t.Errorf("want task status to be '%s', got '%s'", want.ScheduleType, result.ScheduleType)
		}
		if !reflect.DeepEqual(result.Schedule, want.Schedule) {
			t.Errorf("want task status to be %v, got %v", want.Schedule, result.Schedule)
		}
	}
}

func TestUpdateRecurringTask(t *testing.T) {
	payloads := []string{
		`{"name": " Make dinner ", "notes": "Ask for protein", "schedule_type": "daily", "schedule": {"times": ["18:30"]}}`,
		`{"name": "Call Paul", "notes": "Get update", "schedule_type": "weekly", "schedule": {"days": [4], "time": "9:00"}}`,
		`{"name": "Pay Bills", "notes": "Check bank", "schedule_type": "monthly", "schedule": {"days": [1], "time": "16:30"}}`,
	}
	router := newTestAPI(t, "test_update_recurring_task.db").routes()
	ids, err := createRecurringTasks(t, router, payloads)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		path       string
		orig       string
		update     string
		wantStatus int
		wantError  string
	}{
		{
			name:       "update nominal",
			path:       "/api/recurring/" + strconv.FormatInt(ids[0], 10),
			orig:       payloads[0],
			update:     `{"name": "Make dinner for family", "notes": "Choose something", "schedule_type": "daily", "schedule": {"times": ["18:00"]}}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "update partial",
			path:       "/api/recurring/" + strconv.FormatInt(ids[0], 10),
			orig:       payloads[0],
			update:     `{"name": "Do something"}`,
			wantStatus: http.StatusOK,
		},
		{
			name:       "update unknown ID",
			path:       "/api/recurring/" + strconv.FormatInt(ids[0]+10, 10),
			orig:       payloads[0],
			update:     `{"name": "Make dinner for family", "notes": "Choose something", "schedule_type": "daily", "schedule": {"times": ["18:00"]}}`,
			wantStatus: http.StatusNotFound,
			wantError:  "recurring task not found",
		},
		{
			name:       "update non-numeric ID",
			path:       "/api/recurring/x" + strconv.FormatInt(ids[0], 10),
			orig:       payloads[0],
			update:     `{"name": "Make dinner for family", "notes": "Choose something", "schedule_type": "daily", "schedule": {"times": ["18:00"]}}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "invalid ID",
		},
		{
			name:       "update no payload",
			path:       "/api/recurring/" + strconv.FormatInt(ids[0], 10),
			orig:       payloads[0],
			update:     `{}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "no updates provided",
		},
		{
			name:       "update invalid name",
			path:       "/api/recurring/" + strconv.FormatInt(ids[0], 10),
			orig:       payloads[0],
			update:     `{"name": "  "}`,
			wantStatus: http.StatusBadRequest,
			wantError:  errNameRequired.Error(),
		},
		{
			name:       "update invalid schedule type",
			path:       "/api/recurring/" + strconv.FormatInt(ids[0], 10),
			orig:       payloads[0],
			update:     `{"name": "Make dinner", "notes": "Whatever", "schedule_type": "biweekly"}`,
			wantStatus: http.StatusBadRequest,
			wantError:  schedule.ErrInvalidScheduleType.Error(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("PATCH", tt.path, strings.NewReader(tt.update))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Errorf("want status code %d, got %d (body: %s)", tt.wantStatus, rec.Code, rec.Body)
			}
			if tt.wantStatus != http.StatusOK {
				if tt.wantError != "" {
					msg, err := errorMessage(rec)
					if err != nil {
						t.Fatalf("failed to unmarshal error message: %v", err)
					}
					if msg != tt.wantError {
						t.Errorf("want error '%s', got '%s'", tt.wantError, msg)
					}
				}
				return
			}
			var orig createRecurringTaskRequest
			if err := json.Unmarshal([]byte(tt.orig), &orig); err != nil {
				t.Fatalf("failed to unmarshal orig: %v", err)
			}
			var want updateRecurringTaskRequest
			if err := json.Unmarshal([]byte(tt.update), &want); err != nil {
				t.Fatalf("failed to unmarshal want: %v", err)
			}
			var result recurringTask
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatalf("failed to unmarshal response: %v", err)
			}
			if want.Name.Set && result.Name != want.Name.Value {
				t.Errorf("want name '%s', got '%s'", want.Name.Value, result.Name)
			}
			if want.Notes.Set && !reflect.DeepEqual(result.Notes, want.Notes.Value) {
				t.Errorf("want name %v, got %v", want.Notes.Value, result.Notes)
			}
			if want.ScheduleType.Set && result.ScheduleType != want.ScheduleType.Value {
				t.Errorf("want name '%s', got '%s'", want.ScheduleType.Value, result.ScheduleType)
			}
			if want.Schedule.Set && !reflect.DeepEqual(result.Schedule, want.Schedule.Value) {
				t.Errorf("want name %v, got %v", want.Schedule.Value, result.Schedule)
			}
		})
	}

}

func TestDeleteRecurringTask(t *testing.T) {
	payloads := []string{
		`{"name": " Make dinner ", "notes": "Ask for protein", "schedule_type": "daily", "schedule": {"times": ["18:30"]}}`,
		`{"name": "Call Paul", "notes": "Get update", "schedule_type": "weekly", "schedule": {"days": [4], "time": "9:00"}}`,
		`{"name": "Pay Bills", "notes": "Check bank", "schedule_type": "monthly", "schedule": {"days": [1], "time": "16:30"}}`,
	}
	router := newTestAPI(t, "test_delete_recurring_task.db").routes()
	ids, err := createRecurringTasks(t, router, payloads)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		path       string
		wantStatus int
	}{
		{
			name:       "delete nominal",
			path:       "/api/recurring/" + strconv.FormatInt(ids[0], 10),
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "delete unknown ID",
			path:       "/api/recurring/" + strconv.FormatInt(ids[0]+10, 10),
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "delete non-numeric ID",
			path:       "/api/recurring/x" + strconv.FormatInt(ids[0], 10),
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("DELETE", tt.path, nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("want status code %d, got %d (body: %s)", tt.wantStatus, rec.Code, rec.Body)
			}
			if tt.wantStatus != http.StatusNoContent {
				return
			}
		})
	}

	req := httptest.NewRequest("GET", "/api/recurring", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("want status code %d, got %d (body: %s)", http.StatusOK, rec.Code, rec.Body)
	}
	var results []recurringTask
	if err := json.Unmarshal(rec.Body.Bytes(), &results); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("want 2 recurring tasks, got %d", len(results))
	}

	i := slices.IndexFunc(results, func(t recurringTask) bool {
		return t.ID == ids[0]
	})
	if i != -1 {
		t.Fatalf("want recurring task %d removed, got it in list", ids[0])
	}
}
