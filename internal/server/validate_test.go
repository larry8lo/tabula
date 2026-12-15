package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/larry8lo/tabula/internal/store"
)

func TestValidateName(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantValue string
		wantErr   error
	}{
		{
			name:      "valid name",
			value:     " Clean fridge ",
			wantValue: "Clean fridge",
		},
		{
			name:    "empty string",
			value:   "",
			wantErr: errNameRequired,
		},
		{
			name:    "white-space string",
			value:   "    ",
			wantErr: errNameRequired,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			str, err := validateName(tt.value)
			if tt.wantErr != nil {
				if tt.wantErr != err {
					t.Errorf("want error %v, got %v", tt.wantErr, err)
				}
			} else {
				if tt.wantValue != str {
					t.Errorf("want name %q, got %q", tt.wantValue, str)
				}
			}
		})
	}
}

func TestValidateDueTime(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantValue string
		wantErr   error
	}{
		{
			name:      "valid due time in RFC3339",
			value:     " 2026-11-02T15:04:05Z07:00 ",
			wantValue: "2026-11-02T15:04:05Z07:00",
		},
		{
			name:      "valid due time up to minute",
			value:     " 2026-11-02T15:04 ",
			wantValue: "2026-11-02T15:04",
		},
		{
			name:    "invalid due time",
			value:   " 2026-11-02 ",
			wantErr: errDueTimeInvalidFormat,
		},
		{
			name:    "empty due time",
			value:   "",
			wantErr: errDueTimeRequired,
		},
		{
			name:    "white-space due time",
			value:   "    ",
			wantErr: errDueTimeRequired,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			str, err := validateDueTime(tt.value)
			if tt.wantErr != nil {
				if tt.wantErr != err {
					t.Errorf("want error %v, got %v", tt.wantErr, err)
				}
			} else {
				if tt.wantValue != str {
					t.Errorf("want name %q, got %q", tt.wantValue, str)
				}
			}
		})
	}
}

func TestValidateStatus(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantValue string
		wantErr   error
	}{
		{
			name:      "valid status in_progress",
			value:     fmt.Sprintf(" %s ", store.StatusInProgress),
			wantValue: store.StatusInProgress,
		},
		{
			name:      "valid status complete",
			value:     fmt.Sprintf(" %s ", store.StatusComplete),
			wantValue: store.StatusComplete,
		},
		{
			name:      "valid status canceled",
			value:     fmt.Sprintf(" %s ", store.StatusCanceled),
			wantValue: store.StatusCanceled,
		},
		{
			name:    "invalid status",
			value:   " some_random_status ",
			wantErr: errInvalidStatus,
		},
		{
			name:    "empty status",
			value:   "",
			wantErr: errInvalidStatus,
		},
		{
			name:    "white-space status",
			value:   "    ",
			wantErr: errInvalidStatus,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			str, err := validateStatus(tt.value)
			if tt.wantErr != nil {
				if tt.wantErr != err {
					t.Errorf("want error %v, got %v", tt.wantErr, err)
				}
			} else {
				if tt.wantValue != str {
					t.Errorf("want name %q, got %q", tt.wantValue, str)
				}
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
			dueDate, err := presetDueTime(tt.preset, tt.now)
			if tt.wantErr != nil {
				if err == nil {
					t.Errorf("want error %q, got %q", tt.wantErr, err)
				}
			} else {
				if err != nil {
					t.Fatalf("failed to compute due date: %v", err)
				}
				if dueDate != tt.wantDueDate {
					t.Errorf("want due date %q, got %q", tt.wantDueDate, dueDate)
				}
			}
		})
	}

}

func TestCleanNotes(t *testing.T) {
	notes := " Omelette recipe is beat eggs and fried them "
	newNotes := cleanNotes(&notes)
	if !strings.Contains(notes, *newNotes) {
		t.Errorf("wanted %q, got %q", notes, *newNotes)
	}
}
