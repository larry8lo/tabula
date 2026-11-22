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

var ErrNotFound = errors.New("not found")
var ErrNoIDs = errors.New("no ids")
var ErrInvalidStatus = errors.New("invalid status")

const TimeFormat = "2006-01-02T15:04"
const CreatedTimeFormat = "2006-01-02T15:04:05"

const StatusInProgress = "in_progress"
const StatusComplete = "complete"
const StatusCanceled = "canceled"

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

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) initSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, createTasksTableSQL)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, createRecurringTasksTableSQL)
	return err
}

func (s *Store) GetTask(ctx context.Context, id int64) (Task, error) {
	row := s.db.QueryRowContext(ctx, getTaskSQL, id)
	task := Task{}
	if err := row.Scan(&task.ID, &task.Name, &task.DueTime, &task.Status, &task.CreatedAt,
		&task.Notes, &task.Notified, &task.RecurringTaskID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrNotFound
		}
		return Task{}, err
	}
	return task, nil
}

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

type Optional[T any] struct {
	Set   bool
	Value T
}

func NewOptional[T any](value T) Optional[T] {
	return Optional[T]{Set: true, Value: value}
}

func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	return json.Unmarshal(data, &o.Value)
}

type TaskUpdate struct {
	Name    Optional[string]
	DueTime Optional[string]
	Status  Optional[string]
	Notes   Optional[*string]
}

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

func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, deleteTaskSQL, id)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	// fmt.Fprintf(os.Stderr, "DeleteTask: id=%d, rowsAffected=%d\n", id, rows)
	if rows != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) BulkUpdateTaskStatus(ctx context.Context, ids []int64, status string) error {
	if len(ids) == 0 {
		return ErrNoIDs
	}
	if !slices.Contains([]string{StatusInProgress, StatusComplete, StatusCanceled}, status) {
		return ErrInvalidStatus
	}
	values := []any{status}
	bulkUpdateSQL := fmt.Sprintf("UPDATE tasks SET status = ? WHERE id IN (%s)", placeholdersInList(len(ids)))
	_, err := s.db.ExecContext(ctx, bulkUpdateSQL, append(values, genericSlice(ids)...)...)
	return err
}

func (s *Store) BulkDeleteTask(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return ErrNoIDs
	}
	bulkDeleteSQL := fmt.Sprintf("DELETE FROM tasks WHERE id IN (%s)", placeholdersInList(len(ids)))
	_, err := s.db.ExecContext(ctx, bulkDeleteSQL, genericSlice(ids)...)
	return err
}

func genericSlice[T any](array []T) []any {
	result := make([]any, len(array))
	for i := range len(array) {
		result[i] = array[i]
	}
	return result
}

func placeholdersInList(n int) string {
	var sb strings.Builder
	for i := range n {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString("?")
	}
	return sb.String()
}
