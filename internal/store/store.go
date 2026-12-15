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

	"github.com/larry8lo/tabula/internal/schedule"
	_ "modernc.org/sqlite"
)

var (
	// ErrNotFound is returned when a task or rule doesn't exist.
	ErrNotFound = errors.New("not found")

	// ErrNoIDs is returned when no ids are provided to bulk update.
	ErrNoIDs = errors.New("no ids")

	// ErrInvalidStatus is returned when an invalid status is provided to update task.
	ErrInvalidStatus = errors.New("invalid status")

	// ErrRecurringUpdateFailure is returned when Tabula cannot update recurring task.
	ErrRecurringUpdateFailure = errors.New("recurring update failure")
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

const (
	createTasksTableSQL = `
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

	listTaskTableColumnsSQL = "PRAGMA table_info(tasks)"

	createRecurringTasksTableSQL = `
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

	// removeDuplicateInstancesSQL is run during initSchema to remove duplicate
	// instances of recurring tasks created by old Python code due to a race
	// condition.
	removeDuplicateInstancesSQL = `
	DELETE FROM tasks
	WHERE id IN (
	SELECT id FROM (
		SELECT id,
			ROW_NUMBER() OVER (
				PARTITION BY recurring_task_id, due_time
				ORDER BY status = 'in_progress', notified DESC, id
			) AS rn
		FROM tasks
		WHERE recurring_task_id IS NOT NULL
	)
	WHERE rn > 1
	);`

	createUniqueRecurringInstanceSQL = `
	CREATE UNIQUE INDEX IF NOT EXISTS idx_tasks_recurring_due 
	ON tasks(recurring_task_id, due_time);
	`
)

var taskColumnMigrations = []struct{ name, ddl string }{
	{"notes", "ALTER TABLE tasks ADD COLUMN notes TEXT"},
	{"notified", "ALTER TABLE tasks ADD COLUMN notified INTEGER NOT NULL DEFAULT 0"},
	{"recurring_task_id", "ALTER TABLE tasks ADD COLUMN recurring_task_id INTEGER"},
}

const (
	getTaskSQL = `
	SELECT id, name, due_time, status, created_at, notes, notified, recurring_task_id
	FROM tasks
	WHERE id = ?
	`

	listTasksSQL = `
	SELECT id, name, due_time, status, created_at, notes, notified, recurring_task_id
	FROM tasks
	ORDER BY due_time ASC, id ASC
	`

	createTaskSQL = `
	INSERT INTO tasks (name, due_time, status, created_at, notes)
	VALUES (?, ?, ?, ?, ?)
	`

	deleteTaskSQL = `
	DELETE FROM tasks WHERE id = ?
	`

	listUnnotifiedTasksSQL = `
	SELECT id, name, due_time, status, created_at, notes, notified, recurring_task_id
	FROM tasks
	WHERE status = 'in_progress' AND notified = 0
	ORDER BY due_time ASC, id ASC
	`

	markTaskNotifiedSQL = `
	UPDATE tasks SET notified = 1 WHERE id = ? AND due_time = ?
	`
)

const (
	listRecurringTasksSQL = `
	SELECT id, name, notes, schedule_type, schedule_json, created_at, last_generated_date 
	FROM recurring_tasks
	ORDER BY created_at DESC, id DESC
	`

	createRecurringTaskSQL = `
	INSERT INTO recurring_tasks (name, notes, schedule_type, schedule_json, created_at) 
	VALUES (?, ?, ?, ?, ?)
	`

	getRecurringTaskSQL = `
	SELECT id, name, notes, schedule_type, schedule_json, created_at, last_generated_date 
	FROM recurring_tasks
	WHERE id = ?
	`

	updateRecurringTaskSQL = `
	UPDATE recurring_tasks SET last_generated_date = NULL, name = ?, notes = ?, schedule_type = ?, schedule_json = ? WHERE id = ?
	`

	deleteFutureTaskSQL = `
	DELETE FROM tasks WHERE recurring_task_id = ? AND due_time > ?
	`

	hasFutureTaskSQL = `
	SELECT 1 FROM tasks WHERE recurring_task_id = ? AND due_time > ? LIMIT 1
	`

	createRecurringInstanceSQL = `
	INSERT OR IGNORE INTO tasks (name, due_time, status, created_at, notes, recurring_task_id) 
	VALUES (?, ?, 'in_progress', ?, ?, ?)
	`

	updateLastGeneratedDate = `
	UPDATE recurring_tasks SET last_generated_date = ? WHERE id = ?
	`

	deleteRecurringTaskSQL = `
	DELETE FROM recurring_tasks WHERE id = ?
	`
)

// querier is implemented by both *sql.DB and *sql.Tx.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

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

// RecurringTask represents a recurring task that creates tasks from a schedule.
type RecurringTask struct {
	ID                int64
	Name              string
	Notes             *string
	Schedule          schedule.Schedule
	CreatedAt         string
	LastGeneratedDate *string
}

// ParseDueTime parses either stored format. Local times are read in loc.
func ParseDueTime(s string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.ParseInLocation(TimeFormat, s, loc)
}

// MarshalJSON writes rt in the API's shape, with the schedule's type and details as separate fields.
func (rt RecurringTask) MarshalJSON() ([]byte, error) {
	return json.Marshal(recurringTaskJSON{
		ID:                rt.ID,
		Name:              rt.Name,
		Notes:             rt.Notes,
		ScheduleType:      rt.Schedule.Type,
		Schedule:          rt.Schedule.Details,
		CreatedAt:         rt.CreatedAt,
		LastGeneratedDate: rt.LastGeneratedDate,
	})
}

type recurringTaskJSON struct {
	ID                int64                    `json:"id"`
	Name              string                   `json:"name"`
	Notes             *string                  `json:"notes"`
	ScheduleType      string                   `json:"schedule_type"`
	Schedule          schedule.ScheduleDetails `json:"schedule"`
	CreatedAt         string                   `json:"created_at"`
	LastGeneratedDate *string                  `json:"last_generated_date"`
}

type recurringTaskRow struct {
	ID                int64
	Name              string
	Notes             *string
	ScheduleType      *string
	ScheduleJSON      *string
	CreatedAt         string
	LastGeneratedDate *string
}

// Open opens the database to work with tasks.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_txlock=immediate")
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

// initSchema creates and/or updates table schemas.
func (s *Store) initSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, createTasksTableSQL)
	if err != nil {
		return err
	}
	err = s.migrateSchema(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, removeDuplicateInstancesSQL)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, createUniqueRecurringInstanceSQL)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, createRecurringTasksTableSQL)
	return err
}

// migrateSchema migrates task schema to latest version
func (s *Store) migrateSchema(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, listTaskTableColumnsSQL)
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
	return s.queryTasks(ctx, listTasksSQL)
}

// queryTasks returns tasks retrieved using query and args.
func (s *Store) queryTasks(ctx context.Context, query string, args ...any) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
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
func (s *Store) CreateTask(ctx context.Context, name, dueTime string, notes *string, now time.Time) (Task, error) {
	createdAt := now.Format(CreatedTimeFormat)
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

func recurringRowToTask(rtr recurringTaskRow) (RecurringTask, error) {
	if rtr.ScheduleType == nil {
		return RecurringTask{}, schedule.ErrMissingSchedule
	}
	if rtr.ScheduleJSON == nil {
		return RecurringTask{}, schedule.ErrMissingSchedule
	}
	sd, err := schedule.JSONToScheduleDetails(*rtr.ScheduleJSON)
	if err != nil {
		return RecurringTask{}, err
	}
	return RecurringTask{
		ID:                rtr.ID,
		Name:              rtr.Name,
		Notes:             rtr.Notes,
		Schedule:          schedule.Schedule{Type: *rtr.ScheduleType, Details: sd},
		CreatedAt:         rtr.CreatedAt,
		LastGeneratedDate: rtr.LastGeneratedDate,
	}, nil
}

// ListRecurringTasks returns all recurring tasks in database.
func (s *Store) ListRecurringTasks(ctx context.Context) ([]RecurringTask, error) {
	rows, err := s.db.QueryContext(ctx, listRecurringTasksSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	rts := []RecurringTask{}
	for rows.Next() {
		var rtr recurringTaskRow
		if err := rows.Scan(&rtr.ID, &rtr.Name, &rtr.Notes, &rtr.ScheduleType, &rtr.ScheduleJSON,
			&rtr.CreatedAt, &rtr.LastGeneratedDate); err != nil {
			return nil, err
		}
		rt, err := recurringRowToTask(rtr)
		if err != nil {
			return nil, err
		}
		rts = append(rts, rt)
	}
	return rts, rows.Err()
}

// CreateRecurringTask creates a new recurring task in database, and then creates
// future instances according to schedule.
func (s *Store) CreateRecurringTask(ctx context.Context, name string, notes *string, sch schedule.Schedule, now time.Time) (RecurringTask, error) {
	createdAt := now.Format(CreatedTimeFormat)

	json, err := sch.Details.ToJSON()
	if err != nil {
		return RecurringTask{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecurringTask{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, createRecurringTaskSQL, name, notes, sch.Type, json, createdAt)
	if err != nil {
		return RecurringTask{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return RecurringTask{}, err
	}

	if err := s.generateRTInstances(ctx, tx, id, now); err != nil {
		return RecurringTask{}, err
	}

	rt, err := s.getRecurringTask(ctx, tx, id)
	if err != nil {
		return RecurringTask{}, err
	}

	return rt, tx.Commit()
}

// GetRecurringTask returns one specific recurring task in database.
func (s *Store) GetRecurringTask(ctx context.Context, id int64) (RecurringTask, error) {
	return s.getRecurringTask(ctx, s.db, id)
}

// getRecurringTask returns one specific recurring task using a querier
func (s *Store) getRecurringTask(ctx context.Context, q querier, id int64) (RecurringTask, error) {
	row := q.QueryRowContext(ctx, getRecurringTaskSQL, id)
	var rtr recurringTaskRow
	if err := row.Scan(&rtr.ID, &rtr.Name, &rtr.Notes, &rtr.ScheduleType,
		&rtr.ScheduleJSON, &rtr.CreatedAt, &rtr.LastGeneratedDate); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return RecurringTask{}, ErrNotFound
		}
		return RecurringTask{}, err
	}
	rt, err := recurringRowToTask(rtr)
	if err != nil {
		return RecurringTask{}, err
	}
	return rt, nil
}

// RecurringTaskUpdate contains optional fields to update a task.
type RecurringTaskUpdate struct {
	Name            string
	Notes           *string
	ScheduleType    string
	ScheduleDetails schedule.ScheduleDetails
}

// UpdateRecurringTask updates a recurring task, removes future scheduled instances,
// and creates new future instances using the new schedule.
func (s *Store) UpdateRecurringTask(ctx context.Context, id int64, rtu RecurringTaskUpdate, now time.Time) (RecurringTask, error) {
	schedJson, err := rtu.ScheduleDetails.ToJSON()
	if err != nil {
		return RecurringTask{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RecurringTask{}, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, updateRecurringTaskSQL, rtu.Name, rtu.Notes,
		rtu.ScheduleType, schedJson, id)
	if err != nil {
		return RecurringTask{}, err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return RecurringTask{}, err
	}
	if rows != 1 {
		return RecurringTask{}, ErrNotFound
	}

	// Remove future scheduled tasks
	dueTime := now.Format(TimeFormat)
	_, err = tx.ExecContext(ctx, deleteFutureTaskSQL, id, dueTime)
	if err != nil {
		return RecurringTask{}, err
	}

	err = s.generateRTInstances(ctx, tx, id, now)
	if err != nil {
		return RecurringTask{}, err
	}

	rt, err := s.getRecurringTask(ctx, tx, id)
	if err != nil {
		return RecurringTask{}, err
	}

	return rt, tx.Commit()
}

// ensureNextRTInstance checks that the recurring task has at least one upcoming instance,
// creates one if none is found.
func (s *Store) ensureNextRTInstance(ctx context.Context, q querier, rt RecurringTask, now time.Time) error {
	row := q.QueryRowContext(ctx, hasFutureTaskSQL, rt.ID, now.Format(TimeFormat))
	hasFuture := 0
	if err := row.Scan(&hasFuture); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if hasFuture == 1 {
		return nil
	}
	nt, err := rt.Schedule.Next(now)
	if err != nil {
		return err
	}
	dueTime := nt.Format(TimeFormat)
	_, err = q.ExecContext(ctx, createRecurringInstanceSQL, rt.Name, dueTime,
		now.Format(CreatedTimeFormat), rt.Notes, rt.ID)
	if err != nil {
		return err
	}
	return nil
}

// generateRTInstancesTx wraps generateRTInstances around a transaction.
func (s *Store) generateRTInstancesTx(ctx context.Context, id int64, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.generateRTInstances(ctx, tx, id, now); err != nil {
		return err
	}
	return tx.Commit()
}

// generateRTInstances generates all instances of a recurring task from day
// after last generated time to end of day of `now`. If last generated time is
// nil, then use `now`.
func (s *Store) generateRTInstances(ctx context.Context, q querier, id int64, now time.Time) error {
	rt, err := s.getRecurringTask(ctx, q, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}

	var from, to time.Time
	if rt.LastGeneratedDate != nil {
		var err error
		from, err = time.ParseInLocation(time.DateOnly, *rt.LastGeneratedDate, now.Location())
		if err != nil {
			return err
		}
		from = from.AddDate(0, 0, 1)
	} else {
		from = now
	}
	to = schedule.Midnight(now).AddDate(0, 0, 1)
	times := rt.Schedule.Occurrences(from, to)
	for _, t := range times {
		dueTime := t.Format(TimeFormat)
		_, err := q.ExecContext(ctx, createRecurringInstanceSQL, rt.Name, dueTime,
			now.Format(CreatedTimeFormat), rt.Notes, rt.ID)
		if err != nil {
			return err
		}
	}

	res, err := q.ExecContext(ctx, updateLastGeneratedDate, now.Format(time.DateOnly), rt.ID)
	if err != nil {
		return err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrRecurringUpdateFailure
	}

	if err := s.ensureNextRTInstance(ctx, q, rt, now); err != nil {
		return err
	}

	return nil
}

// GenerateAll runs generation for every recurring rule as of now.
// A failure in one rule doesn't stop the others.
func (s *Store) GenerateAll(ctx context.Context, now time.Time) error {
	rts, err := s.ListRecurringTasks(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, rt := range rts {
		if err := s.generateRTInstancesTx(ctx, rt.ID, now); err != nil { // one transaction per rule
			errs = append(errs, fmt.Errorf("rule %d: %w", rt.ID, err))
		}
	}
	return errors.Join(errs...)
}

// DeleteRecurringTask removes a recurring task from database, but leaves
// already-created instances in place.
func (s *Store) DeleteRecurringTask(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, deleteRecurringTaskSQL, id)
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

// ListUnnotifiedTasks returns tasks that haven't been notified yet.
func (s *Store) ListUnnotifiedTasks(ctx context.Context) ([]Task, error) {
	return s.queryTasks(ctx, listUnnotifiedTasksSQL)
}

// MarkTaskNotified updates the task's notified to be 1.
func (s *Store) MarkTaskNotified(ctx context.Context, id int64, dueTime string) error {
	_, err := s.db.ExecContext(ctx, markTaskNotifiedSQL, id, dueTime)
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
