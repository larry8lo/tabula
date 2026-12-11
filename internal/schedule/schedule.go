package schedule

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

var (
	// ErrInvalidScheduleType is returned when schedule type is not one of the three types
	ErrInvalidScheduleType = errors.New("invalid schedule type")

	// ErrInvalidTime is returned if any field in a Clock is invalid
	ErrInvalidTime = errors.New("invalid time")

	// ErrMissingDay is returned if a weekly or monthly schedule does not have at least one day
	ErrMissingDay = errors.New("missing day")

	// ErrInvalidWeekday is returned if weekly schedule has an invalid weekday
	ErrInvalidWeekday = errors.New("invalid weekday")

	// ErrInvalidDayOfMonth is returned if monthly schedule has an valid day
	ErrInvalidDayOfMonth = errors.New("invalid day of month")

	// ErrNoNextOccurrence is returned when Occurrences cannot compute occurrences
	ErrNoNextOccurrence = errors.New("no next occurrence")

	// ErrMissingSchedule is returned if a recurring task request is missing a schedule
	ErrMissingSchedule = errors.New("missing schedule")
)

const (
	// ScheduleTypeDaily is schedule for daily task
	ScheduleTypeDaily = "daily"

	// ScheduleTypeWeekly is schedule for weekly task
	ScheduleTypeWeekly = "weekly"

	// ScheduleTypeMonthly is schedule for monthly task
	ScheduleTypeMonthly = "monthly"
)

const (
	// Monday is the legacy value of 0 due to original version of Tabula written in Python
	Monday    = 0
	Tuesday   = 1
	Wednesday = 2
	Thursday  = 3
	Friday    = 4
	Saturday  = 5
	Sunday    = 6
)

// Clock holds an hour and a minute.
type Clock struct {
	Hour, Minute int
}

// ParseClock takes a string of form HH:MM and returns a Clock.
func ParseClock(s string) (Clock, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return Clock{}, ErrInvalidTime
	}
	return Clock{t.Hour(), t.Minute()}, nil
}

// String returns HH:MM representation of Clock.
func (c Clock) String() string {
	return fmt.Sprintf("%02d:%02d", c.Hour, c.Minute)
}

// On returns this time of day on the same date as d, in d's time zone.
func (c Clock) On(d time.Time) time.Time {
	return time.Date(d.Year(), d.Month(), d.Day(), c.Hour, c.Minute, 0, 0, d.Location())
}

// MarshalText formats c as HH:MM.
func (c Clock) MarshalText() ([]byte, error) {
	return []byte(c.String()), nil
}

// UnmarshalText parses an HH:MM time of day.
func (c *Clock) UnmarshalText(b []byte) error {
	parsed, err := ParseClock(string(b))
	if err != nil {
		return err
	}
	*c = parsed
	return nil
}

// CompareClock compares two Clocks.
func CompareClock(a, b Clock) int {
	if a.Hour != b.Hour {
		return cmp.Compare(a.Hour, b.Hour)
	}
	return cmp.Compare(a.Minute, b.Minute)
}

// Schedule represents cadence and timing of recurring task.
type Schedule struct {
	Type    string
	Details ScheduleDetails
}

// ScheduleDetails holds timing information of a Schedule.
type ScheduleDetails struct {
	Times []Clock `json:"times,omitempty"`
	Days  []int   `json:"days,omitempty"`
	Time  *Clock  `json:"time,omitempty"`
}

// JSONToScheduleDetails converts a JSON to a ScheduleDetails
func JSONToScheduleDetails(sj string) (ScheduleDetails, error) {
	if sj == "" {
		return ScheduleDetails{}, ErrMissingSchedule
	}
	var s ScheduleDetails
	err := json.Unmarshal([]byte(sj), &s)
	if err != nil {
		return s, err
	}
	return s, nil
}

// ToJSON returns JSON represent of a ScheduleDetails
func (sch *ScheduleDetails) ToJSON() (string, error) {
	buf, err := json.Marshal(sch)
	if err != nil {
		return "", err
	}
	return string(buf), nil
}

// Midnight returns the midnight hour/minute/second of specific time.
func Midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// goWeekday converts Python weekday to Go weekday
func goWeekday(pv int) time.Weekday {
	return time.Weekday((pv + 1) % 7)
}

// pythonWeekday converts Go weekday to Python weekday
func pythonWeekday(gv time.Weekday) int {
	// monday = 0 in Python, 1 in Go
	return ((int(gv) - 1) + 7) % 7
}

func validClock(c Clock) bool {
	return c.Hour >= 0 && c.Hour <= 23 && c.Minute >= 0 && c.Minute <= 59
}

func validateScheduleType(st string) bool {
	return slices.Contains([]string{
		ScheduleTypeDaily,
		ScheduleTypeWeekly,
		ScheduleTypeMonthly},
		st)
}

// CreateSchedule validates schedule type and schedule details and creates Schedule instance.
func CreateSchedule(st string, sd ScheduleDetails) (Schedule, error) {
	if !validateScheduleType(st) {
		return Schedule{}, ErrInvalidScheduleType
	}
	if st == ScheduleTypeDaily {
		if len(sd.Times) == 0 {
			return Schedule{}, ErrInvalidTime
		}
		for _, ts := range sd.Times {
			if !validClock(ts) {
				return Schedule{}, ErrInvalidTime
			}
		}
		return Schedule{Type: st, Details: ScheduleDetails{Times: slices.Clone(sd.Times)}}, nil
	}

	// both weekly and monthly requires time to be valid and at least one day
	if sd.Time == nil {
		return Schedule{}, ErrInvalidTime
	}
	if !validClock(*sd.Time) {
		return Schedule{}, ErrInvalidTime
	}
	if len(sd.Days) == 0 {
		return Schedule{}, ErrMissingDay
	}
	days := slices.Compact(slices.Sorted(slices.Values(sd.Days)))
	if st == ScheduleTypeWeekly {
		for _, wd := range sd.Days {
			if wd < 0 || wd > 6 {
				return Schedule{}, ErrInvalidWeekday
			}
		}
	} else {
		// monthly
		for _, md := range sd.Days {
			if md < 1 || md > 31 {
				return Schedule{}, ErrInvalidDayOfMonth
			}
		}
	}
	return Schedule{Type: st, Details: ScheduleDetails{Time: &Clock{sd.Time.Hour, sd.Time.Minute}, Days: days}}, nil
}

// Occurrences computes and returns all occurrences of this schedule between from and to timestamps.
func (s Schedule) Occurrences(from, to time.Time) []time.Time {
	// next daily occurrence is the closest clock time from now
	if s.Type == ScheduleTypeDaily {
		times := slices.Clone(s.Details.Times)
		slices.SortFunc(times, CompareClock)
		day := from
		dts := []time.Time{}
		for day.Before(to) {
			for _, tt := range times {
				dt := time.Date(day.Year(), day.Month(), day.Day(),
					tt.Hour, tt.Minute, 0, 0, day.Location())
				if (dt.Equal(from) || dt.After(from)) && dt.Before(to) {
					dts = append(dts, dt)
				}
			}
			day = Midnight(day).AddDate(0, 0, 1)
		}
		return dts
	}

	// weekly or monthly schedule work on specific days in the time period
	day := from
	dts := []time.Time{}
	for day.Before(to) {
		dt := time.Date(day.Year(), day.Month(), day.Day(), s.Details.Time.Hour, s.Details.Time.Minute, 0, 0, day.Location())
		matches := false
		if s.Type == ScheduleTypeWeekly {
			pv := pythonWeekday(dt.Weekday())
			matches = slices.Contains(s.Details.Days, pv)
		} else {
			matches = slices.Contains(s.Details.Days, dt.Day())
		}
		if matches && (dt.Equal(from) || dt.After(from)) && dt.Before(to) {
			dts = append(dts, dt)
		}
		day = Midnight(day).AddDate(0, 0, 1)
	}
	return dts
}

// Next returns the next occurrence of a schedule given time.
func (s Schedule) Next(t time.Time) (time.Time, error) {
	var to time.Time
	switch s.Type {
	case ScheduleTypeDaily:
		to = Midnight(t).AddDate(0, 0, 2)
	case ScheduleTypeWeekly:
		to = Midnight(t).AddDate(0, 0, 8)
	case ScheduleTypeMonthly:
		to = Midnight(t).AddDate(0, 0, 62)
	}
	dts := s.Occurrences(t, to)
	if len(dts) == 0 {
		return t, ErrNoNextOccurrence
	}
	return dts[0], nil
}
