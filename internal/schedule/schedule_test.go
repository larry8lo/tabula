package schedule

import (
	"reflect"
	"testing"
	"time"
)

func TestGoPythonWeekdayConversion(t *testing.T) {
	tests := []struct {
		name        string
		goValue     time.Weekday
		pythonValue int
	}{
		{
			name:        "Monday",
			goValue:     time.Monday,
			pythonValue: Monday,
		},
		{
			name:        "Tuesday",
			goValue:     time.Tuesday,
			pythonValue: Tuesday,
		},
		{
			name:        "Wednesday",
			goValue:     time.Wednesday,
			pythonValue: Wednesday,
		},
		{
			name:        "Thursday",
			goValue:     time.Thursday,
			pythonValue: Thursday,
		},
		{
			name:        "Friday",
			goValue:     time.Friday,
			pythonValue: Friday,
		},
		{
			name:        "Saturday",
			goValue:     time.Saturday,
			pythonValue: Saturday,
		},
		{
			name:        "Sunday",
			goValue:     time.Sunday,
			pythonValue: Sunday,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pv := pythonWeekday(tt.goValue)
			if pv != tt.pythonValue {
				t.Errorf("g2p: want %d, got %d", tt.pythonValue, pv)
			}
			gv := goWeekday(tt.pythonValue)
			if gv != tt.goValue {
				t.Errorf("p2g: want %d, got %d", tt.goValue, gv)
			}
		})
	}
}

func TestClock(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantClock Clock
		wantErr   error
	}{
		{
			name:      "correct value",
			value:     "15:03",
			wantClock: Clock{15, 3},
		},
		{
			name:    "empty string",
			value:   "",
			wantErr: ErrInvalidTime,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clk, err := ParseClock(tt.value)
			if tt.wantErr != nil {
				if err != tt.wantErr {
					t.Errorf("want error %v, got %v", tt.wantErr, err)
				}
			} else {
				if clk != tt.wantClock {
					t.Errorf("want time %v, got %v", tt.wantClock, clk)
				}
			}
		})
	}
}

func TestCreateSchedule(t *testing.T) {
	tests := []struct {
		name      string
		schedType string
		sched     ScheduleDetails
		wantSched Schedule
		wantErr   error
	}{
		{
			name:      "daily nominal",
			schedType: ScheduleTypeDaily,
			sched: ScheduleDetails{
				Times: []Clock{
					{Hour: 2, Minute: 45},
					{Hour: 8, Minute: 45},
					{Hour: 14, Minute: 45},
					{Hour: 20, Minute: 45},
				},
			},
			wantSched: Schedule{
				Type: ScheduleTypeDaily,
				Details: ScheduleDetails{
					Times: []Clock{
						{Hour: 2, Minute: 45},
						{Hour: 8, Minute: 45},
						{Hour: 14, Minute: 45},
						{Hour: 20, Minute: 45},
					},
				},
			},
		},
		{
			name:      "daily empty schedule",
			schedType: ScheduleTypeDaily,
			sched: ScheduleDetails{
				Times: []Clock{},
			},
			wantErr: ErrInvalidTime,
		},
		{
			name:      "daily invalid hour",
			schedType: ScheduleTypeDaily,
			sched: ScheduleDetails{
				Times: []Clock{
					{Hour: 54, Minute: 0},
				},
			},
			wantErr: ErrInvalidTime,
		},
		{
			name:      "daily invalid minute",
			schedType: ScheduleTypeDaily,
			sched: ScheduleDetails{
				Times: []Clock{
					{Hour: 22, Minute: -10},
				},
			},
			wantErr: ErrInvalidTime,
		},
		{
			name:      "weekly nominal",
			schedType: ScheduleTypeWeekly,
			sched: ScheduleDetails{
				Days: []int{Wednesday, Saturday},
				Time: &Clock{Hour: 10, Minute: 45},
			},
			wantSched: Schedule{
				Type: ScheduleTypeWeekly,
				Details: ScheduleDetails{
					Days: []int{Wednesday, Saturday},
					Time: &Clock{Hour: 10, Minute: 45},
				},
			},
		},
		{
			name:      "weekly empty schedule",
			schedType: ScheduleTypeWeekly,
			sched: ScheduleDetails{
				Days: []int{},
			},
			wantErr: ErrInvalidTime,
		},
		{
			name:      "weekly invalid day",
			schedType: ScheduleTypeWeekly,
			sched: ScheduleDetails{
				Days: []int{33},
				Time: &Clock{Hour: 54, Minute: 0},
			},
			wantErr: ErrInvalidTime,
		},
		{
			name:      "weekly invalid clock",
			schedType: ScheduleTypeWeekly,
			sched: ScheduleDetails{
				Days: []int{Wednesday},
				Time: &Clock{Hour: 22, Minute: -10},
			},
			wantErr: ErrInvalidTime,
		},
		{
			name:      "monthly nominal",
			schedType: ScheduleTypeMonthly,
			sched: ScheduleDetails{
				Days: []int{8, 22},
				Time: &Clock{Hour: 10, Minute: 45},
			},
			wantSched: Schedule{
				Type: ScheduleTypeMonthly,
				Details: ScheduleDetails{
					Days: []int{8, 22},
					Time: &Clock{Hour: 10, Minute: 45},
				},
			},
		},
		{
			name:      "monthly empty schedule",
			schedType: ScheduleTypeMonthly,
			sched: ScheduleDetails{
				Days: []int{},
			},
			wantErr: ErrInvalidTime,
		},
		{
			name:      "monthly invalid day",
			schedType: ScheduleTypeMonthly,
			sched: ScheduleDetails{
				Days: []int{33},
				Time: &Clock{Hour: 54, Minute: 0},
			},
			wantErr: ErrInvalidTime,
		},
		{
			name:      "monthly invalid clock",
			schedType: ScheduleTypeMonthly,
			sched: ScheduleDetails{
				Days: []int{12},
				Time: &Clock{Hour: 22, Minute: -10},
			},
			wantErr: ErrInvalidTime,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sch, err := CreateSchedule(tt.schedType, tt.sched)
			if tt.wantErr != nil {
				if err != tt.wantErr {
					t.Errorf("want error %v, got %v", tt.wantErr, err)
				}
			} else {
				if !reflect.DeepEqual(sch, tt.wantSched) {
					t.Errorf("want next occurrent %v, got %v", tt.wantSched, sch)
				}
			}
		})
	}
}

func TestOccurrences(t *testing.T) {
	tests := []struct {
		name      string
		from      time.Time
		to        time.Time
		sch       Schedule
		wantTimes []time.Time
	}{
		{
			name: "daily",
			from: time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			to:   time.Date(2026, time.November, 2, 10, 45, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeDaily,
				Details: ScheduleDetails{
					Times: []Clock{
						{Hour: 2, Minute: 45},
						{Hour: 8, Minute: 45},
						{Hour: 14, Minute: 45},
						{Hour: 20, Minute: 45},
					},
				},
			},
			wantTimes: []time.Time{
				time.Date(2026, time.November, 1, 20, 45, 0, 0, time.UTC),
				time.Date(2026, time.November, 2, 2, 45, 0, 0, time.UTC),
				time.Date(2026, time.November, 2, 8, 45, 0, 0, time.UTC),
			},
		},
		{
			name: "weekly",
			from: time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			to:   time.Date(2026, time.November, 11, 10, 45, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeWeekly,
				Details: ScheduleDetails{
					Days: []int{Tuesday, Thursday, Sunday},
					Time: &Clock{Hour: 15, Minute: 25},
				},
			},
			wantTimes: []time.Time{
				time.Date(2026, time.November, 3, 15, 25, 0, 0, time.UTC),
				time.Date(2026, time.November, 5, 15, 25, 0, 0, time.UTC),
				time.Date(2026, time.November, 8, 15, 25, 0, 0, time.UTC),
				time.Date(2026, time.November, 10, 15, 25, 0, 0, time.UTC),
			},
		},
		{
			name: "monthly",
			from: time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			to:   time.Date(2027, time.January, 1, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeMonthly,
				Details: ScheduleDetails{
					Days: []int{1, 15},
					Time: &Clock{Hour: 15, Minute: 25},
				},
			},
			wantTimes: []time.Time{
				time.Date(2026, time.November, 15, 15, 25, 0, 0, time.UTC),
				time.Date(2026, time.December, 1, 15, 25, 0, 0, time.UTC),
				time.Date(2026, time.December, 15, 15, 25, 0, 0, time.UTC),
				time.Date(2027, time.January, 1, 15, 25, 0, 0, time.UTC),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dts := tt.sch.Occurrences(tt.from, tt.to)
			if !reflect.DeepEqual(dts, tt.wantTimes) {
				t.Errorf("want occurrences %v, got %v", tt.wantTimes, dts)
			}
		})
	}
}

func TestNext(t *testing.T) {
	tests := []struct {
		name     string
		now      time.Time
		sch      Schedule
		wantTime time.Time
		wantErr  error
	}{
		{
			name: "daily resolve to same day",
			now:  time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeDaily,
				Details: ScheduleDetails{
					Times: []Clock{
						{Hour: 2, Minute: 45},
						{Hour: 8, Minute: 45},
						{Hour: 14, Minute: 45},
						{Hour: 20, Minute: 45},
					},
				},
			},
			wantTime: time.Date(2026, time.November, 1, 20, 45, 0, 0, time.UTC),
		},
		{
			name: "daily resolve to next day",
			now:  time.Date(2026, time.November, 1, 20, 46, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeDaily,
				Details: ScheduleDetails{
					Times: []Clock{
						{Hour: 2, Minute: 45},
						{Hour: 8, Minute: 45},
						{Hour: 14, Minute: 45},
						{Hour: 20, Minute: 45},
					},
				},
			},
			wantTime: time.Date(2026, time.November, 2, 2, 45, 0, 0, time.UTC),
		},
		{
			name: "daily at month and year boundary",
			now:  time.Date(2026, time.December, 31, 20, 46, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeDaily,
				Details: ScheduleDetails{
					Times: []Clock{
						{Hour: 2, Minute: 45},
						{Hour: 8, Minute: 45},
						{Hour: 14, Minute: 45},
						{Hour: 20, Minute: 45},
					},
				},
			},
			wantTime: time.Date(2027, time.January, 1, 2, 45, 0, 0, time.UTC),
		},
		{
			name: "weekly Sunday resolve to Sunday next week",
			now:  time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeWeekly,
				Details: ScheduleDetails{
					Days: []int{Sunday},
					Time: &Clock{Hour: 16, Minute: 0},
				},
			},
			wantTime: time.Date(2026, time.November, 8, 16, 0, 0, 0, time.UTC),
		},
		{
			name: "weekly Sunday resolve to next day",
			now:  time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeWeekly,
				Details: ScheduleDetails{
					Days: []int{Monday},
					Time: &Clock{Hour: 17, Minute: 30},
				},
			},
			wantTime: time.Date(2026, time.November, 2, 17, 30, 0, 0, time.UTC),
		},
		{
			name: "weekly Monday resolve to same day",
			now:  time.Date(2026, time.November, 2, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeWeekly,
				Details: ScheduleDetails{
					Days: []int{Monday},
					Time: &Clock{Hour: 17, Minute: 30},
				},
			},
			wantTime: time.Date(2026, time.November, 2, 17, 30, 0, 0, time.UTC),
		},
		{
			name: "weekly Monday resolve to next day",
			now:  time.Date(2026, time.November, 2, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeWeekly,
				Details: ScheduleDetails{
					Days: []int{Tuesday},
					Time: &Clock{Hour: 17, Minute: 30},
				},
			},
			wantTime: time.Date(2026, time.November, 3, 17, 30, 0, 0, time.UTC),
		},
		{
			name: "weekly Monday resolve to next Sunday",
			now:  time.Date(2026, time.November, 2, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeWeekly,
				Details: ScheduleDetails{
					Days: []int{Sunday},
					Time: &Clock{Hour: 17, Minute: 30},
				},
			},
			wantTime: time.Date(2026, time.November, 8, 17, 30, 0, 0, time.UTC),
		},
		{
			name: "weekly Saturday resolve to next Sunday",
			now:  time.Date(2026, time.November, 7, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeWeekly,
				Details: ScheduleDetails{
					Days: []int{Sunday},
					Time: &Clock{Hour: 17, Minute: 30},
				},
			},
			wantTime: time.Date(2026, time.November, 8, 17, 30, 0, 0, time.UTC),
		},
		{
			name: "monthly within same month",
			now:  time.Date(2026, time.November, 1, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeMonthly,
				Details: ScheduleDetails{
					Days: []int{1, 3},
					Time: &Clock{Hour: 12, Minute: 30},
				},
			},
			wantTime: time.Date(2026, time.November, 3, 12, 30, 0, 0, time.UTC),
		},
		{
			name: "monthly resolve to next month",
			now:  time.Date(2026, time.November, 3, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeMonthly,
				Details: ScheduleDetails{
					Days: []int{1, 3},
					Time: &Clock{Hour: 12, Minute: 30},
				},
			},
			wantTime: time.Date(2026, time.December, 1, 12, 30, 0, 0, time.UTC),
		},
		{
			name: "monthly on 31",
			now:  time.Date(2026, time.November, 3, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeMonthly,
				Details: ScheduleDetails{
					Days: []int{31},
					Time: &Clock{Hour: 12, Minute: 30},
				},
			},
			wantTime: time.Date(2026, time.December, 31, 12, 30, 0, 0, time.UTC),
		},
		{
			name: "monthly on 29 on leap year",
			now:  time.Date(2024, time.January, 30, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeMonthly,
				Details: ScheduleDetails{
					Days: []int{29},
					Time: &Clock{Hour: 12, Minute: 30},
				},
			},
			wantTime: time.Date(2024, time.February, 29, 12, 30, 0, 0, time.UTC),
		},
		{
			name: "monthly on 29 on non-leap year",
			now:  time.Date(2025, time.January, 30, 16, 15, 0, 0, time.UTC),
			sch: Schedule{
				Type: ScheduleTypeMonthly,
				Details: ScheduleDetails{
					Days: []int{29},
					Time: &Clock{Hour: 12, Minute: 30},
				},
			},
			wantTime: time.Date(2025, time.March, 29, 12, 30, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts, err := tt.sch.Next(tt.now)
			if tt.wantErr != nil {
				if err != tt.wantErr {
					t.Errorf("want error %v, got %v", tt.wantErr, err)
				}
			} else {
				if err != nil {
					t.Fatalf("want next occurrence %v, got error %v", tt.wantTime, err)
				}
				if ts != tt.wantTime {
					t.Errorf("want next occurrence %v, got %v", tt.wantTime, ts)
				}
			}
		})
	}
}
