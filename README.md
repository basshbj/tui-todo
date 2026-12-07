# Taskflow

Taskflow is a keyboard-first terminal task manager for a local `tasks.yaml`
shared with GitHub Copilot CLI. The YAML file is the source of truth. Taskflow
doesn't use a database, network service, or AI to select tasks.

## Build and run

Install **Go 1.26 or later**. Use a terminal and font with Japanese glyph
coverage for the Japanese sample tasks.

Windows (PowerShell), from the project root:

```powershell
$bin = Join-Path $env:USERPROFILE '.local\bin'
New-Item -ItemType Directory -Force -Path $bin | Out-Null
go build -o (Join-Path $bin 'taskflow.exe') .\cmd\taskflow
```

To run `taskflow` from any directory, open **Edit environment variables for
your account** and add `%USERPROFILE%\.local\bin` to your user **Path**.
Open a new terminal and run `taskflow --help` to verify. From the project
root, try the demo with `taskflow --file .\examples\tasks.yaml`.

macOS or Linux:

```sh
go build -o taskflow ./cmd/taskflow
./taskflow --file ./examples/tasks.yaml
```

Open **All tasks** to see the full unfinished demo list regardless of date.
The fictional sample dates are fixed around November 26, 2026. Use a separate
copy of the example directory if you want to try editing without changing
the checked-in demo or breaking its relative source links.

Run `taskflow` to open `tasks.yaml` in the current directory, or pass
`--file` with the path to your existing repository. A missing or invalid
repository is never automatically created or repaired. Use
`taskflow init --file path/to/tasks.yaml` to create a new repository in an
existing directory, or `taskflow validate --file path/to/tasks.yaml` to
check an existing one.

Optional config: `%APPDATA%\taskflow\config.yaml` on Windows,
`~/Library/Application Support/taskflow/config.yaml` on macOS, or
`$XDG_CONFIG_HOME/taskflow/config.yaml` (default `~/.config/taskflow/config.yaml`)
on Linux. Use `--config` to specify a different file. Relative paths in
config are relative to that file; `--file` overrides it and is relative to
your working directory. Use `--ascii` (or `--ascii=false`) to override the
configured indicator style.

```yaml
file: ../my-notes/tasks.yaml
ui:
  ascii: false
  hide_details: false
  group_by: category
  sort_by: default
```

## Using the TUI

| Keys | Action |
| --- | --- |
| `↑`/`↓` or `k`/`j` | Move the selection or scroll details |
| `←`/`→` or `h`/`l`, `Tab`/`Shift+Tab` | Change panel focus |
| `Enter`, `z` | Select/open; collapse the focused section or group |
| `n`, `a`, `e` | New task, quick add, edit |
| `Space`, `p`, `s`, `m` | Complete/reopen, priority, schedule, status |
| `t`, `b`, `x` | Tags, subtasks, sources |
| `g`, `o`, `f`, `F`, `/` | Group, sort, filter, clear filters, live search |
| `v`, `r`, `u` | Toggle details, reload, undo |
| `Ctrl+P`, `?`, `q` | Command palette, help, quit |

Wide terminals show three panels, medium terminals show navigation and either
the task list or details, and narrow terminals show the focused panel. In
forms, `Tab` changes fields, `←`/`→` changes a choice, `Ctrl+S` applies, and
`Esc` cancels. `Enter` inserts a newline in multiline fields. `Ctrl+Q` or
`Ctrl+R` prompts before discarding a dirty editor.

**Smart views:** Today shows unfinished tasks due, scheduled, or followed up
today or earlier. Overdue checks deadlines only. Upcoming looks at all three
date fields for tomorrow through seven days from today, inclusive. Next
excludes tasks explicitly scheduled in the future. Inbox, Waiting, and
Someday match their status. All tasks excludes completed and abandoned records
by default; Completed shows only `done`, and Abandoned shows only `abandon`.
Abandoned tasks are tasks you won't do, not completed work, and never appear
in active smart views. Dates are evaluated in the machine's local time.

**Organize:** Group by category, account, selected tags, priority, status, or
due date. Tag grouping uses the first matching tag in the CSV order you
provide, with no duplicates. Category grouping can nest customer accounts.
Sort independently; the default is priority, earliest deadline (null last),
then numeric ID. Search is case-insensitive across ID, title, account,
category, tags, and notes within the current view. Filters use OR within a
field and AND across fields. Include completed tasks in All, category,
account, or tag views as needed; a separate filter includes abandoned tasks.

**Edit:** New tasks only require a title; `e` edits task fields, multiline
notes, and source references, and `b` edits or checks off subtasks without
changing the parent status. `t` autocompletes existing tags (Right accepts a
suggestion). `s` changes the work date, not the deadline, and keeps waiting
tasks waiting. `m` can choose `abandon` to keep a task you won't do without
marking it completed. `Space` reopens completed or abandoned tasks to Next;
`m` can choose another status.

Quick add example: `Draft workshop slides #"demo notes" @"Juniper Lab" !1 due:tomorrow schedule:today`.
Use `!1`, `!2`, `!3` for priority, `#` for tags, and `@` for accounts. Only
`due:`, `schedule:`, and `followup:` parse dates. Unrecognized words stay in
the title. Taskflow shows a review form before writing anything. There is no
free-form natural-language date parser.

## CLI queries

```text
taskflow list --status next --account "Juniper Lab" --tag workshop
taskflow list --status abandon
taskflow list --include-abandoned
taskflow list --format json
taskflow today --format markdown
taskflow overdue
taskflow waiting
taskflow show T-0001 --format json
taskflow done T-0001
```

All commands accept `--file`. JSON lists are arrays, including `[]` when
nothing matches. The TUI owns the reload action; there is no standalone
reload command.
`list --status abandon` shows only abandoned tasks. `--include-abandoned`
includes them alongside active tasks; `--include-completed` remains separate.

## YAML and data safety

Use a single YAML document with `version: 1` and `tasks: []` or a sequence
of task records. Each record has a unique `T-0001`-style `id`, a nonempty
`title`, and a supported `category`, `status`, and `priority`:

- Categories: `customer`, `internal`, `security`, `learning`, `personal`, `other`
- Statuses: `inbox`, `next`, `scheduled`, `waiting`, `someday`, `abandon`, `done`
- Priorities: `high`, `medium`, `low`, `none`
- Optional properties: nullable `account`, `due`, `scheduled`, `follow_up`;
  string lists `tags` and `sources`; `notes` (use `|` for multiline text);
  `subtasks` as a list of `{title, completed}` records. Quote non-null dates
  as `"YYYY-MM-DD"`.

Taskflow rejects incompatible YAML (including unknown fields, aliases, and
merge keys) rather than discarding data. It updates the affected task fields
in place in the parsed document and does not reorder other tasks; the YAML
encoder can normalize whitespace. Tasks can't be deleted, and new IDs are
assigned above the largest ID, including completed tasks.

Mutations save immediately. Taskflow checks a content fingerprint before
saving and again before replacement, validates the generated YAML, stages
it in the same directory, and replaces the file using the OS's rename
facilities. `tasks.yaml.bak` is one exact pre-save backup, not another working
repository. A sibling `.lock` coordinates Taskflow writers; if a crash
leaves it behind, remove it **only after checking that no writer is active**.
A non-cooperating writer can still race the final check and rename; avoid
simultaneous writes to the underlying file.

External edits are detected by polling and reloaded if no editor is open.
With a draft open, cancel it or use `Ctrl+R`; Taskflow refuses stale saves and
undo. Undo is one mutation deep and lasts only in the current session.
Undoing creation moves the task to Completed so its ID isn't reused.

Sources open only when requested, using VS Code (`code` on `PATH`), and must
resolve to existing regular files inside the repository directory. Notes and
source contents are never interpreted as commands. Other V1 limits include
no permanent deletion, no automatic merge, and no cloud sync.

## Development

`cmd/taskflow` is the entry point. `internal/task` handles the model and
queries; `internal/storage` handles YAML and safe replacement;
`internal/tui`, `internal/cli`, and `internal/config` handle interaction and
settings.

```sh
go fmt ./...
go vet ./...
go test ./...
go build ./cmd/taskflow
```