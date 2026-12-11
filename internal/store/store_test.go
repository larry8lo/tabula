package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/larry8lo/tabula/internal/schedule"
)

type testStore struct {
	path string
	ctx  context.Context
	st   *Store
}

func openTestStore(t *testing.T, db string) (*testStore, error) {
	return openTestStoreAbsPath(t, filepath.Join(t.TempDir(), db))
}

func openTestStoreAbsPath(t *testing.T, path string) (*testStore, error) {
	t.Helper()
	ctx := t.Context()
	st, err := Open(ctx, path)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { st.Close() })
	return &testStore{path, ctx, st}, nil
}

func dailySchedule(clks []schedule.Clock) schedule.Schedule {
	return schedule.Schedule{
		Type: schedule.ScheduleTypeDaily,
		Details: schedule.ScheduleDetails{
			Times: clks,
		},
	}
}

func weeklySchedule(days []int, clk schedule.Clock) schedule.Schedule {
	return schedule.Schedule{
		Type: schedule.ScheduleTypeWeekly,
		Details: schedule.ScheduleDetails{
			Days: days,
			Time: &clk,
		},
	}
}

func monthlySchedule(days []int, clk schedule.Clock) schedule.Schedule {
	return schedule.Schedule{
		Type: schedule.ScheduleTypeMonthly,
		Details: schedule.ScheduleDetails{
			Days: days,
			Time: &clk,
		},
	}
}

func TestListTasks(t *testing.T) {
	ts, err := openTestStore(t, "store_list_test1.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	// Insert a task into the database for testing
	_, err = ts.st.db.ExecContext(ts.ctx, `
		INSERT INTO tasks (name, due_time, status, created_at, notes)
		VALUES (?, ?, ?, ?, ?)
	`, "Test Task 1", "2024-06-01T12:00", "in_progress", "2024-05-01T12:00", nil)
	if err != nil {
		t.Fatalf("failed to insert first task: %v", err)
	}

	// Insert second task into the database for testing
	_, err = ts.st.db.ExecContext(ts.ctx, `
		INSERT INTO tasks (name, due_time, status, created_at, notes)
		VALUES (?, ?, ?, ?, ?)
	`, "Test Task 2", "2024-08-01T12:00", "in_progress", "2024-07-01T12:00", "Test notes for task 2")
	if err != nil {
		t.Fatalf("failed to insert second task: %v", err)
	}

	tasks, err := ts.st.ListTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("want 2 tasks, got %d", len(tasks))
	}
	if tasks[0].Name != "Test Task 1" {
		t.Errorf("want first task name to be 'Test Task 1', got '%s'", tasks[0].Name)
	}
	if tasks[0].Notes != nil {
		t.Errorf("want first task notes to be nil, got '%v'", *tasks[0].Notes)
	}
	if tasks[1].Name != "Test Task 2" {
		t.Errorf("want second task name to be 'Test Task 2', got '%s'", tasks[1].Name)
	}
	if tasks[1].Notes == nil {
		t.Fatalf("want second task notes to be 'Test notes for task 2', got nil")
	}
	if *tasks[1].Notes != "Test notes for task 2" {
		t.Errorf("want second task notes to be 'Test notes for task 2', got '%v'", tasks[1].Notes)
	}
}

func TestListTasksEmpty(t *testing.T) {
	ts, err := openTestStore(t, "store_list_test2.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	tasks, err := ts.st.ListTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if tasks == nil {
		t.Fatalf("want tasks slice to be non-nil")
	}
	if len(tasks) != 0 {
		t.Fatalf("want 0 tasks, got %d", len(tasks))
	}
}

func TestCreateTask(t *testing.T) {
	ts, err := openTestStore(t, "store_create_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	name := "New Task 3"
	dueTime := "2024-09-01T12:00"
	notes := "This is a test task."

	task, err := ts.st.CreateTask(ts.ctx, name, dueTime, &notes, time.Now())
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task.Name != name {
		t.Errorf("want task name to be '%s', got '%s'", name, task.Name)
	}
	if task.DueTime != dueTime {
		t.Errorf("want task due time to be '%s', got '%s'", dueTime, task.DueTime)
	}
}

func TestUpdateTask(t *testing.T) {
	ts, err := openTestStore(t, "store_update_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	// Create a task to update
	task, err := ts.st.CreateTask(ts.ctx, "Original Task", "2024-10-01T12:00", nil, time.Now())
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task.Name != "Original Task" {
		t.Errorf("want task name to be 'Original Task', got '%s'", task.Name)
	}
	if task.DueTime != "2024-10-01T12:00" {
		t.Errorf("want task due time to be '2024-10-01T12:00', got '%s'", task.DueTime)
	}
	if task.Notes != nil {
		t.Errorf("want task notes to be nil, got '%s'", *task.Notes)
	}

	// Update the task
	notes := "Updated notes"
	update := TaskUpdate{
		Name:    NewOptional("Updated Task"),
		DueTime: NewOptional("2024-11-01T12:00"),
		Notes:   NewOptional(&notes),
	}

	updatedTask, err := ts.st.UpdateTask(ts.ctx, task.ID, update)
	if err != nil {
		t.Fatalf("UpdateTask failed: %v", err)
	}
	if updatedTask.Name != "Updated Task" {
		t.Errorf("want updated task name to be 'Updated Task', got '%s'", updatedTask.Name)
	}
	if updatedTask.DueTime != "2024-11-01T12:00" {
		t.Errorf("want updated task due time to be '2024-11-01T12:00', got '%s'", updatedTask.DueTime)
	}
	if updatedTask.Notes == nil {
		t.Errorf("want updated task notes to be 'Updated notes', got nil")
	}
	if *updatedTask.Notes != "Updated notes" {
		t.Errorf("want updated task notes to be 'Updated notes', got '%v'", updatedTask.Notes)
	}
	if updatedTask.Status != task.Status {
		t.Errorf("want updated task status to remain '%s', got '%s'", task.Status, updatedTask.Status)
	}
}

func TestDeleteTask(t *testing.T) {
	ts, err := openTestStore(t, "store_delete_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer ts.st.Close()

	// Create a task to update
	task, err := ts.st.CreateTask(ts.ctx, "Original Task", "2024-10-01T12:00", nil, time.Now())
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task.Name != "Original Task" {
		t.Errorf("want task name to be 'Original Task', got '%s'", task.Name)
	}
	if task.DueTime != "2024-10-01T12:00" {
		t.Errorf("want task due time to be '2024-10-01T12:00', got '%s'", task.DueTime)
	}
	if task.Notes != nil {
		t.Errorf("want task notes to be nil, got '%s'", *task.Notes)
	}

	// delete existing task
	err = ts.st.DeleteTask(ts.ctx, task.ID)
	if err != nil {
		t.Errorf("want task to be deleted, but had error %v", err)
	}

	// delete non-existing task
	err = ts.st.DeleteTask(ts.ctx, 999)
	if err == nil {
		t.Errorf("want task deletion to fail, but got success")
	}
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want task deletion to return %v, got %v", ErrNotFound, err)
	}
}

func TestSetTasksStatus(t *testing.T) {
	ts, err := openTestStore(t, "store_bulk_update_status_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer ts.st.Close()

	// Create a bunch of tasks to update
	var tasks []Task
	for i := range 3 {
		name := fmt.Sprintf("Task %d", i+1)
		dueDate := fmt.Sprintf("2024-10-%02dT12:00", i+1)
		task, err := ts.st.CreateTask(ts.ctx, name, dueDate, nil, time.Now())
		if err != nil {
			t.Fatalf("CreateTask failed: %v", err)
		}
		tasks = append(tasks, task)
	}

	tests := []struct {
		name   string
		ids    []int64
		status string
	}{
		{
			name:   "complete",
			ids:    []int64{tasks[0].ID, tasks[2].ID},
			status: StatusComplete,
		},
		{
			name:   "canceled",
			ids:    []int64{tasks[0].ID, tasks[1].ID},
			status: StatusCanceled,
		},
	}

	prevTasks, err := ts.st.ListTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ts.st.SetTasksStatus(ts.ctx, tt.ids, tt.status)
			if err != nil {
				t.Fatalf("TestSetTasksStatus failed: %v", err)
			}
			curTasks, err := ts.st.ListTasks(ts.ctx)
			if err != nil {
				t.Fatalf("TestSetTasksStatus failed: %v", err)
			}
			for i, curTask := range curTasks {
				if slices.Contains(tt.ids, curTask.ID) {
					if curTask.Status != tt.status {
						t.Errorf("want task status '%s', got '%s'", tt.status, curTask.Status)
					}
				} else {
					if curTask.Status != prevTasks[i].Status {
						t.Errorf("want task status '%s', got '%s'", tt.status, curTask.Status)
					}
				}
				prevTasks = curTasks
			}
		})
	}
}

func TestDeleteTasks(t *testing.T) {
	ts, err := openTestStore(t, "store_bulk_delete_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer ts.st.Close()

	// Create a bunch of tasks to update
	var tasks []Task
	for i := range 3 {
		name := fmt.Sprintf("Task %d", i+1)
		dueDate := fmt.Sprintf("2024-10-%02dT12:00", i+1)
		task, err := ts.st.CreateTask(ts.ctx, name, dueDate, nil, time.Now())
		if err != nil {
			t.Fatalf("CreateTask failed: %v", err)
		}
		tasks = append(tasks, task)
	}

	deleteIds := []int64{tasks[0].ID, tasks[1].ID}
	err = ts.st.DeleteTasks(ts.ctx, deleteIds)
	if err != nil {
		t.Fatalf("TestDeleteTasks failed: %v", err)
	}

	curTasks, err := ts.st.ListTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(curTasks) != 1 {
		t.Errorf("want 1 remaining tasks, got %d", len(curTasks))
	}
}

func TestSchemaMigration(t *testing.T) {
	createOldTasksTableSQL := `
	CREATE TABLE IF NOT EXISTS tasks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		due_time TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'in_progress',   -- in_progress | complete | canceled
		created_at TEXT NOT NULL
	);
	`

	insertTaskSQL := `
	INSERT INTO tasks (name, due_time, created_at) 
	VALUES ('Go to store', '2026-11-22T14:50', '2026-11-20T15:10:25')
	`

	// create a database with an older schema
	dbname := "schema_migration_test.db"
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), dbname)
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.PingContext(ctx); err != nil { // sql.Open doesn't connect; this does
		t.Fatalf("db.PingContext failed: %v", err)
	}
	_, err = db.ExecContext(ctx, createOldTasksTableSQL)
	if err != nil {
		t.Fatalf("db.ExecContext failed: %v", err)
	}
	_, err = db.ExecContext(ctx, insertTaskSQL)
	if err != nil {
		t.Fatalf("db.ExecContext failed: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close failed: %v", err)
	}

	// open database using store's open to test schema migration
	ts, err := openTestStoreAbsPath(t, path)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	tasks, err := ts.st.ListTasks(ctx)
	if err != nil {
		ts.st.Close()
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(tasks) != 1 {
		ts.st.Close()
		t.Fatalf("want 1 tasks, got %d", len(tasks))
	}
	ts.st.Close()

	// open database a second time which shouldn't cause schema migration
	ts2, err := openTestStoreAbsPath(t, path)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	tasks2, err := ts2.st.ListTasks(ts2.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(tasks2) != 1 {
		t.Fatalf("want 1 tasks, got %d", len(tasks2))
	}
	if tasks2[0].Notes != nil {
		t.Errorf("want task note to be nil, got %q", *tasks2[0].Notes)
	}
	if tasks2[0].Notified != 0 {
		t.Errorf("want task notified to be 0, got %d", tasks2[0].Notified)
	}
	ts2.st.Close()
}

func TestRemoveDuplicateInstances(t *testing.T) {
	insertTaskSQL := `
	INSERT INTO tasks (name, due_time, status, created_at, notified, recurring_task_id) 
	VALUES (?, ?, ?, ?, ?, ?)
	`

	seeds := []struct {
		name         string
		dueTime      string
		status       string
		createdAt    string
		notified     int
		rtID         *int64
		wantRetained bool
	}{
		{
			name:         "Go to store",
			dueTime:      "2026-11-01T09:00",
			status:       StatusInProgress,
			createdAt:    "2026-11-01T08:00",
			notified:     0,
			rtID:         new(int64(1)),
			wantRetained: false,
		},
		{
			name:         "Go to store",
			dueTime:      "2026-11-01T09:00",
			status:       StatusComplete,
			createdAt:    "2026-11-01T07:45",
			notified:     0,
			rtID:         new(int64(1)),
			wantRetained: true,
		},
		{
			name:         "Go to store",
			dueTime:      "2026-11-02T09:00",
			status:       StatusInProgress,
			createdAt:    "2026-11-01T08:15",
			notified:     0,
			rtID:         new(int64(1)),
			wantRetained: true,
		},
		{
			name:         "Make dinner",
			dueTime:      "2026-11-03T19:00",
			status:       StatusInProgress,
			createdAt:    "2026-11-01T08:15",
			notified:     0,
			rtID:         nil,
			wantRetained: true,
		},
		{
			name:         "Make dinner",
			dueTime:      "2026-11-03T19:00",
			status:       StatusInProgress,
			createdAt:    "2026-11-01T08:15",
			notified:     0,
			rtID:         nil,
			wantRetained: true,
		},
		{
			name:         "Play basketball",
			dueTime:      "2026-11-03T17:00",
			status:       StatusComplete,
			createdAt:    "2026-11-01T08:15",
			notified:     0,
			rtID:         new(int64(2)),
			wantRetained: false,
		},
		{
			name:         "Play basketball",
			dueTime:      "2026-11-03T17:00",
			status:       StatusComplete,
			createdAt:    "2026-11-01T08:15",
			notified:     1,
			rtID:         new(int64(2)),
			wantRetained: true,
		},
	}

	retainedCount := 0
	for _, s := range seeds {
		if s.wantRetained {
			retainedCount++
		}
	}

	// create a database with an older schema
	dbname := "remove_dups_test.db"
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), dbname)
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.PingContext(ctx); err != nil { // sql.Open doesn't connect; this does
		t.Fatalf("db.PingContext failed: %v", err)
	}
	_, err = db.ExecContext(ctx, createTasksTableSQL)
	if err != nil {
		t.Fatalf("db.ExecContext failed: %v", err)
	}
	_, err = db.ExecContext(ctx, createRecurringTasksTableSQL)
	if err != nil {
		t.Fatalf("db.ExecContext failed: %v", err)
	}
	seedIds := make([]int64, len(seeds))
	for i, s := range seeds {
		rs, err := db.ExecContext(ctx, insertTaskSQL, s.name, s.dueTime, s.status, s.createdAt, s.notified, s.rtID)
		if err != nil {
			t.Fatalf("db.ExecContext failed: %v", err)
		}
		ttID, err := rs.LastInsertId()
		if err != nil {
			t.Fatalf("rs.LastInsertId failed: %v", err)
		}
		seedIds[i] = ttID
	}
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close failed: %v", err)
	}

	// open database using store's open to test duplicate removal
	ts, err := openTestStoreAbsPath(t, path)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	tasks, err := ts.st.ListTasks(ctx)
	if err != nil {
		ts.st.Close()
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(tasks) != retainedCount {
		ts.st.Close()
		t.Fatalf("want %d tasks retained, got %d", retainedCount, len(tasks))
	}
	for i, s := range seeds {
		n := slices.IndexFunc(tasks, func(tt Task) bool {
			return tt.ID == seedIds[i]
		})
		if s.wantRetained {
			if n == -1 {
				t.Errorf("want seeds[%d] to be retained, found none", i)
			}
		} else {
			if n != -1 {
				t.Errorf("want seeds[%d] to be removed, found match", i)
			}
		}
	}

	// insert duplicate should cause SQL error
	_, err = ts.st.db.ExecContext(ts.ctx, insertTaskSQL, seeds[0].name, seeds[0].dueTime,
		seeds[0].status, seeds[0].createdAt, seeds[0].notified, seeds[0].rtID)
	if err == nil {
		t.Errorf("want error inserting duplicate task, got nil")
	} else if !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Errorf("want unique constraint failure, got %v", err)
	}
	ts.st.Close()

	// open database a second time which shouldn't cause duplicate removal again
	ts2, err := openTestStoreAbsPath(t, path)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	rs := ts2.st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks")
	if rs.Err() != nil {
		t.Fatalf("query task count failed: %v", rs.Err())
	}
	var count int
	err = rs.Scan(&count)
	if err != nil {
		t.Fatalf("counting tasks failed: %v", err)
	}
	if count != retainedCount {
		t.Errorf("want %d tasks, got %d", retainedCount, count)
	}
	ts2.st.Close()
}

func TestCreateRecurringTask(t *testing.T) {

	tests := []struct {
		name     string
		rtname   string
		notes    *string
		sch      schedule.Schedule
		now      time.Time
		dueTimes []string
	}{
		{
			name:   "successful creation before times",
			rtname: "Make lunch",
			notes:  new("Pasta or pizza?"),
			sch: dailySchedule([]schedule.Clock{
				{Hour: 15, Minute: 30},
				{Hour: 19, Minute: 30},
			}),
			now: time.Date(2026, time.November, 1, 11, 30, 0, 0, time.Local),
			dueTimes: []string{
				"2026-11-01T15:30",
				"2026-11-01T19:30",
			},
		},
		{
			name:   "successful creation between times",
			rtname: "Make dinner",
			notes:  new("Steak or lobster?"),
			sch: dailySchedule([]schedule.Clock{
				{Hour: 15, Minute: 30},
				{Hour: 19, Minute: 30},
			}),
			now: time.Date(2026, time.November, 1, 17, 0, 0, 0, time.Local),
			dueTimes: []string{
				"2026-11-01T19:30",
			},
		},
		{
			name:   "successful creation after times",
			rtname: "Go sleep",
			notes:  new("Don't forget to brush your teeth"),
			sch: dailySchedule([]schedule.Clock{
				{Hour: 15, Minute: 30},
				{Hour: 19, Minute: 30},
			}),
			now: time.Date(2026, time.November, 1, 22, 0, 0, 0, time.Local),
			dueTimes: []string{
				"2026-11-02T15:30",
			},
		},
	}

	ts, err := openTestStore(t, "store_create_recurring_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, err := ts.st.CreateRecurringTask(ts.ctx, tt.rtname, tt.notes, tt.sch, tt.now)
			if err != nil {
				t.Fatalf("CreateRecurringTask failed: %v", err)
			}
			if rt.Name != tt.rtname {
				t.Errorf("want task name to be '%s', got '%s'", tt.rtname, rt.Name)
			}
			if !reflect.DeepEqual(rt.Notes, tt.notes) {
				t.Errorf("want task notes to be %v, got %v", tt.notes, rt.Notes)
			}
			if !reflect.DeepEqual(rt.Schedule, tt.sch) {
				t.Errorf("want schedule %v, got %v", tt.sch, rt.Schedule)
			}

			rs, err := ts.st.db.QueryContext(ts.ctx, "SELECT due_time FROM tasks WHERE recurring_task_id = ?", rt.ID)
			if err != nil {
				t.Fatalf("QueryContext failed: %v", err)
			}
			defer rs.Close()
			var dueTimes []string
			for rs.Next() {
				var dueTime string
				if err := rs.Scan(&dueTime); err != nil {
					t.Fatalf("QueryContext failed: %v", err)
				}
				dueTimes = append(dueTimes, dueTime)
			}
			slices.Sort(dueTimes)
			if rs.Err() != nil {
				t.Fatalf("QueryContext failed: %v", rs.Err())
			}

			if !reflect.DeepEqual(dueTimes, tt.dueTimes) {
				t.Errorf("want due times %v, got %v", tt.dueTimes, dueTimes)
			}
		})
	}

}

func TestListRecurringTasks(t *testing.T) {
	ts, err := openTestStore(t, "store_list_recurring_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	testInputs := []struct {
		name         string
		notes        *string
		scheduleType string
		scheduleJson string
		createAt     string
	}{
		{
			name:         "Test Recurring 1",
			notes:        nil,
			scheduleType: schedule.ScheduleTypeDaily,
			scheduleJson: `{"times":["09:00"]}`,
			createAt:     "2024-06-01T12:00",
		},
		{
			name:         "Test Recurring 2",
			notes:        nil,
			scheduleType: schedule.ScheduleTypeWeekly,
			scheduleJson: `{"days":[1],"time":"09:00"}`,
			createAt:     "2024-06-02T12:00",
		},
		{
			name:         "Test Recurring 3",
			notes:        new("something wicked this way comes"),
			scheduleType: schedule.ScheduleTypeMonthly,
			scheduleJson: `{"days":[15,30],"time":"12:30"}`,
			createAt:     "2024-06-03T12:00",
		},
	}
	for _, ti := range testInputs {
		_, err = ts.st.db.ExecContext(ts.ctx, createRecurringTaskSQL,
			ti.name, ti.notes, ti.scheduleType, ti.scheduleJson, ti.createAt)
		if err != nil {
			t.Fatalf("failed to insert first task: %v", err)
		}
	}

	reverseIndex := []int{2, 1, 0}

	rts, err := ts.st.ListRecurringTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(rts) != len(testInputs) {
		t.Fatalf("want %d tasks, got %d", len(testInputs), len(rts))
	}
	for i := range len(rts) {
		j := reverseIndex[i]
		if rts[i].Name != testInputs[j].name {
			t.Errorf("want name '%s', got '%s'", testInputs[j].name, rts[i].Name)
		}
		if testInputs[j].notes != nil {
			if *rts[i].Notes != *testInputs[j].notes {
				t.Errorf("want notes '%s', got %s", *testInputs[j].notes, *rts[i].Notes)
			}
		}
		if rts[i].Schedule.Type != testInputs[j].scheduleType {
			t.Errorf("want schedule type '%s', got '%s'", testInputs[j].scheduleType, rts[i].Schedule.Type)
		}
		sched, err := schedule.JSONToScheduleDetails(testInputs[j].scheduleJson)
		if err != nil {
			t.Fatalf("error while parsing schedule json '%s'", testInputs[j].scheduleJson)
		}
		if !reflect.DeepEqual(rts[i].Schedule.Details, sched) {
			t.Errorf("want schedule '%v', got '%v'", sched, rts[i].Schedule)
		}
	}
}

func TestUpdateRecurringTask(t *testing.T) {
	seeds := []struct {
		rtname string
		notes  *string
		sch    schedule.Schedule
		now    time.Time
	}{
		{
			rtname: "Check the pets",
			notes:  new("Feed and walk"),
			sch: dailySchedule([]schedule.Clock{
				{Hour: 9, Minute: 30},
				{Hour: 15, Minute: 30},
				{Hour: 21, Minute: 30},
			}),
			now: time.Date(2026, time.November, 1, 11, 30, 0, 0, time.Local),
		},
		{
			rtname: "Make dinner",
			notes:  new("Steak or lobster?"),
			sch: weeklySchedule(
				[]int{schedule.Monday, schedule.Wednesday, schedule.Friday},
				schedule.Clock{Hour: 18, Minute: 00},
			),
			now: time.Date(2026, time.November, 1, 17, 0, 0, 0, time.Local),
		},
		{
			rtname: "Call HQ",
			notes:  new("Make sure report is read"),
			sch: monthlySchedule(
				[]int{1, 8, 15, 22},
				schedule.Clock{Hour: 15, Minute: 30},
			),
			now: time.Date(2026, time.November, 1, 22, 0, 0, 0, time.Local),
		},
	}
	ts, err := openTestStore(t, "store_update_recurring_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	ids := make([]int64, len(seeds))
	for i, s := range seeds {
		rt, err := ts.st.CreateRecurringTask(ts.ctx, s.rtname, s.notes, s.sch, s.now)
		if err != nil {
			t.Fatalf("CreateRecurringTask failed: %v", err)
		}
		ids[i] = rt.ID
	}

	tests := []struct {
		name     string
		id       int64
		rtu      RecurringTaskUpdate
		now      time.Time
		dueTimes []string
	}{
		{
			name: "daily",
			id:   ids[0],
			rtu: RecurringTaskUpdate{
				Name:         seeds[0].rtname,
				Notes:        seeds[0].notes,
				ScheduleType: schedule.ScheduleTypeDaily,
				ScheduleDetails: schedule.ScheduleDetails{
					Times: []schedule.Clock{
						{Hour: 10, Minute: 30},
						{Hour: 18, Minute: 30},
					},
				},
			},
			now: time.Date(2026, time.November, 2, 8, 30, 0, 0, time.Local),
			dueTimes: []string{
				"2026-11-01T15:30",
				"2026-11-01T21:30",
				"2026-11-02T10:30",
				"2026-11-02T18:30",
			},
		},
		{
			name: "weekly",
			id:   ids[1],
			rtu: RecurringTaskUpdate{
				Name:         seeds[1].rtname,
				Notes:        seeds[1].notes,
				ScheduleType: schedule.ScheduleTypeWeekly,
				ScheduleDetails: schedule.ScheduleDetails{
					Days: []int{schedule.Tuesday, schedule.Thursday},
					Time: &schedule.Clock{Hour: 18, Minute: 30},
				},
			},
			now: time.Date(2026, time.November, 2, 9, 0, 0, 0, time.Local),
			dueTimes: []string{
				"2026-11-03T18:30",
			},
		},
		{
			name: "monthly",
			id:   ids[2],
			rtu: RecurringTaskUpdate{
				Name:         seeds[2].rtname,
				Notes:        seeds[2].notes,
				ScheduleType: schedule.ScheduleTypeMonthly,
				ScheduleDetails: schedule.ScheduleDetails{
					Days: []int{2, 9, 16, 23},
					Time: &schedule.Clock{Hour: 14, Minute: 0},
				},
			},
			now: time.Date(2026, time.November, 3, 9, 0, 0, 0, time.Local),
			dueTimes: []string{
				"2026-11-09T14:00",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, err := ts.st.UpdateRecurringTask(ts.ctx, tt.id, tt.rtu, tt.now)
			if err != nil {
				t.Fatalf("UpdateRecurringTask failed: %v", err)
			}
			if rt.Name != tt.rtu.Name {
				t.Errorf("want name '%s', got '%s'", tt.rtu.Name, rt.Name)
			}
			if !reflect.DeepEqual(rt.Notes, tt.rtu.Notes) {
				t.Errorf("want notes %v, got %v", tt.rtu.Notes, rt.Notes)
			}
			if rt.Schedule.Type != tt.rtu.ScheduleType {
				t.Errorf("want schedule type '%s', got '%s'", tt.rtu.ScheduleType, rt.Schedule.Type)
			}
			if !reflect.DeepEqual(rt.Schedule.Details, tt.rtu.ScheduleDetails) {
				t.Errorf("want schedule details %v, got %v", tt.rtu.ScheduleDetails, rt.Schedule.Details)
			}

			tasks, err := ts.st.queryTasks(ts.ctx, `
				SELECT id, name, due_time, status, created_at, notes, notified, recurring_task_id
				FROM tasks WHERE recurring_task_id = ? ORDER BY due_time`, rt.ID)
			if err != nil {
				t.Fatalf("queryTasks failed: %v", err)
			}
			var got []string
			for _, task := range tasks {
				got = append(got, task.DueTime)
			}
			if !slices.Equal(got, tt.dueTimes) {
				t.Errorf("want due times %v, got %v", tt.dueTimes, got)
			}
		})
	}
}

func TestDeleteRecurringTask(t *testing.T) {
	ts, err := openTestStore(t, "store_delete_recurring_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	var n = 2
	var rts = make([]RecurringTask, n)
	for i := range n {
		name := fmt.Sprintf("Task %d", i)
		notes := fmt.Sprintf("Notes for Task %d", i)
		sch := dailySchedule([]schedule.Clock{{Hour: 18, Minute: 25}})
		rt, err := ts.st.CreateRecurringTask(ts.ctx, name, &notes, sch, time.Now())
		if err != nil {
			t.Fatalf("CreateTask failed: %v", err)
		}
		rts[i] = rt
	}

	if err := ts.st.DeleteRecurringTask(ts.ctx, rts[0].ID); err != nil {
		t.Fatalf("DeleteRecurringTask failed: %v", err)
	}

	rts2, err := ts.st.ListRecurringTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListRecurringTasks failed: %v", err)
	}
	if len(rts2) != 1 {
		t.Errorf("want 1 recurring tasks, got %d", len(rts2))
	}
}

func TestGenerateAll(t *testing.T) {
	ts, err := openTestStore(t, "store_generate_all_test.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	sch := weeklySchedule([]int{schedule.Wednesday}, schedule.Clock{Hour: 11, Minute: 0})
	now := time.Date(2026, time.November, 1, 9, 15, 0, 0, time.Local)
	_, err = ts.st.CreateRecurringTask(ts.ctx, "Weekly Run", nil, sch, now)
	if err != nil {
		t.Fatalf("createRecurringTask failed: %v", err)
	}

	// run GenerateAll seven days later, we should see one more task
	now = now.AddDate(0, 0, 7)
	if err := ts.st.GenerateAll(ts.ctx, now); err != nil {
		t.Fatalf("GenerateAll failed: %v", err)
	}
	rs, err := ts.st.ListTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(rs) != 2 {
		t.Errorf("want 2 tasks, got %d", len(rs))
	}

	// run GenerateAll again at same time, we should see no new task
	if err := ts.st.GenerateAll(ts.ctx, now); err != nil {
		t.Fatalf("GenerateAll failed: %v", err)
	}
	rs, err = ts.st.ListTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(rs) != 2 {
		t.Errorf("want 2 tasks, got %d", len(rs))
	}
}

func TestMarkTaskNotified(t *testing.T) {
	ts, err := openTestStore(t, "store_mark_task_notified.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.Local)
	dt0 := time.Date(2026, time.November, 1, 16, 45, 0, 0, time.Local)
	task, err := ts.st.CreateTask(ts.ctx, "Test Task", dt0.Format(TimeFormat), nil, now)
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if err := ts.st.MarkTaskNotified(ts.ctx, task.ID, task.DueTime); err != nil {
		t.Fatalf("MarkTaskNotified failed: %v", err)
	}
	task1, err := ts.st.GetTask(ts.ctx, task.ID)
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task1.Notified != 1 {
		t.Errorf("want task notified 1, got %d", task1.Notified)
	}
}

func TestMarkTaskNotifiedRaceCondition(t *testing.T) {
	ts, err := openTestStore(t, "store_mark_task_notified_race.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.Local)
	dt0 := time.Date(2026, time.November, 1, 16, 45, 0, 0, time.Local)
	task, err := ts.st.CreateTask(ts.ctx, "Test Task", dt0.Format(TimeFormat), nil, now)
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	dt1 := time.Date(2026, time.November, 1, 17, 30, 0, 0, time.Local)
	_, err = ts.st.UpdateTask(ts.ctx, task.ID, TaskUpdate{DueTime: NewOptional(dt1.Format(TimeFormat))})
	if err != nil {
		t.Fatalf("UpdateTask failed: %v", err)
	}
	if err := ts.st.MarkTaskNotified(ts.ctx, task.ID, task.DueTime); err != nil {
		t.Fatalf("MarkTaskNotified failed: %v", err)
	}
	task1, err := ts.st.GetTask(ts.ctx, task.ID)
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task1.Notified != 0 {
		t.Errorf("want task notified 0, got %d", task1.Notified)
	}
}

func TestGenerateAllConcurrent(t *testing.T) {
	ts, err := openTestStore(t, "store_generatel_all_concurrent.db")
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	start := time.Date(2026, 11, 1, 8, 0, 0, 0, time.Local)
	sch := dailySchedule([]schedule.Clock{{Hour: 9, Minute: 0}, {Hour: 17, Minute: 0}}) /* daily, times 09:00 and 17:00 */
	if _, err := ts.st.CreateRecurringTask(t.Context(), "Water plants", nil, sch, start); err != nil {
		t.Fatal(err)
	}
	now := start.AddDate(0, 0, 5) // five days of catch-up for every goroutine to race on

	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for range 10 {
		wg.Go(func() { errs <- ts.st.GenerateAll(t.Context(), now) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("GenerateAll: %v", err)
		}
	}
	// ListTasks: exact expected count, and no two tasks with the same due_time
	tasks, err := ts.st.ListTasks(ts.ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	seen := make(map[string]bool)
	for _, task := range tasks {
		if seen[task.DueTime] {
			t.Errorf("duplicate due_time %s", task.DueTime)
		}
		seen[task.DueTime] = true
	}
	if len(tasks) != 12 {
		t.Errorf("want 12 tasks, got %d", len(tasks))
	}
}
