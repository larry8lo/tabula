package main

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/larry8lo/tabula/internal/store"
)

// Generator runs recurring-task generation on a schedule
type Generator struct {
	store  *store.Store
	logger *slog.Logger
	now    func() time.Time
	notify func(ctx context.Context, title, message string) error
}

// Run generates and notifies at startup, then on every tick, until ctx is
// cancelled.
func (g *Generator) Run(ctx context.Context, tick <-chan time.Time) {
	g.process(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			g.process(ctx)
		}
	}
}

func (g *Generator) safely(step string, fn func()) {
	defer func() {
		if v := recover(); v != nil {
			g.logger.Error("worker pass panicked", "step", step, "panic", v,
				"stack", string(debug.Stack()))
		}
	}()
	fn()
}

// process is the single step in Run loop that generates new instances of
// recurring tasks, and notifies overdue tasks.
func (g *Generator) process(ctx context.Context) {
	g.safely("generate", func() { g.generate(ctx) })
	if g.notify != nil {
		g.safely("notifyDueTasks", func() { g.notifyDueTasks(ctx) })
	}
}

func (g *Generator) generate(ctx context.Context) error {
	err := g.store.GenerateAll(ctx, g.now())
	if err != nil {
		g.logger.Error("generation failed", "error", err)
	}
	return err
}

// notifyDueTasks finds all overdue unnotified tasks, notifies user using
// notify function, then marks the tasks as notified.
func (g *Generator) notifyDueTasks(ctx context.Context) {
	now := g.now()
	tasks, err := g.store.ListUnnotifiedTasks(ctx)
	if err != nil {
		g.logger.Error("notifyDueTasks failed", "error", err)
		return
	}
	for _, task := range tasks {
		dueTime, err := parseDueTime(task.DueTime, now.Location())
		if err != nil {
			g.logger.Warn("skipping task with bad due_time", "id", task.ID, "due_time", task.DueTime)
			continue
		}
		if dueTime.After(now) {
			continue // not due yet
		}
		if err := g.notify(ctx, "Tabula", fmt.Sprintf(`"%s" is due`, task.Name)); err != nil {
			g.logger.Error("notification failed", "id", task.ID, "error", err)
		}
		if err := g.store.MarkTaskNotified(ctx, task.ID, task.DueTime); err != nil {
			g.logger.Error("marking task notified failed", "id", task.ID, "error", err)
		}
	}
}

// parseDueTime parses either stored format. Local times are read in loc.
func parseDueTime(s string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.ParseInLocation(store.TimeFormat, s, loc)
}
