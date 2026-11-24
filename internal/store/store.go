// Package store provides access to Tabula's SQLite database.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	// ErrNotFound is returned when a task or rule doesn't exist.
	ErrNotFound = errors.New("not found")

	// ErrNoIDs is returned when no ids are provided to bulk update.
	ErrNoIDs = errors.New("no ids")

	// ErrInvalidStatus is returned when an invalid status is provided to update task.
	ErrInvalidStatus = errors.New("invalid status")
)

const (
	// TimeFormat is the time format for due time
	TimeFormat = "2006-01-02T15:04"

	// CreatedTimeFormat is used for created_at field
	CreatedTimeFormat = "2006-01-02T15:04:05"
)

const (
	// StatusInProgress is status for an in-progress task
	StatusInProgress = "in_progress"

	// StatusComplete is status for a completed task
	StatusComplete = "complete"

	// StatusCanceled is status for a canceled task
	StatusCanceled = "canceled"
)

const createTasksTableSQL = `
CREATE TABLE IF NOT EXISTS tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    due_time TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'in_progress',   -- in_progress | complete | canceled
    created_at TEXT NOT NULL,
    notes TEXT,
    notified INTEGER NOT NULL DEFAULT 0,
    recurring_task_id INTEGER
);
`

const taskColumnsSQL = "PRAGMA table_info(tasks)"

var taskColumnMigrations = []struct{ name, ddl string }{
	{"notes", "ALTER TABLE tasks ADD COLUMN notes TEXT"},
	{"notified", "ALTER TABLE tasks ADD COLUMN notified INTEGER NOT NULL DEFAULT 0"},
	{"recurring_task_id", "ALTER TABLE tasks ADD COLUMN recurring_task_id INTEGER"},
}

const createRecurringTasksTableSQL = `
CREATE TABLE IF NOT EXISTS recurring_tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    notes TEXT,
    schedule_type TEXT NOT NULL,                  -- daily | weekly | monthly
    schedule_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    last_generated_date TEXT                      -- YYYY-MM-DD
);
`

const getTaskSQL = `
	SELECT id, name, due_time, status, created_at, notes, notified, recurring_task_id
	FROM tasks
	WHERE id = ?
`

const listTasksSQL = `
SELECT id, name, due_time, status, created_at, notes, notified, recurring_task_id
FROM tasks
ORDER BY due_time ASC, id ASC
`

const createTaskSQL = `
INSERT INTO tasks (name, due_time, status, created_at, notes)
VALUES (?, ?, ?, ?, ?)
`

const deleteTaskSQL = `
DELETE FROM tasks WHERE id = ?
`

// Store provides access to tasks in the database
type Store struct {
	db *sql.DB
}

// Task is one task, as stored and as returned by the API.
type Task struct {
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	DueTime         string  `json:"due_time"`
	Status          string  `json:"status"`
	CreatedAt       string  `json:"created_at"`
	Notes           *string `json:"notes"`
	Notified        int     `json:"notified"`
	RecurringTaskID *int64  `json:"recurring_task_id"`
}

// Open opens the database to work with tasks.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil { // sql.Open doesn't connect; this does
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.initSchema(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) initSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, createTasksTableSQL)
	if err != nil {
		return err
	}
	err = s.migrateSchema(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, createRecurringTasksTableSQL)
	return err
}

func (s *Store) migrateSchema(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, taskColumnsSQL)
	if err != nil {
		return err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var cid, name, t, nn, pk string
		var dv *string
		if err := rows.Scan(&cid, &name, &t, &nn, &dv, &pk); err != nil {
			return err
		}
		cols = append(cols, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, tc := range taskColumnMigrations {
		if !slices.Contains(cols, tc.name) {
			_, err := s.db.ExecContext(ctx, tc.ddl)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// GetTask returns task specified by id.
func (s *Store) GetTask(ctx context.Context, id int64) (Task, error) {
	row := s.db.QueryRowContext(ctx, getTaskSQL, id)
	var task Task
	if err := row.Scan(&task.ID, &task.Name, &task.DueTime, &task.Status, &task.CreatedAt,
		&task.Notes, &task.Notified, &task.RecurringTaskID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrNotFound
		}
		return Task{}, err
	}
	return task, nil
}

// ListTasks returns all tasks in Store.
func (s *Store) ListTasks(ctx context.Context) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, listTasksSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := []Task{}
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.Name, &t.DueTime, &t.Status, &t.CreatedAt,
			&t.Notes, &t.Notified, &t.RecurringTaskID); err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, rows.Err()
}

// CreateTask adds a new task in the Store and returns the task.
func (s *Store) CreateTask(ctx context.Context, name, dueTime string, notes *string) (Task, error) {
	createdAt := time.Now().Format(CreatedTimeFormat)
	res, err := s.db.ExecContext(ctx, createTaskSQL, name, dueTime, StatusInProgress, createdAt, notes)
	if err != nil {
		return Task{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, id)
}

// Optional holds a value and whether that value was set.
type Optional[T any] struct {
	Set   bool
	Value T
}

// NewOptional creates a new Optional.
func NewOptional[T any](value T) Optional[T] {
	return Optional[T]{Set: true, Value: value}
}

// UnmarshalJSON implements json.Unmarshaler. It records that the field was present, then decodes its value.
func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	return json.Unmarshal(data, &o.Value)
}

// TaskUpdate contains optional fields to update a task.
type TaskUpdate struct {
	Name    Optional[string]
	DueTime Optional[string]
	Status  Optional[string]
	Notes   Optional[*string]
}

// UpdateTask changes fields of a task as specified by TaskUpdate.
func (s *Store) UpdateTask(ctx context.Context, id int64, tu TaskUpdate) (Task, error) {

	fields := []string{}
	values := []any{}
	if tu.Name.Set {
		fields = append(fields, "name")
		values = append(values, tu.Name.Value)
	}
	if tu.DueTime.Set {
		fields = append(fields, "due_time", "notified")
		values = append(values, tu.DueTime.Value, 0)
	}
	if tu.Notes.Set {
		fields = append(fields, "notes")
		values = append(values, tu.Notes.Value)
	}
	if tu.Status.Set {
		fields = append(fields, "status")
		values = append(values, tu.Status.Value)
	}

	var setClauses []string
	for _, field := range fields {
		setClauses = append(setClauses, field+" = ?")
	}
	query := "UPDATE tasks SET " + strings.Join(setClauses, ", ") + " WHERE id = ?"
	res, err := s.db.ExecContext(ctx, query, append(values, id)...)
	if err != nil {
		return Task{}, err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return Task{}, err
	}
	if rows != 1 {
		return Task{}, ErrNotFound
	}
	return s.GetTask(ctx, id)
}

// DeleteTask removes a task from the store.
func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, deleteTaskSQL, id)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrNotFound
	}
	return nil
}

// SetTasksStatus changes status of one to many tasks.
func (s *Store) SetTasksStatus(ctx context.Context, ids []int64, status string) error {
	if len(ids) == 0 {
		return ErrNoIDs
	}
	if !ValidStatus(status) {
		return ErrInvalidStatus
	}
	values := []any{status}
	bulkUpdateSQL := fmt.Sprintf("UPDATE tasks SET status = ? WHERE id IN (%s)", placeholders(len(ids)))
	_, err := s.db.ExecContext(ctx, bulkUpdateSQL, append(values, anySlice(ids)...)...)
	return err
}

// DeleteTasks removes one to many tasks.
func (s *Store) DeleteTasks(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return ErrNoIDs
	}
	bulkDeleteSQL := fmt.Sprintf("DELETE FROM tasks WHERE id IN (%s)", placeholders(len(ids)))
	_, err := s.db.ExecContext(ctx, bulkDeleteSQL, anySlice(ids)...)
	return err
}

// ValidStatus reports whether status is a valid task status.
func ValidStatus(status string) bool {
	return slices.Contains([]string{
		StatusInProgress,
		StatusComplete,
		StatusCanceled,
	}, status)
}

func anySlice[T any](s []T) []any {
	result := make([]any, len(s))
	for i := range len(s) {
		result[i] = s[i]
	}
	return result
}

func placeholders(n int) string {
	var sb strings.Builder
	for i := range n {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString("?")
	}
	return sb.String()
}
