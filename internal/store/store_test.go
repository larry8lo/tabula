package store

import (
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
		t.Errorf("expected updated task name to be 'Original Task', got '%s'", task.Name)
	}
	if task.DueTime != "2024-10-01T12:00" {
		t.Errorf("expected updated task due time to be '2024-10-01T12:00', got '%s'", task.DueTime)
	}
	if task.Notes != nil {
		t.Errorf("expected updated task notes to be nil, got '%s'", *task.Notes)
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
