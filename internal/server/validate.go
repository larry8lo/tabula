package server

import (
	"errors"
	"strings"
	"time"

	"github.com/larry8lo/tabula/internal/store"
)

var (
	errNameRequired         = errors.New("name is required")
	errDueTimeRequired      = errors.New("due_time is required")
	errDueTimeInvalidFormat = errors.New("invalid due_time format")
	errPresetRequired       = errors.New("preset is required")
	errInvalidPreset        = errors.New("invalid preset")
	errInvalidStatus        = errors.New("invalid status")
)

// validateName ensures that name of a task is not empty.
func validateName(name string) (string, error) {
	s := strings.TrimSpace(name)
	if s == "" {
		return s, errNameRequired
	}
	return s, nil
}

// validateDueTime ensures due time is in an approved format, either
// `2026-11-12T19:00` or `2026-11-12T19:00:00.000Z`
func validateDueTime(dueTime string) (string, error) {
	s := strings.TrimSpace(dueTime)
	if s == "" {
		return s, errDueTimeRequired
	}
	if _, err := time.Parse(time.RFC3339, s); err == nil {
		return s, nil // RFC3339 also accepts the browser's fractional seconds
	}
	if _, err := time.Parse(store.TimeFormat, s); err == nil {
		return s, nil
	}
	return s, errDueTimeInvalidFormat
}

// validateStatus ensures status is valid.
func validateStatus(status string) (string, error) {
	s := strings.TrimSpace(status)
	if !store.ValidStatus(s) {
		return s, errInvalidStatus
	}
	return s, nil
}

// presetDueTime takes a preset string and current time, and computes and
// returns the due time
func presetDueTime(preset string, now time.Time) (string, error) {
	s := strings.TrimSpace(preset)
	if s == "" {
		return s, errPresetRequired
	}

	var dueDate time.Time
	switch s {
	case "15m":
		dueDate = now.Add(15 * time.Minute)
	case "1h":
		dueDate = now.Add(time.Hour)
	case "4h":
		dueDate = now.Add(4 * time.Hour)
	case "eod":
		dueDate = time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 0, 0, now.Location())
	case "eot":
		tomorrow := now.AddDate(0, 0, 1)
		dueDate = time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 23, 59, 0, 0, now.Location())
	case "eow":
		// sunday is end of week
		daysToSunday := (7 - int(now.Weekday())) % 7
		nextSunday := now.AddDate(0, 0, daysToSunday)
		dueDate = time.Date(nextSunday.Year(), nextSunday.Month(), nextSunday.Day(), 23, 59, 0, 0, now.Location())
	default:
		return s, errInvalidPreset
	}
	return dueDate.Format(store.TimeFormat), nil
}

// cleanNotes trims spaces off notes if not nil.
func cleanNotes(notes *string) *string {
	if notes == nil {
		return nil
	}
	s := strings.TrimSpace(*notes)
	if s == "" {
		return nil
	}
	return &s
}
