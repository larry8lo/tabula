package worker

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/larry8lo/tabula/internal/schedule"
	"github.com/larry8lo/tabula/internal/store"
)

// fakeClock is a settable clock that is safe for concurrent use.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// syncBuffer is a bytes.Buffer that is safe for concurrent use.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type testHarness struct {
	g      *Generator
	tick   chan time.Time
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

func openStore(t *testing.T, db string) *store.Store {
	// create a testing context and store in order to test generator
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), db))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func createTestHarness(t *testing.T, s *store.Store, now *fakeClock,
	notifyFn func(ctx context.Context, title, message string) error, logOut io.Writer) *testHarness {
	logger := slog.New(slog.NewTextHandler(logOut, nil))
	gen := Generator{store: s, logger: logger, now: now.Now, notify: notifyFn}
	tick := make(chan time.Time)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		gen.Run(ctx, tick)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return &testHarness{
		g:      &gen,
		tick:   tick,
		ctx:    ctx,
		cancel: cancel,
		done:   done,
	}
}

func notifyCounter() (*atomic.Int32, func(ctx context.Context, title, message string) error) {
	var notifyCount atomic.Int32
	notifyFn := func(ctx context.Context, title, message string) error {
		notifyCount.Add(1)
		return nil
	}
	return &notifyCount, notifyFn
}

func TestRun(t *testing.T) {
	s := openStore(t, "generator_test.db")

	// create a Generator and run it
	ctx := t.Context()
	t0 := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.Local)
	now := &fakeClock{t: t0}
	notifyCount, notifyFn := notifyCounter()
	th := createTestHarness(t, s, now, notifyFn, io.Discard)

	dueTime := time.Date(2026, time.November, 2, 12, 30, 0, 0, time.Local)
	task, err := s.CreateTask(ctx, "Test Task", dueTime.Format(store.TimeFormat), nil, t0)
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// jump ahead by 1 day to see that notification hasn't gone out yet
	now.Set(time.Date(2026, time.November, 2, 12, 0, 0, 0, time.Local))
	th.tick <- now.Now()
	th.tick <- now.Now()
	task1, err := s.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if task1.Notified != 0 {
		t.Errorf("want task notified 0, got %d", task1.Notified)
	}
	if got := notifyCount.Load(); got != 0 {
		t.Errorf("want notifyCount 0, got %d", got)
	}

	// jump to due_time and we should get a notification
	now.Set(time.Date(2026, time.November, 2, 12, 30, 0, 0, time.Local))
	th.tick <- now.Now()
	th.tick <- now.Now()
	task2, err := s.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if task2.Notified != 1 {
		t.Errorf("want task notified 1, got %d", task2.Notified)
	}
	if got := notifyCount.Load(); got != 1 {
		t.Errorf("want notifyCount 1, got %d", got)
	}
}

func TestRunCompleted(t *testing.T) {
	s := openStore(t, "generator_completed_test.db")

	// create a Generator and run it
	ctx := t.Context()
	t0 := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.Local)
	now := &fakeClock{t: t0}
	notifyCount, notifyFn := notifyCounter()
	th := createTestHarness(t, s, now, notifyFn, io.Discard)

	dueTime := time.Date(2026, time.November, 2, 12, 30, 0, 0, time.Local)
	task, err := s.CreateTask(ctx, "Test Task", dueTime.Format(store.TimeFormat), nil, t0)
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	// update task to be done
	tu := store.TaskUpdate{
		Status: store.NewOptional(store.StatusComplete),
	}
	_, err = s.UpdateTask(ctx, task.ID, tu)
	if err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}

	// jump ahead after due_date to check there's no notification
	now.Set(time.Date(2026, time.November, 2, 12, 35, 0, 0, time.Local))
	th.tick <- now.Now()
	th.tick <- now.Now()
	task2, err := s.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if task2.Notified != 0 {
		t.Errorf("want task notified 0, got %d", task2.Notified)
	}
	if got := notifyCount.Load(); got != 0 {
		t.Errorf("want notifyCount 0, got %d", got)
	}
}

func TestRunRecurring(t *testing.T) {
	// create a testing context and store in order to test generator
	s := openStore(t, "generator_recurring_test.db")

	// create seed data
	t0 := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.Local)
	sch := schedule.Schedule{
		Type: schedule.ScheduleTypeDaily,
		Details: schedule.ScheduleDetails{
			Times: []schedule.Clock{{Hour: 13, Minute: 15}},
		},
	}
	rt, err := s.CreateRecurringTask(t.Context(), "Test Task", nil, sch, t0)
	if err != nil {
		t.Fatalf("CreateRecurringTask: %v", err)
	}
	rtID := rt.ID

	// create a Generator and run it
	now := &fakeClock{t: t0}
	notifyCount, notifyFn := notifyCounter()
	th := createTestHarness(t, s, now, notifyFn, io.Discard)

	ts, err := s.ListTasks(th.ctx)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(ts) != 1 {
		t.Fatalf("want 1 tasks, got %d", len(ts))
	}
	if ts[0].RecurringTaskID == nil {
		t.Fatalf("want recurring task id %d, got nil", rtID)
	}
	if *ts[0].RecurringTaskID != rtID {
		t.Fatalf("want recurring task id %d, got %d", rtID, ts[0].ID)
	}

	// jump ahead two days and run GenerateAll, and we should get
	// one catch up task and one future task
	t1 := time.Date(2026, time.November, 3, 12, 0, 0, 0, time.Local)
	now.Set(t1)
	th.tick <- now.Now()
	th.tick <- now.Now()

	ts, err = s.ListTasks(th.ctx)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(ts) != 3 {
		t.Fatalf("want 3 tasks, got %d", len(ts))
	}
	dt0 := time.Date(2026, time.November, 1, 13, 15, 0, 0, time.Local)
	wants := []struct {
		createdAt string
		dueTime   string
		notified  int
	}{
		{
			createdAt: t0.Format(store.CreatedTimeFormat),
			dueTime:   dt0.Format(store.TimeFormat),
			notified:  1,
		},
		{
			createdAt: t1.Format(store.CreatedTimeFormat),
			dueTime:   dt0.AddDate(0, 0, 1).Format(store.TimeFormat),
			notified:  1,
		},
		{
			createdAt: t1.Format(store.CreatedTimeFormat),
			dueTime:   dt0.AddDate(0, 0, 2).Format(store.TimeFormat),
			notified:  0,
		},
	}
	for i := range len(wants) {
		if ts[i].CreatedAt != wants[i].createdAt {
			t.Errorf("want ts[%d].CreatedAt '%s', got '%s'", i, wants[i].createdAt, ts[i].CreatedAt)
		}
		if ts[i].DueTime != wants[i].dueTime {
			t.Errorf("want ts[%d].DueTime '%s', got '%s'", i, wants[i].dueTime, ts[i].DueTime)
		}
		if ts[i].Notified != wants[i].notified {
			t.Errorf("want ts[%d].Notified '%d', got '%d'", i, wants[i].notified, ts[i].Notified)
		}
	}
	if got := notifyCount.Load(); got != 2 {
		t.Errorf("want 2 notifications, got %d", got)
	}

	// tick again at same time, should not notify any task
	th.tick <- now.Now()
	th.tick <- now.Now()
	if got := notifyCount.Load(); got != 2 {
		t.Errorf("want 2 notifications, got %d", got)
	}

	// tick at
	now.Set(time.Date(2026, time.November, 3, 13, 15, 0, 0, time.Local))
	th.tick <- now.Now()
	th.tick <- now.Now()
	if got := notifyCount.Load(); got != 3 {
		t.Errorf("want 2 notifications, got %d", got)
	}
}

func TestRunISODueTime(t *testing.T) {
	s := openStore(t, "generator_iso_due_date_test.db")

	// create a Generator and run it
	ctx := t.Context()
	t0 := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.Local)
	now := &fakeClock{t: t0}
	notifyCount, notifyFn := notifyCounter()
	th := createTestHarness(t, s, now, notifyFn, io.Discard)

	dueTime := "2026-11-02T20:30:00.000Z"
	_, err := s.CreateTask(ctx, "Test Task", dueTime, nil, t0)
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("LoadLocation failed: %v", err)
	}
	t1 := time.Date(2026, time.November, 2, 12, 29, 0, 0, la)
	now.Set(t1)
	th.tick <- now.Now()
	th.tick <- now.Now()
	if got := notifyCount.Load(); got != 0 {
		t.Errorf("want notifyCount 0, got %d", got)
	}
	t1 = time.Date(2026, time.November, 2, 12, 30, 0, 0, la)
	now.Set(t1)
	th.tick <- now.Now()
	th.tick <- now.Now()
	if got := notifyCount.Load(); got != 1 {
		t.Errorf("want notifyCount 0, got %d", got)
	}
}

func TestRunRecoversFromPanic(t *testing.T) {
	s := openStore(t, "generator_panic_test.db")
	t0 := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.Local)
	clock := &fakeClock{t: t0}

	var calls atomic.Int32
	notifyFn := func(ctx context.Context, title, message string) error {
		if calls.Add(1) == 1 {
			panic("notifier exploded") // first call only
		}
		return nil
	}
	var logs syncBuffer
	th := createTestHarness(t, s, clock, notifyFn, &logs)

	task, err := s.CreateTask(t.Context(), "Feed the dog",
		t0.Add(30*time.Minute).Format(store.TimeFormat), nil, t0)
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	clock.Set(t0.Add(time.Hour))
	th.tick <- clock.Now() // pass 1: notify panics, process recovers
	th.tick <- clock.Now() // received only once pass 1 is over; starts pass 2
	th.tick <- clock.Now() // pass 2 is done

	if got := calls.Load(); got != 2 {
		t.Errorf("want 2 notify calls, got %d", got)
	}
	got, err := s.GetTask(t.Context(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.Notified != 1 {
		t.Errorf("want task notified after recovery, got %d", got.Notified)
	}
	if !strings.Contains(logs.String(), "notifier exploded") {
		t.Errorf("want panic logged, got log: %s", logs.String())
	}
}
