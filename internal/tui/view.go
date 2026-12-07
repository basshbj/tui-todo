package tui

import (
	"fmt"
	"image/color"
	"path/filepath"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/basshbj/tui-todo/internal/task"
	"github.com/charmbracelet/x/ansi"
)

const (
	wideWidth   = 106
	mediumWidth = 66
)

var (
	base      = lipgloss.Color("#11111b")
	surface   = lipgloss.Color("#1e1e2e")
	selection = lipgloss.Color("#313244")
	text      = lipgloss.Color("#cdd6f4")
	muted     = lipgloss.Color("#9399b2")
	accent    = lipgloss.Color("#cba6f7")
	blue      = lipgloss.Color("#89b4fa")
	green     = lipgloss.Color("#a6e3a1")
	red       = lipgloss.Color("#f38ba8")
	yellow    = lipgloss.Color("#f9e2af")
	teal      = lipgloss.Color("#94e2d5")
	border    = lipgloss.Color("#45475a")
)

func paint(s string, c color.Color) string {
	return lipgloss.NewStyle().Foreground(c).Render(s)
}

func strong(s string, c color.Color) string {
	return lipgloss.NewStyle().Foreground(c).Bold(true).Render(s)
}

func cleanText(s string, multiline bool) string {
	return strings.Map(func(r rune) rune {
		if multiline && (r == '\n' || r == '\t') {
			return r
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(s))
}

func (m *model) icon(unicode, ascii string) string {
	if m.options.ASCII {
		return ascii
	}
	return unicode
}

func (m *model) clip(s string, width int) string {
	if width <= 0 {
		return ""
	}
	mark := m.icon("…", "...")
	if ansi.StringWidth(mark) > width {
		mark = ""
	}
	return ansi.Truncate(s, width, mark)
}

func fill(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

func (m *model) boxBorder() lipgloss.Border {
	if m.options.ASCII {
		return lipgloss.ASCIIBorder()
	}
	return lipgloss.RoundedBorder()
}

func (m *model) View() tea.View {
	view := tea.NewView(m.render())
	view.AltScreen = true
	return view
}

func (m *model) render() string {
	if m.width < 24 || m.height < 10 {
		return m.clip("Resize terminal | q Quit", m.width)
	}
	width, height := m.width, m.height-5
	status, statusColor := "Saved", green
	if m.external {
		status, statusColor = "Disk changed", yellow
	} else if m.dialog != nil && m.dialog.dirty() {
		status, statusColor = "Draft", blue
	} else if m.failure {
		status, statusColor = "Error", red
	}
	state := strong(status, statusColor)
	title := strong("taskflow", accent)
	top := fill(title, width-ansi.StringWidth(state)) + state
	file := cleanText(filepath.Base(m.repo.Path()), false)
	date := m.today.Format(task.DateLayout)
	meta := paint(fill(m.clip(file, width-len(date)-1), width-len(date))+date, muted)
	panels := m.panels(height)
	feedback := m.message
	if feedback == "" {
		feedback = "Ready"
	}
	feedbackColor := muted
	if m.failure {
		feedbackColor = red
	}
	footer := paint(m.clip(cleanText(feedback, false), width), feedbackColor)
	context := paint(m.clip("Focus: "+[]string{"Navigation", "Tasks", "Details"}[m.focus], width), muted)
	prompt := paint(m.clip(m.shortcuts(), width), muted)
	if d := m.dialog; d != nil && d.live != nil {
		prompt = strong("Search / ", accent) + m.clip(d.input.text.View(), width-9)
		context = paint(m.clip("Enter keep search   Esc cancel", width), muted)
	}
	screen := lipgloss.NewStyle().Background(base).Render(strings.Join([]string{top, meta, panels, footer, prompt, context}, "\n"))
	if d := m.dialog; d != nil && d.live == nil {
		modal := m.renderDialog()
		x, y := (width-lipgloss.Width(modal))/2, max(0, (height+2-lipgloss.Height(modal))/2)
		return lipgloss.NewCompositor(lipgloss.NewLayer(screen), lipgloss.NewLayer(modal).X(max(0, x)).Y(y).Z(1)).Render()
	}
	return screen
}

func (m *model) shortcuts() string {
	if m.width < 45 {
		return "? Help  Ctrl+P Commands  q Quit"
	}
	switch m.focus {
	case 0:
		return m.icon("↑↓/jk", "Up/Down or jk") + " Navigate   Enter Open   z Collapse   Ctrl+P Commands   ? Help   q Quit"
	case 2:
		return m.icon("↑↓/jk", "Up/Down or jk") + " Scroll   e Edit   b Subtasks   x Open source   v Hide   ? Help"
	default:
		return "n New   a Quick add   e Edit   Space Done   / Search   g Group   f Filter   ? Help   q Quit"
	}
}

type panelWidths struct{ nav, list, details int }

func (m *model) layout() panelWidths {
	switch {
	case m.width >= wideWidth && !m.hideDetails:
		nav, details := min(27, max(21, m.width/5)), min(60, max(31, m.width/3))
		return panelWidths{nav, m.width - nav - details, details}
	case m.width >= mediumWidth:
		nav := min(27, max(21, m.width/4))
		if !m.hideDetails && m.focus == 2 {
			return panelWidths{nav: nav, details: m.width - nav}
		}
		return panelWidths{nav: nav, list: m.width - nav}
	case m.focus == 0:
		return panelWidths{nav: m.width}
	case m.focus == 2 && !m.hideDetails:
		return panelWidths{details: m.width}
	default:
		return panelWidths{list: m.width}
	}
}

func (m *model) panels(height int) string {
	widths := m.layout()
	var panels []string
	if widths.nav > 0 {
		panels = append(panels, m.navigation(widths.nav, height))
	}
	if widths.list > 0 {
		panels = append(panels, m.taskList(widths.list, height))
	}
	if widths.details > 0 {
		panels = append(panels, m.details(widths.details, height))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, panels...)
}

func (m *model) panel(w, h, focus int, lines []string) string {
	return m.box(w, h, m.focus == focus, lines)
}

func (m *model) box(w, h int, focused bool, lines []string) string {
	color := border
	if focused {
		color = accent
	}
	if h < 3 {
		return strings.Join(lines[:min(h, len(lines))], "\n")
	}
	rows := make([]string, h-2)
	for i := range rows {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		rows[i] = fill(m.clip(line, w-4), w-4)
	}
	return lipgloss.NewStyle().Border(m.boxBorder()).BorderForeground(color).Padding(0, 1).
		Foreground(text).Background(surface).Render(strings.Join(rows, "\n"))
}

func (m *model) keepVisible() {
	m.navTop = keepIndex(m.navTop, m.navIndex, len(m.nav), max(1, m.height-8))
	m.rowTop = keepIndex(m.rowTop, m.rowIndex, len(m.rows), max(1, m.height-9))
	if m.detailTop > 0 {
		width := m.layout().details
		if width > 4 {
			m.detailTop = min(m.detailTop, max(0, len(m.detailLines(width-4))-max(1, m.height-8)))
		}
	}
}

func keepIndex(top, selected, count, size int) int {
	return max(0, min(min(max(top, selected-size+1), selected), count-size))
}

func viewport[T any](items []T, top, size int) []T {
	start := min(max(0, top), len(items))
	return items[start:min(start+max(0, size), len(items))]
}

func (m *model) heading(label string, first, size, count int) string {
	if count > size && size > 0 {
		label += fmt.Sprintf("  %d%s%d/%d", first+1, m.icon("–", "-"), min(count, first+size), count)
	}
	return strong(label, accent)
}

func (m *model) selected(s string, width int) string {
	return lipgloss.NewStyle().Foreground(text).Background(selection).Render(fill(m.clip(s, width), width))
}

func (m *model) foldMark(collapsed bool) string {
	if collapsed {
		return m.icon("▸", ">")
	}
	return m.icon("▾", "v")
}

func (m *model) navigation(width, height int) string {
	w, size := width-4, max(0, height-3)
	lines := []string{m.heading("WORKSPACE", m.navTop, size, len(m.nav))}
	for i, row := range viewport(m.nav, m.navTop, size) {
		label := cleanText(row.label, false)
		var line string
		if row.header {
			line = strong(m.foldMark(m.sections[row.key])+" "+strings.ToUpper(label), blue)
		} else {
			prefix := "  "
			if row.view == m.selectedView {
				prefix = m.icon("› ", "> ")
			}
			count := fmt.Sprint(row.count)
			line = fill(m.clip(prefix+label, w-len(count)-1), w-len(count)) + paint(count, muted)
		}
		if m.focus == 0 && m.navTop+i == m.navIndex {
			line = m.selected(line, w)
		}
		lines = append(lines, line)
	}
	return m.panel(width, height, 0, lines)
}

func (m *model) taskList(width, height int) string {
	w, size := width-4, max(0, height-4)
	lines := []string{m.heading(fmt.Sprintf("%s  (%d)", cleanText(m.selectedLabel, false), m.matchCount), m.rowTop, size, len(m.rows))}
	group, sort := m.group.Field, m.sort.Field
	if group == "" {
		group = "none"
	}
	if sort == "" {
		sort = "default"
	}
	if m.sort.Desc {
		sort += " desc"
	}
	meta := "Group: " + group + "  Sort: " + sort
	if q := cleanText(m.query, false); q != "" {
		meta = "/" + q + "  " + meta
	}
	if filter := describeFilter(m.filter, m.options.ASCII); filter != "" {
		meta = "Filters: " + cleanText(filter, false) + "  " + meta
	}
	lines = append(lines, paint(m.clip(meta, w), muted))
	if len(m.rows) == 0 {
		return m.panel(width, height, 1, append(lines, paint("No matching tasks.  n New", muted)))
	}
	for i, row := range viewport(m.rows, m.rowTop, size) {
		indent := strings.Repeat(" ", row.level*2)
		selected := m.rowTop+i == m.rowIndex
		var line string
		if row.header {
			color := blue
			if strings.HasPrefix(row.group, "category:") && row.level == 0 {
				color = categoryColor(row.label)
			}
			line = strong(fmt.Sprintf("%s%s %s  (%d)", indent, m.foldMark(m.collapsed[row.group]), cleanText(row.label, false), row.count), color)
		} else {
			line = m.taskLine(row.task, w, indent, selected)
		}
		if selected {
			line = m.selected(line, w)
		}
		lines = append(lines, line)
	}
	return m.panel(width, height, 1, lines)
}

func (m *model) taskLine(t task.Task, w int, indent string, selected bool) string {
	cursor := "  "
	if selected {
		cursor = m.icon("› ", "> ")
	}
	check, titleColor := m.icon("○", "[ ]"), text
	if t.Done() {
		check, titleColor = m.icon("✓", "[x]"), muted
	} else if t.Status == "abandon" {
		check, titleColor = m.icon("×", "[-]"), muted
	}
	priority, priorityColor := priorityMark(t.Priority)
	prefix := indent + cursor + paint(check, titleColor) + " " + strong(priority, priorityColor) + " "
	var extras []string
	if t.Status == "waiting" {
		status := "Waiting"
		if m.selectedView.Kind == "waiting" && w < 38 {
			if t.FollowUp == nil {
				status = "Waiting F:-"
			} else if *t.FollowUp < m.today.Format(task.DateLayout) {
				status = "Waiting F!"
			}
		}
		extras = append(extras, status)
	}
	if w >= 31 && (t.Status != "waiting" || w >= 38) {
		date := m.rowDate(t)
		if date != "" {
			extras = append(extras, date)
		}
	}
	if w >= 62 {
		if account := task.Value(t.Account); account != "" {
			extras = append(extras, m.clip(cleanText(account, false), 15))
		} else if len(t.Tags) > 0 {
			extras = append(extras, m.clip("#"+cleanText(t.Tags[0], false), 15))
		}
	}
	suffix := strings.Join(extras, " ")
	if suffix != "" {
		suffix = "  " + suffix
	}
	titleWidth := max(0, w-ansi.StringWidth(prefix)-ansi.StringWidth(suffix))
	return prefix + paint(fill(m.clip(cleanText(t.Title, false), titleWidth), titleWidth), titleColor) + paint(suffix, muted)
}

func (m *model) rowDate(t task.Task) string {
	now := m.today.Format(task.DateLayout)
	if t.Status == "waiting" && m.selectedView.Kind == "waiting" {
		if t.FollowUp == nil {
			return "No follow-up"
		}
		prefix := "F:"
		if *t.FollowUp < now {
			prefix = "F!:"
		}
		return prefix + *t.FollowUp
	}
	type date struct{ prefix, value string }
	dates := []date{{"D:", task.Value(t.Due)}, {"S:", task.Value(t.Scheduled)}, {"F:", task.Value(t.FollowUp)}}
	end := m.today.AddDate(0, 0, 7).Format(task.DateLayout)
	if m.selectedView.Kind == "today" || m.selectedView.Kind == "upcoming" {
		for _, d := range dates {
			if d.value != "" && (m.selectedView.Kind == "today" && d.value <= now ||
				m.selectedView.Kind == "upcoming" && d.value > now && d.value <= end) {
				return d.prefix + d.value
			}
		}
	}
	for _, d := range dates {
		if d.value != "" {
			return d.prefix + d.value
		}
	}
	return ""
}

func categoryColor(category string) color.Color {
	switch category {
	case "customer":
		return teal
	case "security":
		return red
	case "learning":
		return blue
	case "personal":
		return yellow
	case "internal":
		return accent
	default:
		return muted
	}
}

func priorityMark(priority string) (string, color.Color) {
	switch priority {
	case "high":
		return "!1", red
	case "medium":
		return "!2", yellow
	case "low":
		return "!3", blue
	default:
		return "--", muted
	}
}

func (m *model) details(width, height int) string {
	w, size := width-4, max(0, height-3)
	content := m.detailLines(w)
	top := min(m.detailTop, max(0, len(content)-size))
	lines := []string{m.heading("TASK DETAILS", top, size, len(content))}
	return m.panel(width, height, 2, append(lines, viewport(content, top, size)...))
}

func (m *model) detailLines(width int) []string {
	row := m.currentRow()
	if row.id == "" {
		return []string{paint("Select a task to inspect it.", muted)}
	}
	t := row.task
	var lines []string
	add := func(s string, c color.Color) {
		s = strings.ReplaceAll(cleanText(s, true), "\t", "    ")
		for _, line := range strings.Split(ansi.Wrap(s, max(1, width), ""), "\n") {
			lines = append(lines, paint(line, c))
		}
	}
	value := func(p *string) string {
		if p == nil || *p == "" {
			return "None"
		}
		return *p
	}
	add(t.ID, muted)
	for _, line := range strings.Split(ansi.Wrap(cleanText(t.Title, false), width, ""), "\n") {
		lines = append(lines, strong(line, text))
	}
	add("", muted)
	add("Status: "+t.Status, text)
	_, color := priorityMark(t.Priority)
	add("Priority: "+t.Priority, color)
	add("Category: "+t.Category, categoryColor(t.Category))
	add("Account: "+value(t.Account), text)
	add("Due: "+value(t.Due), text)
	add("Scheduled: "+value(t.Scheduled), text)
	follow := value(t.FollowUp)
	followColor := colorForFollowUp(t, m.today.Format(task.DateLayout))
	if followColor == red {
		follow += " (overdue)"
	} else if followColor == yellow {
		follow += " (not set)"
	}
	add("Follow-up: "+follow, followColor)
	tags := "None"
	if len(t.Tags) > 0 {
		tags = "#" + strings.Join(t.Tags, "  #")
	}
	lines = append(lines, "", strong("Tags", accent))
	add(tags, teal)
	lines = append(lines, "", strong("Subtasks", accent))
	if len(t.Subtasks) == 0 {
		add("None", muted)
	}
	for _, sub := range t.Subtasks {
		mark, c := "[ ] ", text
		if sub.Completed {
			mark, c = "[x] ", muted
		}
		add(mark+sub.Title, c)
	}
	lines = append(lines, "", strong("Notes", accent))
	if t.Notes == "" {
		add("None", muted)
	} else {
		add(t.Notes, text)
	}
	lines = append(lines, "", strong("Sources", accent))
	if len(t.Sources) == 0 {
		add("None", muted)
	}
	for _, source := range t.Sources {
		add(m.icon("↗ ", "> ")+source, blue)
	}
	return lines
}

func colorForFollowUp(t task.Task, today string) color.Color {
	if t.Status == "waiting" {
		if t.FollowUp == nil {
			return yellow
		}
		if *t.FollowUp < today {
			return red
		}
	}
	return text
}

func (m *model) dialogWidth() int      { return min(76, max(20, m.width-4)) }
func (m *model) dialogBodyHeight() int { return max(2, min(20, m.height-8)) }

func (m *model) helpBody(d *dialog) []string {
	var body []string
	for _, line := range d.body {
		if m.options.ASCII {
			line = strings.NewReplacer("↑/↓", "Up/Down", "←/→", "Left/Right").Replace(line)
		}
		body = append(body, strings.Split(ansi.Wrap(line, m.dialogWidth()-4, ""), "\n")...)
	}
	return body
}

func (m *model) renderDialog() string {
	d := m.dialog
	width, inner, bodySize := m.dialogWidth(), m.dialogWidth()-4, m.dialogBodyHeight()
	title := cleanText(d.title, false)
	if m.options.ASCII {
		title = strings.ReplaceAll(title, " · ", " - ")
	}
	lines := []string{strong(title, accent)}
	if d.hint != "" && m.height >= 12 {
		lines = append(lines, paint(m.clip(cleanText(d.hint, false), inner), muted))
	}
	keys := "Esc Close"
	switch {
	case d.confirm != nil:
		keys = "Enter Confirm   Esc Cancel"
	case len(d.fields) > 0:
		preview := func(f field) string {
			value := f.value()
			if value == "" {
				value = m.icon("—", "-")
			}
			return paint(f.label+": "+cleanText(value, false), muted)
		}
		f := d.fields[d.index]
		active := []string{strong(m.icon("› ", "> ")+f.label, accent)}
		switch {
		case f.text != nil:
			active = append(active, f.text.View())
		case f.area != nil:
			active = append(active, strings.Split(f.area.View(), "\n")...)
		default:
			active = append(active, strong(m.icon("‹ ", "< ")+f.value()+m.icon(" ›", " >"), text))
		}
		active = active[:min(bodySize, len(active))]
		first := max(0, d.index-(bodySize-len(active))/2)
		for _, f := range d.fields[first:d.index] {
			lines = append(lines, preview(f))
		}
		lines = append(lines, active...)
		last := min(len(d.fields), d.index+1+bodySize-len(active)-(d.index-first))
		for _, f := range d.fields[d.index+1 : last] {
			lines = append(lines, preview(f))
		}
		keys = fmt.Sprintf("Field %d/%d   Tab Move   Ctrl+S Apply   Esc Cancel", d.index+1, len(d.fields))
	case d.menu != nil:
		items := d.visibleMenu()
		if d.input != nil {
			lines = append(lines, m.clip(d.input.text.View(), inner))
			bodySize = max(1, bodySize-1)
		}
		top := keepIndex(d.top, d.index, len(items), bodySize)
		for i, item := range viewport(items, top, bodySize) {
			line := "  " + cleanText(item.label, false)
			if i+top == d.index {
				line = m.selected(m.icon("› ", "> ")+cleanText(item.label, false), inner)
			}
			lines = append(lines, line)
		}
		if len(items) == 0 {
			lines = append(lines, paint("No matching commands", muted))
		}
		keys = m.icon("↑↓ Choose", "Up/Down Choose") + "   Enter Select   Esc Close"
	default:
		body := m.helpBody(d)
		lines = append(lines, viewport(body, min(d.top, max(0, len(body)-bodySize)), bodySize)...)
	}
	lines = append(lines, paint(m.clip(keys, inner), muted))
	return m.box(width, len(lines)+2, true, lines)
}

var helpLines = []string{
	"Navigate", "  Up/Down or k/j   Move selection or scroll details", "  Left/Right or h/l, Tab, Shift+Tab   Change focus",
	"  Enter   Open view/details or toggle a group", "  z   Expand/collapse sidebar sections or task groups",
	"Tasks", "  n New    a Quick add    e Edit    Space Complete/reopen",
	"  p Priority    s Schedule    m Status    t Tags", "  b Subtasks    x Sources    u Undo",
	"Organize", "  / Search    f Filters    F Clear filters", "  g Group    o Sort    v Toggle details",
	"Application", "  Ctrl+P Palette    r Reload    ? Help    q Quit",
	"  Ctrl+R in a dialog   Reload (confirm dirty editors)",
	"  Ctrl+Q   Quit (confirm dirty editors)",
	"Forms", "  Tab/Shift+Tab Move field    Left/Right Change choice",
	"  Enter advances (newline in notes)    Ctrl+S Apply", "  Esc Cancel    Right Accept autocomplete",
	"Dates: D = due, S = scheduled, F = follow-up; F! = overdue.",
}
