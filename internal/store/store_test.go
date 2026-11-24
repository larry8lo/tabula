package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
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
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
	if tasks[0].Name != "Test Task 1" {
		t.Errorf("expected first task name to be 'Test Task 1', got '%s'", tasks[0].Name)
	}
	if tasks[0].Notes != nil {
		t.Errorf("expected first task notes to be nil, got '%v'", *tasks[0].Notes)
	}
	if tasks[1].Name != "Test Task 2" {
		t.Errorf("expected second task name to be 'Test Task 2', got '%s'", tasks[1].Name)
	}
	if tasks[1].Notes == nil {
		t.Fatalf("expected second task notes to be 'Test notes for task 2', got nil")
	}
	if *tasks[1].Notes != "Test notes for task 2" {
		t.Errorf("expected second task notes to be 'Test notes for task 2', got '%v'", tasks[1].Notes)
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

	task, err := ts.st.CreateTask(ts.ctx, name, dueTime, &notes)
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
	task, err := ts.st.CreateTask(ts.ctx, "Original Task", "2024-10-01T12:00", nil)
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
	task, err := ts.st.CreateTask(ts.ctx, "Original Task", "2024-10-01T12:00", nil)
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
		task, err := ts.st.CreateTask(ts.ctx, name, dueDate, nil)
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
		task, err := ts.st.CreateTask(ts.ctx, name, dueDate, nil)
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
	if err := db.PingContext(ctx); err != nil { // sql.Open doesn't connect; this does
		db.Close()
		t.Fatalf("db.PingContext failed: %v", err)
	}
	_, err = db.ExecContext(ctx, createOldTasksTableSQL)
	if err != nil {
		db.Close()
		t.Fatalf("db.ExecContext failed: %v", err)
	}
	_, err = db.ExecContext(ctx, insertTaskSQL)
	if err != nil {
		db.Close()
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
	defer ts2.st.Close()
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
}
