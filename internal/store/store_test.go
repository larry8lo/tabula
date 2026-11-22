package store

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

func TestListTasks(t *testing.T) {
	ctx := t.Context()
	dbPath := t.TempDir() + "/store_list_test1.db"
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer store.Close()

	// Insert a task into the database for testing
	_, err = store.db.Exec(`
		INSERT INTO tasks (name, due_time, status, created_at, notes)
		VALUES (?, ?, ?, ?, ?)
	`, "Test Task 1", "2024-06-01T12:00", "in_progress", "2024-05-01T12:00", nil)
	if err != nil {
		t.Fatalf("failed to insert first task: %v", err)
	}

	// Insert second task into the database for testing
	_, err = store.db.Exec(`
		INSERT INTO tasks (name, due_time, status, created_at, notes)
		VALUES (?, ?, ?, ?, ?)
	`, "Test Task 2", "2024-08-01T12:00", "in_progress", "2024-07-01T12:00", "Test notes for task 2")
	if err != nil {
		t.Fatalf("failed to insert second task: %v", err)
	}

	tasks, err := store.ListTasks(ctx)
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
		t.Errorf("expected second task notes to be 'Test notes for task 2', got nil")
	}
	if *tasks[1].Notes != "Test notes for task 2" {
		t.Errorf("expected second task notes to be 'Test notes for task 2', got '%v'", tasks[1].Notes)
	}
}

func TestListTasksEmpty(t *testing.T) {
	ctx := t.Context()
	dbPath := t.TempDir() + "/store_list_test2.db"
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer store.Close()

	tasks, err := store.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if tasks == nil {
		t.Fatalf("expected tasks slice to be non-nil")
	}
	if len(tasks) != 0 {
		t.Fatalf("expected 0 tasks, got %d", len(tasks))
	}
}

func TestCreateTask(t *testing.T) {
	ctx := t.Context()
	dbPath := t.TempDir() + "/store_create_test.db"
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer store.Close()

	name := "New Task 3"
	dueTime := "2024-09-01T12:00"
	notes := "This is a test task."

	task, err := store.CreateTask(ctx, name, dueTime, &notes)
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task.Name != name {
		t.Errorf("expected task name to be '%s', got '%s'", name, task.Name)
	}
	if task.DueTime != dueTime {
		t.Errorf("expected task due time to be '%s', got '%s'", dueTime, task.DueTime)
	}
}

func TestUpdateTask(t *testing.T) {
	ctx := t.Context()
	dbPath := t.TempDir() + "/store_update_test.db"
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer store.Close()

	// Create a task to update
	task, err := store.CreateTask(ctx, "Original Task", "2024-10-01T12:00", nil)
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task.Name != "Original Task" {
		t.Errorf("expected task name to be 'Original Task', got '%s'", task.Name)
	}
	if task.DueTime != "2024-10-01T12:00" {
		t.Errorf("expected task due time to be '2024-10-01T12:00', got '%s'", task.DueTime)
	}
	if task.Notes != nil {
		t.Errorf("expected task notes to be nil, got '%s'", *task.Notes)
	}

	// Update the task
	notes := "Updated notes"
	update := TaskUpdate{
		Name:    NewOptional("Updated Task"),
		DueTime: NewOptional("2024-11-01T12:00"),
		Notes:   NewOptional(&notes),
	}

	updatedTask, err := store.UpdateTask(ctx, task.ID, update)
	if err != nil {
		t.Fatalf("UpdateTask failed: %v", err)
	}
	if updatedTask.Name != "Updated Task" {
		t.Errorf("expected updated task name to be 'Updated Task', got '%s'", updatedTask.Name)
	}
	if updatedTask.DueTime != "2024-11-01T12:00" {
		t.Errorf("expected updated task due time to be '2024-11-01T12:00', got '%s'", updatedTask.DueTime)
	}
	if updatedTask.Notes == nil {
		t.Errorf("expected updated task notes to be 'Updated notes', got nil")
	}
	if *updatedTask.Notes != "Updated notes" {
		t.Errorf("expected updated task notes to be 'Updated notes', got '%v'", updatedTask.Notes)
	}
	if updatedTask.Status != task.Status {
		t.Errorf("expected updated task status to remain '%s', got '%s'", task.Status, updatedTask.Status)
	}
}

func TestDeleteTask(t *testing.T) {
	ctx := t.Context()
	dbPath := t.TempDir() + "/store_delete_test.db"
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer store.Close()

	// Create a task to update
	task, err := store.CreateTask(ctx, "Original Task", "2024-10-01T12:00", nil)
	if err != nil {
		t.Fatalf("CreateTask failed: %v", err)
	}
	if task.Name != "Original Task" {
		t.Errorf("expected task name to be 'Original Task', got '%s'", task.Name)
	}
	if task.DueTime != "2024-10-01T12:00" {
		t.Errorf("expected task due time to be '2024-10-01T12:00', got '%s'", task.DueTime)
	}
	if task.Notes != nil {
		t.Errorf("expected task notes to be nil, got '%s'", *task.Notes)
	}

	// delete existing task
	err = store.DeleteTask(ctx, task.ID)
	if err != nil {
		t.Errorf("expected task to be deleted, but had error %v", err)
	}

	// delete non-existing task
	err = store.DeleteTask(ctx, 999)
	if err == nil {
		t.Errorf("expected task deletion to fail, but got success")
	}
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected task deletion to return %v, got %v", ErrNotFound, err)
	}
}

func TestBulkUpdateStatus(t *testing.T) {
	ctx := t.Context()
	dbPath := t.TempDir() + "/store_bulk_update_status_test.db"
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer store.Close()

	// Create a bunch of tasks to update
	var tasks []Task
	for i := range 3 {
		name := fmt.Sprintf("Task %d", i+1)
		dueDate := fmt.Sprintf("2024-10-%02dT12:00", i+1)
		task, err := store.CreateTask(ctx, name, dueDate, nil)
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

	prevTasks, err := store.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := store.BulkUpdateTaskStatus(ctx, tt.ids, tt.status)
			if err != nil {
				t.Fatalf("BulkUpdateTaskStatus failed: %v", err)
			}
			curTasks, err := store.ListTasks(ctx)
			if err != nil {
				t.Fatalf("BulkUpdateTaskStatus failed: %v", err)
			}
			for i, curTask := range curTasks {
				if slices.Contains(tt.ids, curTask.ID) {
					if curTask.Status != tt.status {
						t.Errorf("expected task status '%s', got '%s'", tt.status, curTask.Status)
					}
				} else {
					if curTask.Status != prevTasks[i].Status {
						t.Errorf("expected task status '%s', got '%s'", tt.status, curTask.Status)
					}
				}
				prevTasks = curTasks
			}
		})
	}
}

func TestBulkDelete(t *testing.T) {
	ctx := t.Context()
	dbPath := t.TempDir() + "/store_bulk_delete_test.db"
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer store.Close()

	// Create a bunch of tasks to update
	var tasks []Task
	for i := range 3 {
		name := fmt.Sprintf("Task %d", i+1)
		dueDate := fmt.Sprintf("2024-10-%02dT12:00", i+1)
		task, err := store.CreateTask(ctx, name, dueDate, nil)
		if err != nil {
			t.Fatalf("CreateTask failed: %v", err)
		}
		tasks = append(tasks, task)
	}

	deleteIds := []int64{tasks[0].ID, tasks[1].ID}
	err = store.BulkDeleteTask(ctx, deleteIds)
	if err != nil {
		t.Fatalf("BulkDeleteTask failed: %v", err)
	}

	curTasks, err := store.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks failed: %v", err)
	}
	if len(curTasks) != 1 {
		t.Errorf("expected 1 remaining tasks, got %d", len(curTasks))
	}
}
