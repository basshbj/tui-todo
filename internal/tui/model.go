package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/basshbj/tui-todo/internal/storage"
	"github.com/basshbj/tui-todo/internal/task"
)

type Options struct {
	ASCII, HideDetails bool
	GroupBy, SortBy    string
}

type navRow struct {
	key, label string
	view       task.View
	header     bool
	count      int
}

type listRow struct {
	id, group, label string
	level, count     int
	header           bool
	task             task.Task
}

type model struct {
	repo                  *storage.Repository
	now                   func() time.Time
	today                 time.Time
	options               Options
	width, height         int
	focus                 int
	hideDetails           bool
	nav                   []navRow
	navIndex, navTop      int
	selectedView          task.View
	selectedLabel         string
	rows                  []listRow
	rowIndex, rowTop      int
	detailTop, matchCount int
	sections, collapsed   map[string]bool
	group                 task.Grouping
	sort                  task.Sort
	filter                task.Filter
	query                 string
	dialog                *dialog
	message               string
	failure, external     bool
}

type tickMsg time.Time
type editorResult struct{ err error }

func tick() tea.Cmd {
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func New(repo *storage.Repository, options Options) tea.Model {
	return newModel(repo, options, time.Now)
}

func newModel(repo *storage.Repository, opts Options, now func() time.Time) *model {
	m := &model{repo: repo, options: opts, now: now, today: now(),
		width: 100, height: 30, focus: 1, hideDetails: opts.HideDetails,
		selectedView: task.View{Kind: "today"}, selectedLabel: "Today",
		sections: make(map[string]bool), collapsed: make(map[string]bool),
		group: task.Grouping{Field: opts.GroupBy}, sort: task.Sort{Field: opts.SortBy}}
	m.refresh("", "today")
	return m
}

func (m *model) Init() tea.Cmd { return tick() }

var smartViews = []navRow{
	{key: "today", label: "Today", view: task.View{Kind: "today"}},
	{key: "overdue", label: "Overdue", view: task.View{Kind: "overdue"}},
	{key: "inbox", label: "Inbox", view: task.View{Kind: "inbox"}},
	{key: "next", label: "Next", view: task.View{Kind: "next"}},
	{key: "upcoming", label: "Upcoming", view: task.View{Kind: "upcoming"}},
	{key: "waiting", label: "Waiting", view: task.View{Kind: "waiting"}},
	{key: "someday", label: "Someday", view: task.View{Kind: "someday"}},
	{key: "all", label: "All tasks", view: task.View{Kind: "all"}},
	{key: "abandon", label: "Abandoned", view: task.View{Kind: "abandon"}},
	{key: "done", label: "Completed", view: task.View{Kind: "done"}},
}

func (m *model) refresh(id, navKey string) {
	tasks := m.repo.Tasks()
	filter := task.Filter{IncludeDone: m.filter.IncludeDone, IncludeAbandoned: m.filter.IncludeAbandoned}
	counts := map[task.View]int{}
	for _, t := range tasks {
		for _, row := range smartViews {
			if task.Matches(t, row.view, filter, "", m.today) {
				counts[row.view]++
			}
		}
		if !task.Matches(t, task.View{Kind: "all"}, filter, "", m.today) {
			continue
		}
		counts[task.View{Kind: "category", Value: t.Category}]++
		if t.Account != nil {
			counts[task.View{Kind: "account", Value: *t.Account}]++
		}
		for i, tag := range t.Tags {
			if !slices.Contains(t.Tags[:i], tag) {
				counts[task.View{Kind: "tag", Value: tag}]++
			}
		}
	}
	m.nav = m.nav[:0]
	section := func(key, label string, rows []navRow) {
		m.nav = append(m.nav, navRow{key: key, label: label, count: len(rows), header: true})
		if !m.sections[key] {
			for _, row := range rows {
				row.count = counts[row.view]
				m.nav = append(m.nav, row)
			}
		}
	}
	section("views", "Views", smartViews)
	for _, spec := range []struct{ kind, label string }{{"category", "Categories"}, {"account", "Accounts"}, {"tag", "Tags"}} {
		var rows []navRow
		for _, value := range choices(tasks, spec.kind) {
			label := value
			if spec.kind == "tag" {
				label = "#" + label
			}
			rows = append(rows, navRow{key: spec.kind + ":" + value, label: label, view: task.View{Kind: spec.kind, Value: value}})
		}
		section(spec.kind, spec.label, rows)
	}
	if i := slices.IndexFunc(m.nav, func(r navRow) bool { return r.key == navKey }); i >= 0 {
		m.navIndex = i
	} else {
		m.navIndex = clamp(m.navIndex, len(m.nav))
	}
	old := m.currentRow()
	wasEmpty := len(m.rows) == 0
	if id == "" {
		id = old.id
	}
	result := task.Query(tasks, m.selectedView, m.filter, m.query, m.sort, m.today)
	m.matchCount, m.rows = len(result), nil
	var addGroups func([]task.Group, int)
	addGroups = func(groups []task.Group, level int) {
		for _, group := range groups {
			if group.Key != "" {
				m.rows = append(m.rows, listRow{group: group.Key, label: group.Label, level: level, count: len(group.Tasks), header: true})
			}
			if !m.collapsed[group.Key] {
				if len(group.Children) > 0 {
					addGroups(group.Children, level+1)
				} else {
					for _, t := range group.Tasks {
						m.rows = append(m.rows, listRow{id: t.ID, group: group.Key, level: level, task: t})
					}
				}
			}
		}
	}
	addGroups(task.GroupTasks(result, m.group, m.today), 0)
	if i := slices.IndexFunc(m.rows, func(r listRow) bool {
		return (id != "" && r.id == id) || (id == "" && old.header && r.header && r.group == old.group)
	}); i >= 0 {
		m.rowIndex = i
	} else if wasEmpty {
		m.rowIndex = max(0, slices.IndexFunc(m.rows, func(r listRow) bool { return !r.header }))
	} else {
		m.rowIndex = clamp(m.rowIndex, len(m.rows))
		if id != "" && m.currentRow().header {
			for i := range m.rows {
				if j := m.rowIndex + i; j < len(m.rows) && !m.rows[j].header {
					m.rowIndex = j
					break
				}
				if j := m.rowIndex - i; j >= 0 && !m.rows[j].header {
					m.rowIndex = j
					break
				}
			}
		}
	}
	if old.id != m.currentRow().id {
		m.detailTop = 0
	}
	m.keepVisible()
}

func choices(tasks []task.Task, kind string) []string {
	seen := make(map[string]bool)
	for _, t := range tasks {
		switch kind {
		case "category":
			seen[t.Category] = true
		case "account":
			if t.Account != nil && *t.Account != "" {
				seen[*t.Account] = true
			}
		case "tag":
			for _, tag := range t.Tags {
				if tag != "" {
					seen[tag] = true
				}
			}
		}
	}
	result := make([]string, 0, len(seen))
	for value := range seen {
		result = append(result, value)
	}
	slices.Sort(result)
	return result
}

func clamp(index, count int) int { return max(0, min(index, count-1)) }

func (m *model) currentRow() listRow {
	if len(m.rows) == 0 {
		return listRow{}
	}
	return m.rows[m.rowIndex]
}

func (m *model) refreshCurrent() { m.refresh("", m.nav[m.navIndex].key) }

func (m *model) selectView(row navRow) {
	m.selectedView, m.selectedLabel = row.view, row.label
	m.rowIndex, m.rowTop, m.detailTop, m.focus = 0, 0, 0, 1
	m.rows = nil
	m.refresh("", row.key)
}

func (m *model) notice(message string, err error) {
	m.failure = err != nil
	m.message = message
	if err != nil {
		m.message = message + ": " + err.Error()
		if errors.Is(err, storage.ErrConflict) {
			m.external = true
		}
	}
}

func (m *model) save(t task.Task, message string) bool {
	if saved, err := m.repo.Put(t); err != nil {
		m.notice("Save failed", err)
		return false
	} else {
		m.refresh(saved.ID, m.nav[m.navIndex].key)
	}
	m.notice(message, nil)
	return true
}

func (m *model) reload(automatic bool) bool {
	if err := m.repo.Reload(); err != nil {
		m.external = true
		m.notice("Reload failed", err)
		return false
	}
	m.external = false
	m.refreshCurrent()
	if automatic {
		m.notice("External changes detected; reloaded "+filepath.Base(m.repo.Path()), nil)
	} else {
		m.notice("Repository reloaded", nil)
	}
	return true
}

func (m *model) updateDisk() {
	changed, err := m.repo.Changed()
	if !changed {
		if m.external {
			m.notice("Repository matches the loaded version again", nil)
		}
		m.external = false
		return
	}
	if err != nil {
		m.external = true
		m.notice("Repository unavailable", err)
	} else if m.dialog != nil && m.dialog.guard {
		m.external = true
		m.notice("External changes detected; Esc cancels, Ctrl+R reloads", nil)
	} else {
		m.reload(true)
	}
}

func (m *model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(1, msg.Width), max(1, msg.Height)
		m.resizeDialog()
		m.keepVisible()
	case tickMsg:
		now := m.now()
		if now.Format(task.DateLayout) != m.today.Format(task.DateLayout) {
			m.today = now
			m.refreshCurrent()
		}
		m.updateDisk()
		return m, tick()
	case editorResult:
		m.notice("Open source", msg.err)
		if msg.err == nil {
			m.notice("Source opened in VS Code", nil)
		}
	case tea.KeyPressMsg:
		if m.dialog != nil {
			return m, m.updateDialog(msg)
		}
		return m, m.key(msg.String())
	default:
		if m.dialog != nil {
			return m, m.forwardInput(message)
		}
	}
	return m, nil
}

func (m *model) key(key string) tea.Cmd {
	switch key {
	case "q", "ctrl+q", "ctrl+c":
		return tea.Quit
	case "tab", "right", "l":
		m.cycle(1)
	case "shift+tab", "left", "h":
		m.cycle(-1)
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup":
		m.move(-max(1, m.height-7))
	case "pgdown":
		m.move(max(1, m.height-7))
	case "enter":
		switch m.focus {
		case 0:
			row := m.nav[m.navIndex]
			if row.header {
				m.toggle()
			} else {
				m.selectView(row)
			}
		case 1:
			if m.currentRow().header {
				m.toggle()
			} else if m.currentRow().id != "" {
				m.hideDetails, m.focus = false, 2
			}
		}
	case "z":
		m.toggle()
	case "n":
		return m.edit(m.newTask())
	case "a":
		return m.quickAdd()
	case "e", "space", "p", "s", "m", "t", "b", "x":
		row := m.currentRow()
		if row.id == "" || key == "space" && m.focus == 0 {
			m.notice("Select a task first", nil)
			break
		}
		t := row.task.Clone()
		switch key {
		case "e":
			return m.edit(t)
		case "space":
			t.ToggleDone()
			message := "Task reopened"
			if t.Done() {
				message = "Task completed"
			}
			m.save(t, message)
		case "p":
			return m.prioritize(t)
		case "s":
			return m.schedule(t)
		case "m":
			return m.status(t)
		case "t":
			return m.tags(t)
		case "b":
			return m.subtasks(t)
		case "x":
			return m.sources(t)
		}
	case "g":
		return m.groupDialog()
	case "o":
		return m.sortDialog()
	case "f":
		return m.filterDialog()
	case "F", "shift+f":
		m.clearFilters()
	case "/":
		return m.search()
	case "v":
		m.hideDetails = !m.hideDetails
		if m.focus == 2 {
			m.focus = 1
		} else if !m.hideDetails && m.width < wideWidth {
			m.focus = 2
		}
		m.keepVisible()
	case "r", "ctrl+r":
		m.reload(false)
	case "u":
		result, err := m.repo.Undo()
		if err == nil {
			m.refreshCurrent()
			m.notice(result, nil)
		} else {
			m.notice("Undo failed", err)
		}
	case "ctrl+p":
		return m.palette()
	case "?":
		m.dialog = &dialog{title: "Keyboard shortcuts", body: helpLines}
	}
	return nil
}

func (m *model) cycle(delta int) {
	n := 3
	if m.hideDetails {
		n = 2
	}
	m.focus = (m.focus + delta + n) % n
	m.keepVisible()
}

func (m *model) move(delta int) {
	switch m.focus {
	case 0:
		m.navIndex = clamp(m.navIndex+delta, len(m.nav))
	case 1:
		if newIndex := clamp(m.rowIndex+delta, len(m.rows)); newIndex != m.rowIndex {
			m.rowIndex, m.detailTop = newIndex, 0
		}
	case 2:
		m.detailTop = max(0, m.detailTop+delta)
	}
	m.keepVisible()
}

func (m *model) toggle() {
	switch m.focus {
	case 0:
		row := m.nav[m.navIndex]
		if row.header {
			m.sections[row.key] = !m.sections[row.key]
			m.refreshCurrent()
		}
	case 1:
		row := m.currentRow()
		if row.group == "" {
			return
		}
		m.collapsed[row.group] = !m.collapsed[row.group]
		if m.collapsed[row.group] {
			m.rowIndex = slices.IndexFunc(m.rows, func(r listRow) bool { return r.header && r.group == row.group })
			m.detailTop = 0
		}
		m.refreshCurrent()
	}
}

func (m *model) newTask() task.Task {
	t := task.New()
	switch m.selectedView.Kind {
	case "category":
		t.Category = m.selectedView.Value
	case "account":
		t.Account = task.Optional(m.selectedView.Value)
	case "tag":
		t.Tags = []string{m.selectedView.Value}
	}
	return t
}

func (m *model) clearFilters() {
	m.filter = task.Filter{}
	m.refreshCurrent()
	m.notice("Filters cleared", nil)
}

func describeFilter(f task.Filter, ascii bool) string {
	var parts []string
	for _, spec := range []struct {
		label  string
		values []string
	}{{"status", f.Statuses}, {"priority", f.Priorities}, {"category", f.Categories}, {"account", f.Accounts}, {"tag", f.Tags}} {
		if len(spec.values) > 0 {
			parts = append(parts, spec.label+"="+strings.Join(spec.values, "|"))
		}
	}
	if f.DateCondition != "" && f.DateCondition != "any" {
		parts = append(parts, fmt.Sprintf("%s date=%s", f.DateField, f.DateCondition))
	}
	if f.IncludeDone {
		parts = append(parts, "+completed")
	}
	if f.IncludeAbandoned {
		parts = append(parts, "+abandoned")
	}
	separator := " · "
	if ascii {
		separator = " | "
	}
	return strings.Join(parts, separator)
}
