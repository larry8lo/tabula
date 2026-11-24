# Tabula in Go — Design Doc

> Rewrite of the Tabula task/reminder app (currently Python + Flask) in Go, as a project for learning HTTP servers and concurrency.

**Status:** Stages 1–3 complete; stage 4 (schedules and recurring API) next
**Owner:** Lawrence Lo
**Branch:** `go-rewrite`
**Last updated:** 2026-11-23

---

## 1. Purpose

Tabula is a personal task and reminder app: a web UI with a sortable task table, recurring task rules, and desktop notifications when tasks come due, backed by SQLite. It also has an MCP server (`tabula_mcp.py`) so Claude can manage tasks.

This rewrite replaces the Flask server (`app.py`) with a Go server. It is primarily a learning project: each stage introduces one area of server-side Go, ending with the concurrency in the background worker.

## 2. Goals

- **Drop-in compatible.** The Go server implements the same REST API (endpoints, request and response shapes, and status codes) and uses the same SQLite schema, so the existing frontend (`static/app.js`, `templates/index.html`) and `tabula_mcp.py` work unchanged, against the same `~/.tabula/tabula.db`. Error **message text** is the one intentional difference: the Go server reports which field is wrong (see §4).
- **A single binary** with the frontend embedded (`//go:embed`), replacing the virtualenv and the start/stop scripts.
- **Correct under concurrency.** Every request runs in its own goroutine, alongside the background worker. Races that are rare in the Python version (see §7, Q6) must be fixed, and verified with `go test -race`.
- **Clean shutdown.** Ctrl-C or `SIGTERM` stops accepting requests, lets in-flight requests finish, and stops the background worker.
- **Tested.** Handlers tested with `httptest`, the store against a temporary database, and schedule logic with an injected clock.

## 3. Non-goals (for now)

- Changing the frontend or the MCP server (beyond pointing them at the Go server).
- Multi-user support, authentication, or remote access. Tabula stays a local, single-user app on `127.0.0.1`.
- Notifications on platforms other than macOS (other platforms log instead, as today).
- Fixing the behavioral quirks in §7 during the port, unless noted. The first goal is parity; fixes come after.

## 4. API contract

All endpoints are under `127.0.0.1:5050`. Request and response bodies are JSON. Errors are returned as `{"error": "<message>"}` with the status shown.

**Error messages are specific to the problem** (`name is required` rather than Python's combined `name and due_time are required`). Both clients display the `error` text but never parse it: the frontend shows it in the open dialog, and the MCP server passes it to Claude. So the wording can differ from Python's without breaking either. Status codes must still match. The tables below list the Go server's messages; the task endpoints are final, and the recurring endpoints still show Python's messages until stage 4.

### 4.1 Pages and static files

| Method & path | Response |
|---|---|
| `GET /` | `templates/index.html` (contains no template syntax, so it can be served as a static file) |
| `GET /static/<file>` | Files from `static/`: `app.js`, `style.css`, `favicon.ico`, `favicon.svg`, `apple-touch-icon.png` |

### 4.2 Tasks

| Method & path | Request body | Success | Errors |
|---|---|---|---|
| `GET /api/tasks` | — | `200`, array of tasks ordered by `due_time`, then `id` | — |
| `POST /api/tasks` | `name` (required), `due_time` (required), `notes` | `201`, the created task | `400` `invalid request body`; `400` `name is required`; `400` `due_time is required`; `400` `invalid due_time format` |
| `POST /api/tasks/quick` | `name` (required), `preset` (required), `notes` | `201`, the created task | `400` `invalid request body`; `400` `name is required`; `400` `preset is required`; `400` `invalid preset: <preset>` |
| `PATCH /api/tasks/{id}` | Any of `name`, `due_time`, `status`, `notes` | `200`, the updated task | `400` `invalid request body`; `400` `name is required`; `400` `due_time is required`; `400` `invalid due_time format`; `400` `invalid status`; `400` `no updates provided`; `404` `task not found` |
| `DELETE /api/tasks/{id}` | — | `204`, even if the task doesn't exist | — |
| `POST /api/tasks/bulk` | `ids` (non-empty list of integers), `action` (`delete`, `complete`, or `cancel`) | `204` | `400` `invalid request body` (invalid JSON, or an id that isn't an integer); `400` `invalid request` (unknown action, or empty `ids`) |

Details:
- **New tasks** start with `status` `in_progress` and `notified` `0`; `created_at` is the current local time to the second.
- **`notes`** is trimmed; an empty or missing value is stored as `null`. `name` is trimmed.
- **Presets** (`POST /api/tasks/quick`), computed in local time:

  | Preset | Due |
  |---|---|
  | `15m`, `1h`, `4h` | Now plus 15 minutes, 1 hour, 4 hours |
  | `eod` | Today at 23:59 |
  | `eot` | Tomorrow at 23:59 |
  | `eow` | Sunday at 23:59 (today, if today is Sunday) |

- **Validation.** `name` must be non-empty after trimming. `due_time` must be RFC 3339 (the browser's `2026-11-18T23:00:00.000Z`) or local minutes (`2026-11-18T15:00`); Python accepted any string (Q8). A body that isn't valid JSON, or has a field of the wrong type (`{"name": 42}`), is `invalid request body`; Python treated invalid JSON as an empty body and crashed (`500`) on wrong types.
- **`PATCH`** updates only the fields present in the body. Setting `due_time` also resets `notified` to `0`, so the task notifies again. A field set to `null` is different from an absent field: `"notes": null` clears the notes. The update runs before the existence check, so a missing task returns `404` without side effects.
- **Bulk** `complete` and `cancel` set `status` to `complete` and `canceled`. Unknown ids are ignored.

### 4.3 Recurring rules

| Method & path | Request body | Success | Errors |
|---|---|---|---|
| `GET /api/recurring` | — | `200`, array of rules, newest first (`created_at` desc, then `id` desc) | — |
| `POST /api/recurring` | `name` (required), `notes`, `schedule_type`, `schedule` | `201`, the created rule; instances are generated immediately | `400` `name is required`; `400` schedule validation message |
| `GET /api/recurring/{id}` | — | `200`, the rule | `404` `not found` |
| `PATCH /api/recurring/{id}` | Any of `name`, `notes`, `schedule_type`, `schedule` | `200`, the updated rule | `400` `name cannot be empty`; `400` schedule validation message; `404` `not found` |
| `DELETE /api/recurring/{id}` | — | `204`, even if the rule doesn't exist | — |

**Schedules.** `schedule_type` is one of `daily`, `weekly`, or `monthly`, and `schedule` is an object whose shape depends on it:

| Type | `schedule` | Validation |
|---|---|---|
| `daily` | `{"times": ["09:00", "17:30"]}` | Non-empty list of `HH:MM` times (stored as given, not sorted or deduplicated) |
| `weekly` | `{"days": [0, 2, 4], "time": "09:30"}` | Days are integers `0` (**Monday**) through `6` (Sunday); stored sorted and deduplicated |
| `monthly` | `{"days": [1, 15], "time": "08:00"}` | Days are integers `1` through `31`; stored sorted and deduplicated. A day that doesn't exist in a month (31 in April) is skipped that month. |

Validation messages, returned as `400`:
- `invalid schedule_type`
- `schedule must be an object`
- `daily schedule requires a non-empty list of HH:MM times`
- `schedule requires a valid HH:MM time`
- `schedule requires a non-empty list of days`
- `weekly days must be integers 0 (Monday) through 6 (Sunday)`
- `monthly days must be integers 1 through 31`

**`PATCH`** of a rule keeps absent fields unchanged and revalidates the result. It then deletes the rule's tasks that are **not yet due** (the "preview" instance) and generates a fresh upcoming instance. Tasks already due stay as history.

**`DELETE`** removes the rule only. Its generated tasks remain, with `recurring_task_id` still pointing at the deleted rule.

## 5. Data model

### 5.1 Schema

The Go server must create these tables if they don't exist, and add the `notes`, `notified`, and `recurring_task_id` columns to an older `tasks` table, as `init_db()` does.

```sql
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

CREATE TABLE IF NOT EXISTS recurring_tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    notes TEXT,
    schedule_type TEXT NOT NULL,                  -- daily | weekly | monthly
    schedule_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    last_generated_date TEXT                      -- YYYY-MM-DD
);
```

The database file defaults to `~/.tabula/tabula.db`; the directory is created if missing.

### 5.2 JSON shapes

**Task:**

```json
{
  "id": 12,
  "name": "Call dentist",
  "due_time": "2026-11-16T15:00",
  "status": "in_progress",
  "created_at": "2026-11-15T09:12:44",
  "notes": null,
  "notified": 0,
  "recurring_task_id": null
}
```

`notified` is a number (`0` or `1`), not a boolean, because Python returns the SQLite integer as-is. `notes` and `recurring_task_id` may be `null`.

**Recurring rule:** the row with `schedule_json` replaced by a parsed `schedule` object:

```json
{
  "id": 3,
  "name": "Standup",
  "notes": null,
  "schedule_type": "weekly",
  "schedule": {"days": [0, 2, 4], "time": "09:30"},
  "created_at": "2026-11-01T08:00:00",
  "last_generated_date": "2026-11-15"
}
```

### 5.3 Time formats

Times are stored as strings, in more than one format (see §7, Q1):

| Source | Format | Example |
|---|---|---|
| Browser (custom date picker) | UTC ISO 8601 from `toISOString()` | `2026-11-16T23:00:00.000Z` |
| Quick presets, recurring instances | Local time, minute precision, no zone | `2026-11-16T15:00` |
| `created_at` | Local time, second precision | `2026-11-15T09:12:44` |

To compare a due time with the current time, a value ending in `Z` is converted from UTC to local time; anything else is read as local time.

## 6. Background worker

Every 30 seconds (and once at startup), the worker:

1. **Generates recurring instances.** For each rule, for every day from the day after `last_generated_date` (or today, for a new rule) through today, it creates an `in_progress` task at each scheduled time that matches that day, unless one already exists for that rule and `due_time`. It sets `last_generated_date` to today, then makes sure the rule has one **upcoming** instance: if none of its tasks is due after now, it creates one for the next occurrence, so the next one is visible in the task list ahead of time.
2. **Sends notifications.** For each task with `status` `in_progress` and `notified` `0` whose due time has passed, it shows a macOS notification (title `Tabula`, message `"<name>" is due`, via `osascript`, 5-second timeout) and sets `notified` to `1`. On other platforms it logs the notification instead.

An error in one step is logged and doesn't stop the loop. Creating a recurring rule (`POST /api/recurring`) also runs step 1 immediately, inside the request.

## 7. Known quirks in the Python version

These are documented so the port can decide, case by case, whether to preserve or fix them. The default is **preserve** (for compatibility) until stage 3 is complete.

| # | Quirk | Plan |
|---|---|---|
| Q1 | **Mixed time formats.** UTC (`...Z`) and local times are stored side by side, but tasks are sorted, and compared with `now`, as **strings**. Across the two formats, string order isn't time order, so sorting and the "upcoming instance" check can be wrong. | Preserve at first. Later: normalize on write, with a one-time migration. |
| Q2 | **`notified` is an integer** in JSON. | Preserve (part of the API). |
| Q3 | **`DELETE` returns `204` for ids that don't exist.** | **Preserved.** The frontend only clears its selection and reloads the list after a successful delete, so a `404` would leave a task deleted elsewhere stuck on screen. |
| Q4 | **Bulk with non-integer ids** raises a server error (`500`). | **Fixed:** decoding `ids` as `[]int64` rejects them with `400` `invalid request body`. |
| Q5 | **Deleting a rule leaves `recurring_task_id` pointing at it.** The UI then gets `404` when it opens that rule. | Preserve; revisit later. |
| Q6 | **Duplicate recurring instances under concurrency.** Generation checks for an existing task, then inserts, without a transaction or unique constraint. `POST /api/recurring` and the worker can run it at the same time, and both can insert the same occurrence. | **Fix in stage 5**, after reproducing it with a concurrent test. |
| Q7 | **Daily times aren't sorted or deduplicated** when saved, unlike weekly and monthly days. | Preserve the stored form; generation already handles duplicates. |
| Q8 | **`POST /api/tasks` doesn't validate `due_time`.** An unparseable value is stored, and later breaks the notification check for that row. | **Fixed:** `POST` and `PATCH` reject it with `400` `invalid due_time format`. |

## 8. Architecture

```
tabula/
├── go.mod                 module github.com/larry8lo/tabula
├── main.go                flags, wiring, //go:embed, signal handling, shutdown
├── static/                existing frontend, embedded into the binary
├── templates/index.html
├── internal/
│   ├── store/             database/sql access: schema init, tasks, recurring rules
│   ├── schedule/          schedule types, validation, next-occurrence logic (pure; clock injected)
│   ├── api/               HTTP handlers, routing, JSON encoding and errors
│   └── worker/            background generation and notification loop
├── app.py, tabula_mcp.py  Python version, kept as the reference until cutover
```

- **Routing:** the standard library's `http.ServeMux` with Go 1.22 patterns, such as `"PATCH /api/tasks/{id}"` and `r.PathValue("id")`. No web framework.
- **Database:** `database/sql` with `modernc.org/sqlite`, a pure-Go driver. Avoiding cgo keeps builds and cross-compilation simple.
- **Embedding:** `main.go` sits at the repo root so `//go:embed static templates` can include the existing frontend; embedded paths can't reach outside the package directory.
- **Time:** functions that depend on the current time take it as a parameter (or a `now func() time.Time`), so tests can control it.
- **Configuration:** flags with environment fallbacks: `-addr` (default `127.0.0.1:5050`) and `-db` (default `~/.tabula/tabula.db`).

**Development setup.** Run the Go server on another port (`-addr 127.0.0.1:5051`) against a **copy** of the database (`-db ./dev.db`). Don't run the Python and Go servers on the same database at once: both workers would generate instances and send notifications. To test the MCP server against Go, set `TABULA_URL=http://127.0.0.1:5051` and `TABULA_AUTOSTART=0`.

## 9. Stages

| # | Stage | Builds | Go concepts | Done when | Status |
|---|---|---|---|---|---|
| 1 | Server skeleton | Serve `/` and `/static/` from embedded files; request logging; graceful shutdown | `net/http`, `http.Handler`, `ServeMux`, `//go:embed`, `log/slog`, `signal.NotifyContext`, `Server.Shutdown`, flags | The Go binary serves the UI (API calls fail for now), logs each request, and exits cleanly on Ctrl-C while a request is in flight | ✔️ |
| 2 | Data layer | `internal/store`: open and migrate the schema; task and rule CRUD | `database/sql`, connection pools, `Scan`, `NULL` handling, transactions, contexts on queries | Store tests pass against a temporary database, and the store can read an existing `tabula.db` | ✔️ |
| 3 | Task API | All `/api/tasks` endpoints | JSON encoding and decoding, struct tags, validation, partial updates (absent vs. `null`), `httptest` | Handler tests pass, and the existing web UI works against the Go server for one-time tasks | ✔️ |
| 4 | Schedules and recurring API | `internal/schedule` and the `/api/recurring` endpoints | Modeling a JSON union, `time` arithmetic, weekday conversion (Python's Monday = 0 vs. Go's Sunday = 0), injected clocks | Table-driven schedule tests pass, including month-end and week boundaries; recurring rules work in the UI | 💡 |
| 5 | Background worker | `internal/worker`: generation and notifications | Goroutines, `time.Ticker`, `select`, `context` cancellation, `sync.WaitGroup`, `exec.CommandContext`, `go test -race` | Q6 is reproduced by a concurrent test and then fixed; the worker stops cleanly on shutdown | 💡 |
| 6 | Operations | Replace `start.sh`/`stop.sh`; server timeouts; panic recovery | Middleware, `http.Server` timeouts, `http.MaxBytesReader` | The binary runs as the everyday Tabula; the MCP server works against it | 💡 |
| 7 | Optional: MCP server in Go | Port `tabula_mcp.py` | stdio protocols, JSON-RPC | Claude can manage tasks through the Go MCP server | 💡 |

Status key: 💡 not started · 🚧 in progress · ✔️ done

## 10. Open questions

1. How should a request that arrives during shutdown be handled, and how long should shutdown wait for in-flight requests before giving up?
2. Q6 fix: a unique index on `(recurring_task_id, due_time)` with `INSERT OR IGNORE`, a mutex that serializes generation, or both? The index protects against any writer, including the Python server; the mutex also avoids wasted work.
3. Q1 fix: which single time format to store (UTC or local with offset), and how to migrate existing rows?
4. SQLite and concurrent writers: use WAL mode and a busy timeout, or limit the pool to one writer connection?

## 11. Decision log

| Date | Decision |
|---|---|
| 2026-11-15 | Rewrite the Flask server in Go as a server and concurrency learning project, on branch `go-rewrite` of the existing repo. The Python version stays as the reference until cutover. |
| 2026-11-15 | Keep the REST API and SQLite schema identical, so the existing frontend and MCP server work unchanged. |
| 2026-11-15 | Standard library `net/http` routing (no framework); `modernc.org/sqlite` (pure Go) as the database driver. |
| 2026-11-15 | Go module at the repo root, so `//go:embed` can include the existing `static/` and `templates/`. |
| 2026-11-20 | Error messages name the specific problem (`name is required`, `task not found`) instead of matching Python's text. Clients display but don't parse them, so compatibility is unaffected; status codes still match Python. |
| 2026-11-23 | Stage 2 complete: `Open` adds the `notes`, `notified`, and `recurring_task_id` columns to databases from older Tabula versions, as Python's `init_db()` does; the migration is safe to repeat. Without `-db`, the server uses `~/.tabula/tabula.db`, creating the directory if needed. |
| 2026-11-23 | Code organized into files by concern (`main.go`, `routes.go`, `tasks.go`, `validate.go`, `middleware.go`, `respond.go`), with tests alongside. `run` takes its context, log output, and a ready callback as parameters, so it can be tested end to end on a random port. |
| 2026-11-21 | Stage 3 complete: all `/api/tasks` endpoints implemented, and the existing web UI verified against the Go server with a copy of the real database. `DELETE` keeps Python's `204` for missing ids (Q3). Bulk operations are single SQL statements, which SQLite runs atomically, so they need no explicit transaction. |
| 2026-11-20 | `due_time` is validated on create and update (Q8); preset due times use Python's format, `YYYY-MM-DDTHH:MM` local (`store.TimeFormat`). |
