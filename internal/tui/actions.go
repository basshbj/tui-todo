package tui

import (
	"encoding/csv"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/basshbj/tui-todo/internal/storage"
	"github.com/basshbj/tui-todo/internal/task"
)

func (m *model) edit(t task.Task) tea.Cmd {
	label, result := "New task", "Task created"
	if t.ID != "" {
		label, result = "Edit "+t.ID, "Task updated"
	}
	return m.editor(label, result, t)
}

func (m *model) editor(title, result string, t task.Task) tea.Cmd {
	return m.form(title, "Dates: YYYY-MM-DD, today, tomorrow, next Monday, or blank.", true, []field{
		input("Title *", t.Title, "What needs doing?"),
		choice("Category", t.Category, task.Categories...),
		input("Account", task.Value(t.Account), "Optional", choices(m.repo.Tasks(), "account")...),
		choice("Status", t.Status, task.Statuses...),
		choice("Priority", t.Priority, task.Priorities...),
		input("Due (deadline)", task.Value(t.Due), "None"),
		input("Scheduled (work date)", task.Value(t.Scheduled), "None"),
		input("Follow-up", task.Value(t.FollowUp), "None"),
		input("Tags (CSV)", csvText(t.Tags), "Separate with commas"),
		multiline("Notes", t.Notes),
		multiline("Sources (one path per line)", strings.Join(t.Sources, "\n")),
	}, func(m *model, fields []field) tea.Cmd {
		next := t.Clone()
		next.Category, next.Status, next.Priority = fields[1].value(), fields[3].value(), fields[4].value()
		if fields[0].changed() {
			next.Title = strings.TrimSpace(fields[0].value())
		}
		if fields[2].changed() {
			next.Account = task.Optional(strings.TrimSpace(fields[2].value()))
		}
		for i, date := range []**string{&next.Due, &next.Scheduled, &next.FollowUp} {
			f := fields[5+i]
			if !f.changed() {
				continue
			}
			parsed, err := task.DateInput(f.value(), m.today)
			if err != nil {
				m.notice(f.label, err)
				return nil
			}
			*date = parsed
		}
		if fields[8].changed() {
			tags, err := parseCSV(fields[8].value())
			if err != nil {
				m.notice("Invalid tag list", err)
				return nil
			}
			next.Tags = tags
		}
		if fields[9].changed() {
			next.Notes = fields[9].value()
		}
		if fields[10].changed() {
			next.Sources = []string{}
			for line := range strings.SplitSeq(fields[10].value(), "\n") {
				if value := strings.TrimSpace(line); value != "" {
					next.Sources = append(next.Sources, value)
				}
			}
		}
		if m.save(next, result) {
			m.dialog = nil
		}
		return nil
	})
}

func (m *model) prioritize(t task.Task) tea.Cmd {
	return m.menu("Priority · "+t.ID, "", true, pick("", t.Priority, task.Priorities, func(m *model, value string) tea.Cmd {
		t.Priority = value
		m.save(t, "Priority updated")
		return nil
	}))
}

func (m *model) status(t task.Task) tea.Cmd {
	return m.menu("Status · "+t.ID, "A completed or abandoned task can reopen to any valid status.", true, pick("", t.Status, task.Statuses, func(m *model, value string) tea.Cmd {
		t.Status = value
		if value != "scheduled" && value != "waiting" {
			m.save(t, "Status updated")
			return nil
		}
		label, current := "Scheduled date (required)", t.Scheduled
		if value == "waiting" {
			label, current = "Follow-up date (optional)", t.FollowUp
		}
		return m.form("Status: "+value, "Dates: YYYY-MM-DD, today, tomorrow, next Monday, or blank.", true,
			[]field{input(label, task.Value(current), "YYYY-MM-DD")}, func(m *model, fields []field) tea.Cmd {
				date, err := task.DateInput(fields[0].value(), m.today)
				if err != nil {
					m.notice("Invalid date", err)
					return nil
				}
				next := t.Clone()
				if value == "scheduled" {
					if date == nil {
						m.notice("Invalid date", errors.New("scheduled status requires a date"))
						return nil
					}
					next.Scheduled = date
				} else {
					next.FollowUp = date
				}
				if m.save(next, "Status updated") {
					m.dialog = nil
				}
				return nil
			})
	}))
}

func (m *model) schedule(t task.Task) tea.Cmd {
	apply := func(m *model, value string) bool {
		date, err := task.DateInput(value, m.today)
		if err != nil {
			m.notice("Invalid date", err)
			return false
		}
		next := t.Clone()
		next.Schedule(date)
		return m.save(next, "Schedule updated")
	}
	return m.menu("Schedule · "+t.ID, "Scheduling does not change the deadline.", true, []menuItem{
		{"Today", func(m *model) tea.Cmd { apply(m, "today"); return nil }},
		{"Tomorrow", func(m *model) tea.Cmd { apply(m, "tomorrow"); return nil }},
		{"Next Monday", func(m *model) tea.Cmd { apply(m, "next monday"); return nil }},
		{"Custom date", func(m *model) tea.Cmd {
			return m.form("Schedule · "+t.ID, "Dates: YYYY-MM-DD, today, tomorrow, or next Monday.", true,
				[]field{input("Work date", task.Value(t.Scheduled), "YYYY-MM-DD")}, func(m *model, fields []field) tea.Cmd {
					if apply(m, fields[0].value()) {
						m.dialog = nil
					}
					return nil
				})
		}},
		{"Clear scheduled date", func(m *model) tea.Cmd { apply(m, ""); return nil }},
	})
}

func (m *model) tags(t task.Task) tea.Cmd {
	known := choices(m.repo.Tasks(), "tag")
	items := []menuItem{{"Add or create tag", func(m *model) tea.Cmd {
		return m.form("Add a tag", "Right accepts an autocomplete suggestion.", true,
			[]field{input("Tag", "", "Existing or new tag", known...)}, func(m *model, fields []field) tea.Cmd {
				value := strings.TrimSpace(fields[0].value())
				if value == "" || slices.Contains(t.Tags, value) {
					m.notice("Tag not added", errors.New("enter a non-empty tag that is not already assigned"))
					return nil
				}
				next := t.Clone()
				next.Tags = append(next.Tags, value)
				if m.save(next, "Tag added") {
					return m.tags(next)
				}
				return nil
			})
	}}}
	for _, tag := range t.Tags {
		items = append(items, menuItem{"Remove #" + tag, func(m *model) tea.Cmd {
			next := t.Clone()
			next.Tags = slices.DeleteFunc(next.Tags, func(value string) bool { return value == tag })
			if m.save(next, "Tag removed") {
				return m.tags(next)
			}
			return nil
		}})
	}
	return m.menu("Manage tags · "+t.ID, "", true, items)
}

func (m *model) subtasks(t task.Task) tea.Cmd {
	menu := []menuItem{{"Add subtask", func(m *model) tea.Cmd { return m.editSubtask(t, -1) }}}
	for index, s := range t.Subtasks {
		mark := "[ ] "
		if s.Completed {
			mark = "[x] "
		}
		menu = append(menu, menuItem{mark + s.Title, func(m *model) tea.Cmd {
			return m.subtaskActions(t, index)
		}})
	}
	return m.menu("Subtasks · "+t.ID, "Subtasks do not affect the parent task's status.", true, menu)
}

func (m *model) subtaskActions(t task.Task, i int) tea.Cmd {
	label := "Complete"
	if t.Subtasks[i].Completed {
		label = "Reopen"
	}
	return m.menu("Subtask · "+t.Subtasks[i].Title, "", true, []menuItem{
		{label, func(m *model) tea.Cmd {
			next := t.Clone()
			next.Subtasks[i].Completed = !next.Subtasks[i].Completed
			if m.save(next, "Subtask updated") {
				return m.subtasks(next)
			}
			return nil
		}},
		{"Edit title", func(m *model) tea.Cmd { return m.editSubtask(t, i) }},
		{"Remove subtask", func(m *model) tea.Cmd {
			m.subtaskActions(t, i)
			return m.confirm("Remove this subtask?", t.Subtasks[i].Title, func(m *model) tea.Cmd {
				next := t.Clone()
				next.Subtasks = slices.Delete(next.Subtasks, i, i+1)
				if m.save(next, "Subtask removed") {
					return m.subtasks(next)
				}
				return nil
			})
		}},
	})
}

func (m *model) editSubtask(t task.Task, i int) tea.Cmd {
	label, value := "Add subtask", ""
	if i >= 0 {
		label, value = "Edit subtask", t.Subtasks[i].Title
	}
	return m.form(label, "", true, []field{input("Title *", value, "What needs doing?")}, func(m *model, fields []field) tea.Cmd {
		next := t.Clone()
		title := strings.TrimSpace(fields[0].value())
		if i < 0 {
			next.Subtasks = append(next.Subtasks, task.Subtask{Title: title})
		} else if fields[0].changed() {
			next.Subtasks[i].Title = title
		}
		if m.save(next, "Subtask saved") {
			return m.subtasks(next)
		}
		return nil
	})
}

func (m *model) sources(t task.Task) tea.Cmd {
	items := make([]menuItem, 0, len(t.Sources)+1)
	for _, source := range t.Sources {
		items = append(items, menuItem{"Open: " + source, func(m *model) tea.Cmd {
			path := m.repo.Path()
			return func() tea.Msg { return editorResult{storage.OpenSource(path, source)} }
		}})
	}
	items = append(items, menuItem{"Edit sources", func(m *model) tea.Cmd { return m.edit(t) }})
	hint := "Open a local source in VS Code."
	if len(t.Sources) == 0 {
		hint = "No source paths yet. Add paths relative to the repository."
	}
	return m.menu("Sources · "+t.ID, hint, true, items)
}

func (m *model) groupDialog() tea.Cmd {
	fields := []field{
		choice("Group by", m.group.Field, task.GroupFields...),
		input("Tag order (CSV, first match wins)", csvText(m.group.Tags), "example: workshop,foundry", choices(m.repo.Tasks(), "tag")...),
		choice("Nest accounts under Customer", yesNo(m.group.NestedAccounts), "no", "yes"),
	}
	return m.form("Group tasks", "Tag groups and nested accounts only apply to their grouping mode.", false, fields,
		func(m *model, fields []field) tea.Cmd {
			tags, err := parseCSV(fields[1].value())
			if err != nil {
				m.notice("Invalid tag order", err)
				return nil
			}
			m.group = task.Grouping{Field: fields[0].value(), Tags: tags, NestedAccounts: fields[2].value() == "yes"}
			m.collapsed = make(map[string]bool)
			m.refreshCurrent()
			m.dialog = nil
			return nil
		})
}

func (m *model) sortDialog() tea.Cmd {
	direction := "ascending"
	if m.sort.Desc {
		direction = "descending"
	}
	return m.form("Sort tasks", "Default: priority, earliest deadline, then task ID.", false, []field{
		choice("Sort by", m.sort.Field, task.SortFields...),
		choice("Direction", direction, "ascending", "descending"),
	}, func(m *model, fields []field) tea.Cmd {
		m.sort = task.Sort{Field: fields[0].value(), Desc: fields[1].value() == "descending"}
		m.refreshCurrent()
		m.dialog = nil
		return nil
	})
}

func (m *model) filterDialog() tea.Cmd {
	f, tasks := m.filter, m.repo.Tasks()
	fields := []field{
		input("Statuses", csvText(f.Statuses), strings.Join(task.Statuses, ", "), task.Statuses...),
		input("Priorities", csvText(f.Priorities), strings.Join(task.Priorities, ", "), task.Priorities...),
		input("Categories", csvText(f.Categories), strings.Join(task.Categories, ", "), task.Categories...),
		input("Accounts", csvText(f.Accounts), "Any", choices(tasks, "account")...),
		input("Tags", csvText(f.Tags), "Any", choices(tasks, "tag")...),
		choice("Date field", f.DateField, task.DateFields...),
		choice("Date condition", f.DateCondition, task.DateConditions...),
		choice("Include completed where applicable", yesNo(f.IncludeDone), "no", "yes"),
		choice("Include abandoned where applicable", yesNo(f.IncludeAbandoned), "no", "yes"),
	}
	return m.form("Filter tasks", "Comma-separated values: OR within a field, AND across fields. Blank means any.", false, fields,
		func(m *model, fields []field) tea.Cmd {
			var next task.Filter
			for i, dest := range []*[]string{&next.Statuses, &next.Priorities, &next.Categories, &next.Accounts, &next.Tags} {
				values, err := parseCSV(fields[i].value())
				if err == nil && i < 3 {
					allowed := [][]string{task.Statuses, task.Priorities, task.Categories}[i]
					for _, value := range values {
						if !slices.Contains(allowed, value) {
							err = fmt.Errorf("unsupported value %q (choose %s)", value, strings.Join(allowed, ", "))
							break
						}
					}
				}
				if err != nil {
					m.notice("Invalid "+fields[i].label, err)
					return nil
				}
				*dest = values
			}
			next.DateField, next.DateCondition, next.IncludeDone = fields[5].value(), fields[6].value(), fields[7].value() == "yes"
			next.IncludeAbandoned = fields[8].value() == "yes"
			m.filter = next
			m.refreshCurrent()
			m.dialog = nil
			return nil
		})
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func csvText(values []string) string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write(values) // strings.Builder writes never fail.
	w.Flush()
	return strings.TrimSuffix(b.String(), "\n")
}

func parseCSV(value string) ([]string, error) {
	result := []string{}
	if strings.TrimSpace(value) == "" {
		return result, nil
	}
	reader := csv.NewReader(strings.NewReader(value))
	reader.TrimLeadingSpace = true
	values, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(values) != 1 {
		return nil, errors.New("expected a single comma-separated line")
	}
	for _, v := range values[0] {
		if v = strings.TrimSpace(v); v != "" && !slices.Contains(result, v) {
			result = append(result, v)
		}
	}
	return result, nil
}

func (m *model) search() tea.Cmd {
	before := m.query
	entry := input("Search", before, "ID, title, account, category, tags or notes")
	m.dialog = &dialog{
		title: "Search tasks", hint: "Results update behind this prompt. Enter keeps search; Esc restores it.",
		input: &entry,
		live:  func(m *model, q string) { m.query = q; m.refreshCurrent() },
		cancel: func(m *model) tea.Cmd {
			m.query = before
			m.refreshCurrent()
			return nil
		},
	}
	m.resizeDialog()
	return entry.focus()
}

func (m *model) palette() tea.Cmd {
	entry := input("Command", "", "Find a command…")
	cmd := func(label, key string) menuItem {
		return menuItem{label, func(m *model) tea.Cmd { return m.key(key) }}
	}
	items := []menuItem{
		cmd("Create task", "n"), cmd("Quick add", "a"), cmd("Edit task", "e"),
		cmd("Change grouping", "g"), cmd("Change sorting", "o"), cmd("Filter tasks", "f"),
		{"Clear filters", func(m *model) tea.Cmd { m.clearFilters(); return nil }},
		{"Clear search", func(m *model) tea.Cmd { m.query = ""; m.refreshCurrent(); return nil }},
		cmd("Reload tasks", "r"), cmd("Toggle details panel", "v"), cmd("Show help", "?"), cmd("Quit", "q"),
	}
	for _, view := range smartViews {
		items = append(items, menuItem{"Go to " + view.label, func(m *model) tea.Cmd {
			m.sections["views"] = false
			m.selectView(view)
			return nil
		}})
	}
	m.dialog = &dialog{title: "Command palette", menu: items, input: &entry}
	m.resizeDialog()
	return entry.focus()
}
