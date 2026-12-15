# Tabula in Go — Design Doc

> Rewrite of the Tabula task/reminder app (originally Python + Flask) in Go, as a project for learning HTTP servers and concurrency.

**Status:** Stages 1–6 complete; the Go server is the everyday Tabula. Stage 7 (MCP server in Go) in progress: code restructured into `cmd/` and `internal/` packages; protocol spike next. The Q1 fix remains.
**Owner:** Lawrence Lo
**Branch:** `go-rewrite`
**Last updated:** 2026-12-14

---

## 1. Purpose

Tabula is a personal task and reminder app: a web UI with a sortable task table, recurring task rules, and desktop notifications when tasks come due, backed by SQLite. It also has an MCP server (`tabula_mcp.py`) so Claude can manage tasks.

This rewrite replaces the Flask server (`app.py`) with a Go server. It is primarily a learning project: each stage introduces one area of server-side Go, ending with the concurrency in the background worker.

## 2. Goals

- **Drop-in compatible.** The Go server implements the same REST API (endpoints, request and response shapes, and status codes) and uses the same SQLite schema, so the existing frontend (`static/app.js`, `templates/index.html`) and `tabula_mcp.py` work unchanged, against the same `~/.tabula/tabula.db`. Error **message text** is the one intentional difference: the Go server reports which field is wrong (see §4).
- **A single binary** with the frontend embedded (`//go:embed`), replacing the virtualenv. `start.sh` and `stop.sh` remain, much simpler, as the entry points the MCP server uses (§11).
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

**Error messages are specific to the problem** (`name is required` rather than Python's combined `name and due_time are required`). Both clients display the `error` text but never parse it: the frontend shows it in the open dialog, and the MCP server passes it to Claude. So the wording can differ from Python's without breaking either. Status codes must still match. The tables below list the Go server's messages.

Any endpoint can also return `500` `internal server error`; the cause is logged, not returned. Endpoints with `{id}` return `400` `invalid ID` when the id isn't an integer. Python's `<int:id>` routes returned `404` for that; the frontend never sends such ids, so nothing depends on the difference.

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
| `POST /api/recurring` | `name` (required), `notes`, `schedule_type`, `schedule` | `201`, the created rule; instances are generated immediately, in the same transaction | `400` `invalid request body`; `400` `name is required`; `400` schedule validation message |
| `GET /api/recurring/{id}` | — | `200`, the rule | `404` `recurring task not found` |
| `PATCH /api/recurring/{id}` | Any of `name`, `notes`, `schedule_type`, `schedule` | `200`, the updated rule | `400` `invalid request body`; `400` `no updates provided`; `400` `name is required`; `400` schedule validation message; `404` `recurring task not found` |
| `DELETE /api/recurring/{id}` | — | `204`, even if the rule doesn't exist | — |

**Schedules.** `schedule_type` is one of `daily`, `weekly`, or `monthly`, and `schedule` is an object whose shape depends on it:

| Type | `schedule` | Validation |
|---|---|---|
| `daily` | `{"times": ["09:00", "17:30"]}` | Non-empty list of `HH:MM` times (stored as given, not sorted or deduplicated) |
| `weekly` | `{"days": [0, 2, 4], "time": "09:30"}` | Days are integers `0` (**Monday**) through `6` (Sunday); stored sorted and deduplicated |
| `monthly` | `{"days": [1, 15], "time": "08:00"}` | Days are integers `1` through `31`; stored sorted and deduplicated. A day that doesn't exist in a month (31 in April) is skipped that month. |

Validation messages, returned as `400` (from `schedule.CreateSchedule`):

| Message | When |
|---|---|
| `invalid schedule type` | `schedule_type` is missing or not one of the three types |
| `invalid time` | `daily` with no `times`, or `weekly`/`monthly` with no `time` |
| `missing day` | `weekly` or `monthly` with no `days` |
| `invalid weekday` | A weekly day outside `0`–`6` |
| `invalid day of month` | A monthly day outside `1`–`31` |

A time that isn't `HH:MM` (`"25:00"`, `"9am"`), or a field of the wrong JSON type (`"schedule": "daily"`, `"days": ["mon"]`), fails while decoding the body and returns `invalid request body`. Fields that don't belong to the type (`days` on a daily schedule) are ignored and not stored.

**`PATCH`** of a rule fills absent fields from the stored rule, then validates the merged result like a `POST`. In one transaction, it updates the rule, deletes the rule's tasks that are **not yet due**, clears `last_generated_date`, and runs generation from now. That recreates every remaining occurrence today under the new schedule, plus the upcoming instance (Q9). Tasks already due stay as history. The merge reads the rule before the transaction starts, so two concurrent `PATCH`es of the same rule can each merge onto a stale copy; acceptable for a single-user app.

**`DELETE`** removes the rule only. Its generated tasks remain, with `recurring_task_id` still pointing at the deleted rule (Q5).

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

-- Added by the Go server (Q6)
CREATE UNIQUE INDEX IF NOT EXISTS idx_tasks_recurring_due ON tasks(recurring_task_id, due_time);
```

The unique index makes a rule's instances unique by due time. One-time tasks have a `NULL` `recurring_task_id`, and SQLite treats `NULL`s as distinct, so the index doesn't constrain them. Generation inserts with `INSERT OR IGNORE` and **relies on this index for all deduplication**, not only under concurrency: the upcoming instance created ahead of time is inserted again when its day is generated. Removing the index causes duplicates even with a single writer.

An existing database can already contain duplicate instances, from Python's Q6 race, and `CREATE UNIQUE INDEX` would then fail and stop the server from starting. So `Open` first deletes duplicates, after the column migration and before creating the index. For each rule and due time, it keeps one copy, preferring a `complete` or `canceled` copy over an `in_progress` one, then a notified copy, then the lowest `id`. That way a copy the user already finished isn't brought back. The cleanup runs on every startup; once the index exists, it finds nothing to delete.

The database is opened with `_pragma=busy_timeout(5000)` and `_txlock=immediate`: transactions start with `BEGIN IMMEDIATE`, taking the write lock up front (see the decision log, 2026-12-08).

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

To compare a due time with the current time, the Go server parses it as RFC 3339 if it has a zone (`Z`), and otherwise as local time, then compares instants. Python converted `Z` values to local time first; the result is the same. Where times are compared as **strings** (sorting, here and in `app.js`; the SQL "not yet due" checks), mixing the two formats gives wrong answers (Q1). The SQL checks only touch recurring instances, which are always local, so they are safe today.

## 6. Background worker

Every 30 seconds (and once at startup), the worker:

1. **Generates recurring instances.** For each rule, in its own transaction, it re-reads the rule and creates an `in_progress` task at each scheduled time from the day after `last_generated_date` (or from now, for a new rule) through the end of today. Inserts use `INSERT OR IGNORE`, so occurrences that already exist are skipped (§5.1). It sets `last_generated_date` to today, then makes sure the rule has one **upcoming** instance: if none of its tasks is due after now, it creates one for the next occurrence, so the next one is visible in the task list ahead of time. A rule deleted during the pass is skipped.
2. **Sends notifications.** For each task with `status` `in_progress` and `notified` `0` that is due at or before now, it shows a macOS notification (title `Tabula`, message `"<name>" is due`, via `osascript`, 5-second timeout) and sets `notified` to `1`. On other platforms it logs the notification instead.
   - A task is marked notified **even if the notification fails**, as in Python. Otherwise a permanent failure (notifications disabled) would retry and log every 30 seconds.
   - Marking is a compare-and-set: `UPDATE ... WHERE id = ? AND due_time = ?`. If the user changes the due time while the notification is being sent, `PATCH` has already reset `notified` to `0`, and the stale mark matches no row, so the new due time still notifies. (Python marked by id only and could lose that reminder.)
   - A task whose `due_time` can't be parsed is logged and skipped; the rest of the batch continues.

An error in one step is logged and doesn't stop the loop. `POST /api/recurring` and `PATCH /api/recurring/{id}` run step 1 for their rule inside the request's transaction, so the response already reflects the generated instances.

**Implementation.** `Generator` (`generator.go`) runs in one goroutine: `Run(ctx, tick)` does a pass, then loops on a `select` over `ctx.Done()` and the tick channel. The tick channel, the clock (`now func() time.Time`), and the notifier (`notify func(ctx, title, message) error`) are injected, so tests drive passes with their own channel, a fake clock, and a recording notifier. `run` starts the worker after `net.Listen` succeeds and stops it with a `defer` (cancel, `WaitGroup.Wait`, stop the ticker), which runs after `Server.Shutdown` has finished in-flight requests and before the store is closed. There's no request channel: handlers generate inside their own transactions, and correctness under concurrency comes from per-rule transactions and the unique index, not from routing all generation through the worker.

## 7. Known quirks in the Python version

These are documented so the port can decide, case by case, whether to preserve or fix them. The default is **preserve** (for compatibility) until stage 3 is complete.

| # | Quirk | Plan |
|---|---|---|
| Q1 | **Mixed time formats.** UTC (`...Z`) and local times are stored side by side, but tasks are sorted, and compared with `now`, as **strings**. Across the two formats, string order isn't time order, so sorting and the "upcoming instance" check can be wrong. | Preserve at first. Later: normalize on write, with a one-time migration. |
| Q2 | **`notified` is an integer** in JSON. | Preserve (part of the API). |
| Q3 | **`DELETE` returns `204` for ids that don't exist.** | **Preserved.** The frontend only clears its selection and reloads the list after a successful delete, so a `404` would leave a task deleted elsewhere stuck on screen. |
| Q4 | **Bulk with non-integer ids** raises a server error (`500`). | **Fixed:** decoding `ids` as `[]int64` rejects them with `400` `invalid request body`. |
| Q5 | **Deleting a rule leaves `recurring_task_id` pointing at it.** The UI then gets `404` when it opens that rule. | **Preserved** for parity: the generated tasks stay as history. Revisit later with a schema change (clear `recurring_task_id` on delete, or a soft delete). |
| Q6 | **Duplicate recurring instances under concurrency.** Generation checks for an existing task, then inserts, without a transaction or unique constraint. `POST /api/recurring` and the worker can run it at the same time, and both can insert the same occurrence. | **Fixed:** a unique index on `(recurring_task_id, due_time)` with `INSERT OR IGNORE` replaces check-then-insert, and each rule generates in its own transaction. `TestGenerateAllConcurrent` (10 goroutines, `-race`) checks the exact count and no duplicates. |
| Q7 | **Daily times aren't sorted or deduplicated** when saved, unlike weekly and monthly days. | Preserve the stored form; generation already handles duplicates. |
| Q8 | **`POST /api/tasks` doesn't validate `due_time`.** An unparseable value is stored, and later breaks the notification check for that row. | **Fixed:** `POST` and `PATCH` reject it with `400` `invalid due_time format`. |
| Q9 | **Editing a rule drops the rest of today's occurrences.** `PATCH` deletes the rule's future tasks, then creates only the next one. `last_generated_date` is already today, so the worker never recreates the others: a daily 12:00 + 17:00 rule edited at 10:00 gets 12:00 but not 17:00. | **Fixed:** `PATCH` clears `last_generated_date` and runs full generation from now (§4.3). Known gap: if a `PATCH` arrives after downtime, before the worker's startup pass, the missed days aren't backfilled. Accepted, since the worker runs at startup. |

## 8. Architecture

```
tabula/
├── go.mod                 module github.com/larry8lo/tabula
├── cmd/
│   ├── tabula/            the server: flags, default db path, signals, wiring, server timeouts, shutdown (run), version logging
│   └── tabula-mcp/        stage 7: the MCP server (planned)
├── internal/
│   ├── server/            HTTP layer: routes, /api/tasks and /api/recurring handlers, validation, JSON helpers, middleware
│   ├── worker/            background worker (Generator) and notifiers (osascript on macOS, logging elsewhere)
│   ├── store/             database/sql access: schema init, tasks, recurring rules, generation, ParseDueTime
│   └── schedule/          schedule types, validation, occurrences and next occurrence (pure; clock passed in)
├── web/                   embed.go (package web: var FS embed.FS), static/, templates/index.html
├── start.sh, stop.sh      run bin/tabula in the background (§11)
├── tabula_mcp.py, mcp.sh  Python MCP server, in use until stage 7's cutover
```

Each package's exported surface is deliberately small:

| Package | Exports | Depends on |
|---|---|---|
| `web` | `FS` (the embedded `static/` and `templates/`) | — |
| `server` | `NewHandler(s, logger) http.Handler`: all routes, wrapped in panic recovery and request logging | `store`, `schedule`, `web` |
| `worker` | `NewGenerator(s, logger, now, notify)`, `Generator.Run`, `Notifier`, `DesktopNotifier(logger)` | `store` |
| `store` | the store API, plus `ParseDueTime` for the two stored due-time formats | `schedule` |
| `cmd/tabula` | — (wires the others: `store.Open`, `server.NewHandler`, `worker.NewGenerator`, `http.Server`) | `server`, `worker`, `store` |

`server` knows nothing about the worker, signals or listening; `run` in `cmd/tabula` owns the process lifecycle. `//go:embed` paths are relative to the file and can't use `..`, so the embed directive lives in `web/embed.go`, next to the assets. The handlers and worker first lived in package `main` at the root (decision log, 2026-12-09); they moved when stage 7 needed a second binary (2026-12-14).

- **Routing:** the standard library's `http.ServeMux` with Go 1.22 patterns, such as `"PATCH /api/tasks/{id}"` and `r.PathValue("id")`. No web framework.
- **Database:** `database/sql` with `modernc.org/sqlite`, a pure-Go driver. Avoiding cgo keeps builds and cross-compilation simple.
- **Embedding:** `main.go` sits at the repo root so `//go:embed static templates` can include the existing frontend; embedded paths can't reach outside the package directory.
- **Time:** functions that depend on the current time take it as a parameter (or a `now func() time.Time`), so tests can control it.
- **Configuration:** flags only: `-addr` (default `127.0.0.1:5050`) and `-db` (default `~/.tabula/tabula.db`). The environment fallbacks first planned weren't needed.
- **Build and run:** `go build -o bin/tabula ./cmd/tabula`, then `start.sh` runs `bin/tabula` in the background with a PID file and logs to `~/.tabula/tabula.log`; `stop.sh` sends `SIGTERM` (§11).

**Development setup.** Run the Go server on another port (`-addr 127.0.0.1:5051`) against a **copy** of the database (`-db ./dev.db`). Don't run the Python and Go servers on the same database at once: both workers would generate instances and send notifications. To test the MCP server against Go, set `TABULA_URL=http://127.0.0.1:5051` and `TABULA_AUTOSTART=0`.

## 9. Stages

| # | Stage | Builds | Go concepts | Done when | Status |
|---|---|---|---|---|---|
| 1 | Server skeleton | Serve `/` and `/static/` from embedded files; request logging; graceful shutdown | `net/http`, `http.Handler`, `ServeMux`, `//go:embed`, `log/slog`, `signal.NotifyContext`, `Server.Shutdown`, flags | The Go binary serves the UI (API calls fail for now), logs each request, and exits cleanly on Ctrl-C while a request is in flight | ✔️ |
| 2 | Data layer | `internal/store`: open and migrate the schema; task and rule CRUD | `database/sql`, connection pools, `Scan`, `NULL` handling, transactions, contexts on queries | Store tests pass against a temporary database, and the store can read an existing `tabula.db` | ✔️ |
| 3 | Task API | All `/api/tasks` endpoints | JSON encoding and decoding, struct tags, validation, partial updates (absent vs. `null`), `httptest` | Handler tests pass, and the existing web UI works against the Go server for one-time tasks | ✔️ |
| 4 | Schedules and recurring API | `internal/schedule` and the `/api/recurring` endpoints | Modeling a JSON union, `time` arithmetic, weekday conversion (Python's Monday = 0 vs. Go's Sunday = 0), injected clocks | Table-driven schedule tests pass, including month-end and week boundaries; recurring rules work in the UI | ✔️ |
| 5 | Background worker | `generator.go`, `notify.go`: generation and notifications | Goroutines, `time.Ticker`, `select`, `context` cancellation, `sync.WaitGroup`, `exec.CommandContext`, `go test -race` | Q6 is reproduced by a concurrent test and then fixed; the worker stops cleanly on shutdown | ✔️ |
| 6 | Operations | Replace `start.sh`/`stop.sh`; server timeouts; panic recovery | Middleware, `http.Server` timeouts, `http.MaxBytesReader` | The binary runs as the everyday Tabula; the MCP server works against it | ✔️ |
| 7 | MCP server in Go | Port `tabula_mcp.py` to `cmd/tabula-mcp` | Packages and exported APIs, stdio protocols, JSON-RPC, the official MCP Go SDK, an HTTP client | Claude can manage tasks through the Go MCP server | 🚧 |

Status key: 💡 not started · 🚧 in progress · ✔️ done

**Stage 5 note on Q6:** removing the unique index doesn't isolate Python's race, because the Go generator has no check-then-insert: without the index, even the serial `TestGenerateAll` produces duplicates. So `TestGenerateAllConcurrent` serves as a regression test for the index plus `BEGIN IMMEDIATE`, rather than a reproduction of the original race. Its first run did find a real bug: `SQLITE_BUSY` from concurrent deferred transactions (decision log, 2026-12-08).

## 10. Open questions

1. ~~How should a request that arrives during shutdown be handled, and how long should shutdown wait?~~ **Resolved 2026-12-12:** `Server.Shutdown` stops accepting new connections at once (a request arriving then is refused, and the frontend reloads on its next focus) and waits up to 5 seconds for in-flight requests. The server's read and write timeouts (10 seconds) bound how long any request can take, and SQLite handlers finish in milliseconds.
2. ~~Q6 fix: unique index, mutex, or both?~~ **Resolved 2026-12-08:** the index only (decision log).
3. Q1 fix: which single time format to store (UTC or local with offset), and how to migrate existing rows?
4. ~~SQLite and concurrent writers: WAL and busy timeout, or one writer connection?~~ **Resolved 2026-12-08:** `BEGIN IMMEDIATE` plus the busy timeout (decision log). WAL is still worth considering, so readers don't wait on a writer; it complements `BEGIN IMMEDIATE` rather than replacing it.

## 11. Operations

**Running.** `start.sh` and `stop.sh` stay as the entry points, because `tabula_mcp.py` autostarts the app by running `start.sh`, and changing the MCP server is a non-goal. `start.sh` refuses to start a second instance (PID file in `~/.tabula/tabula.pid`), exits with an error if `bin/tabula` hasn't been built, and starts the binary in its own process group with output appended to `~/.tabula/tabula.log`. `stop.sh` is unchanged from the Python version: it sends `SIGTERM` to the process group, waits up to 5 seconds, then sends `SIGKILL`. It doesn't build: when the MCP server autostarts Tabula, `go` may not be on the `PATH`, so building is an explicit step.

**Version.** The startup log line (`msg=listening`) includes `vcs.revision` and `vcs.modified`, read with `debug.ReadBuildInfo()` from the VCS information Go embeds in every build. It shows which commit is running, and whether the binary was built from uncommitted changes.

**Server timeouts.**

| Setting | Value | Why |
|---|---|---|
| `ReadHeaderTimeout` | 5 s | Drops connections that never finish sending headers |
| `ReadTimeout` | 10 s | Bounds reading the whole request (bodies are at most 1 MB) |
| `WriteTimeout` | 10 s | Bounds each handler plus writing its response; kept above the 5-second SQLite `busy_timeout`, so a handler waiting for the write lock isn't cut off |
| `IdleTimeout` | 60 s | Closes idle keep-alive connections |
| Shutdown | 5 s | `Server.Shutdown` waits this long for in-flight requests |

**Panic recovery.**
- **Requests:** `recoverPanics` middleware turns a handler panic into a logged `500 internal server error` with the stack trace. Without it, `net/http` recovers the panic itself but closes the connection, so the client sees a network error and the request is missing from the request log. It sits inside `logRequests` (`logRequests(recoverPanics(mux))`), so the failed request is still logged, with status `500`. `http.ErrAbortHandler` is re-panicked, as `net/http` expects.
- **Worker:** `net/http` only protects its own goroutines, so an unrecovered panic in the worker would crash the whole server. Each worker step (generation, notification) runs in `Generator.safely`, which recovers, logs the step and stack, and returns, so a panic in one step doesn't skip the other, and the next tick runs normally.

**Request bodies** are limited to 1 MB with `http.MaxBytesReader`; a larger body is rejected as `400 invalid request body`.

## 12. Decision log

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
| 2026-12-07 | Background worker: one goroutine (`Generator.Run`) with a `select` over context cancellation and an injected tick channel. Each pass generates, then notifies, at startup and on every tick. No request channel: handlers generate inside their own transactions, and concurrency safety comes from the database (per-rule transactions and the unique index), not from funneling work through one goroutine. |
| 2026-12-07 | Notifications: the notifier is an injected function (`osascriptNotify` on macOS, a logging function elsewhere). The task is marked notified even if the notification fails, matching Python. Marking is a compare-and-set on `due_time`, so a due time changed mid-notification still notifies. |
| 2026-12-08 | **Q6 fixed with a unique index only**, no mutex: `(recurring_task_id, due_time)` with `INSERT OR IGNORE` replaces check-then-insert. The index protects against every writer, including the Python server, and all deduplication depends on it (§5.1). New rules generate from the creation time, not from midnight, so they don't create instances already in the past. |
| 2026-12-08 | **Write transactions use `BEGIN IMMEDIATE`** (DSN `_txlock=immediate`). A deferred transaction that reads and then writes fails immediately with `SQLITE_BUSY` when another transaction holds a read lock, because waiting would deadlock; `busy_timeout` never applies. `BEGIN IMMEDIATE` takes the write lock first, so the second writer waits under the busy timeout instead. Found by `TestGenerateAllConcurrent`. |
| 2026-12-09 | **Q9 fixed:** `PATCH` of a rule clears `last_generated_date` and regenerates from now, so all of today's remaining occurrences under the new schedule are recreated. Not backfilling missed days in that path is accepted. |
| 2026-12-09 | Schedules are modeled as `schedule.Schedule{Type, Details}`, where `Details` holds the union of the three shapes (`times`, `days`, `time`) with `omitempty`. `RecurringTask.MarshalJSON` splits it back into the API's separate `schedule_type` and `schedule` fields. `Clock` implements `encoding.TextMarshaler`/`TextUnmarshaler`, so `HH:MM` strings are validated while decoding. |
| 2026-12-09 | Stage 5 complete. Handlers and worker stay in package `main` instead of `internal/api` and `internal/worker` (§8). |
| 2026-12-10 | `Open` removes duplicate recurring instances left by the Python version before creating the unique index, keeping the copy the user acted on (§5.1). |
| 2026-12-10 | Stage 4 complete: `PATCH /api/recurring/{id}` validation errors return `400` with specific messages, and `500`s are logged and return `internal server error`. Verified in the web UI against the live database. |
| 2026-12-11 | Panic recovery at both boundaries: middleware for requests, and a per-step `recover` in the worker, since `net/http` doesn't protect goroutines it didn't start (§11). Tested by injecting a panicking handler and a notifier that panics once. |
| 2026-12-11 | Server timeouts: 5 s for headers, 10 s to read and to write, 60 s idle, and 5 s for shutdown (§11). This resolves open question 1. |
| 2026-12-12 | `start.sh` runs a prebuilt `bin/tabula` and doesn't build it, because the MCP autostart environment may not have `go`. `start.sh`/`stop.sh` stay as entry points for `tabula_mcp.py`. A launchd agent (start at login, restart on crash) is a possible follow-up. |
| 2026-12-12 | **Stage 6 complete; cutover.** The Go server runs as the everyday Tabula on `127.0.0.1:5050` against the real `~/.tabula/tabula.db`, and the Python MCP server works against it, including autostart through `start.sh`. `app.py` was then removed; it remains in the git history (`d0dec3a`). |
| 2026-12-13 | **Stage 7 plan.** First a hand-rolled spike of MCP over stdio (newline-delimited JSON-RPC 2.0: `initialize`, `tools/list`, one tool) to learn the protocol; then the full server on the official Go SDK (`github.com/modelcontextprotocol/go-sdk`), so 14 tools don't mean hand-written JSON schemas. It stays a thin client over the REST API, like the Python version: talking to `internal/store` directly would bypass validation, and the server process should stay the only owner of the worker and notifications. |
| 2026-12-14 | **Restructured into `cmd/` and `internal/` packages** (no behavior change), because stage 7 adds a second binary and a directory holds only one `main` package (§8). Files were moved with their history (git records them as renames). Crossing package boundaries required a few exports (`NewHandler`, `NewGenerator`, `Notifier`, `DesktopNotifier`, `ParseDueTime`); everything else stays unexported. The build is now `go build -o bin/tabula ./cmd/tabula`. `TestStaticFiles` checks that `/` and `/static/app.js` are served, since a wrong path inside a handler compiles but only fails at request time. |
