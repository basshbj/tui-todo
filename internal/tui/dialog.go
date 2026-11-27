package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

type field struct {
	label, initial string
	text           *textinput.Model
	area           *textarea.Model
	options        []string
	choice         int
}

func input(label, value, placeholder string, suggestions ...string) field {
	text := textinput.New()
	text.Prompt = ""
	text.Placeholder = placeholder
	text.ShowSuggestions = len(suggestions) > 0
	if len(suggestions) > 0 {
		text.KeyMap.AcceptSuggestion.SetKeys("right")
	}
	safe := make([]string, len(suggestions))
	for i, suggestion := range suggestions {
		safe[i] = cleanText(suggestion, false)
	}
	text.SetSuggestions(safe)
	text.SetValue(cleanInput(value))
	return field{label: label, initial: text.Value(), text: &text}
}

func multiline(label, value string) field {
	area := textarea.New()
	area.Prompt, area.ShowLineNumbers, area.CharLimit = "", false, 0
	area.MaxHeight = 0
	area.SetValue(cleanInput(value))
	return field{label: label, initial: area.Value(), area: &area}
}

func choice(label, value string, options ...string) field {
	i := max(0, slices.Index(options, value))
	return field{label: label, initial: options[i], options: options, choice: i}
}

func cleanInput(value string) string { return cleanText(strings.ReplaceAll(value, "\r\n", "\n"), true) }

func (f field) value() string {
	switch {
	case f.area != nil:
		return f.area.Value()
	case f.text != nil:
		return f.text.Value()
	default:
		return f.options[f.choice]
	}
}

func (f field) changed() bool { return f.value() != f.initial }

func (f *field) blur() {
	if f.text != nil {
		f.text.Blur()
	} else if f.area != nil {
		f.area.Blur()
	}
}

func (f *field) focus() tea.Cmd {
	if f.text != nil {
		return f.text.Focus()
	}
	if f.area != nil {
		return f.area.Focus()
	}
	return nil
}

func (f *field) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	if f.text != nil {
		*f.text, cmd = f.text.Update(msg)
		if value := f.text.Value(); value != cleanText(value, false) {
			f.text.SetValue(cleanText(value, false))
		}
	} else if f.area != nil {
		*f.area, cmd = f.area.Update(msg)
		if value := f.area.Value(); value != cleanInput(value) {
			f.area.SetValue(cleanInput(value))
		}
	}
	return cmd
}

type menuItem struct {
	label string
	run   func(*model) tea.Cmd
}

type dialog struct {
	title, hint    string
	body           []string
	fields         []field
	menu           []menuItem
	input          *field
	index, top     int
	guard, pending bool
	submit         func(*model, []field) tea.Cmd
	live           func(*model, string)
	cancel         func(*model) tea.Cmd
	confirm        func(*model) tea.Cmd
	previous       *dialog
}

func (d *dialog) dirty() bool {
	return d.pending || d.input != nil && d.guard && d.input.changed() || slices.ContainsFunc(d.fields, field.changed)
}

func (m *model) form(title, hint string, guard bool, fields []field, submit func(*model, []field) tea.Cmd) tea.Cmd {
	m.dialog = &dialog{title: title, hint: hint, guard: guard, fields: fields, submit: submit}
	m.resizeDialog()
	return m.dialog.fields[0].focus()
}

func (m *model) menu(title, hint string, guard bool, items []menuItem) tea.Cmd {
	m.dialog = &dialog{title: title, hint: hint, guard: guard, menu: items}
	return nil
}

func (m *model) confirm(title, hint string, run func(*model) tea.Cmd) tea.Cmd {
	previous := m.dialog
	m.dialog = &dialog{title: title, hint: hint, guard: previous != nil && previous.guard, confirm: run, previous: previous}
	return nil
}

func (m *model) resizeDialog() {
	if m.dialog == nil {
		return
	}
	width := max(1, m.dialogWidth()-6)
	if m.dialog.input != nil {
		m.dialog.input.text.SetWidth(width)
	}
	for _, f := range m.dialog.fields {
		if f.text != nil {
			f.text.SetWidth(width)
		}
		if f.area != nil {
			f.area.SetWidth(width)
			f.area.SetHeight(min(6, m.dialogBodyHeight()-1))
		}
	}
}

func (m *model) updateDialog(msg tea.KeyPressMsg) tea.Cmd {
	d := m.dialog
	key := msg.String()
	switch key {
	case "esc":
		if d.confirm != nil {
			m.dialog = d.previous
			m.resizeDialog()
		} else {
			m.dialog = nil
			if d.cancel != nil {
				return d.cancel(m)
			}
		}
		return nil
	case "ctrl+q", "ctrl+c":
		if d.dirty() || d.previous != nil && d.previous.dirty() {
			if d.confirm == nil {
				return m.confirm("Quit Taskflow?", "Unsaved changes will be discarded.", func(*model) tea.Cmd { return tea.Quit })
			}
			return nil
		}
		return tea.Quit
	case "ctrl+r":
		if d.confirm != nil {
			return nil
		}
		run := func(m *model) tea.Cmd {
			if m.reload(false) {
				m.dialog = nil
			}
			return nil
		}
		if d.dirty() {
			return m.confirm("Discard the editor and reload?", "Unsaved changes will be lost.", run)
		}
		return run(m)
	}
	if d.confirm != nil {
		if key == "enter" {
			previous := d.previous
			m.dialog = previous
			return d.confirm(m)
		}
		return nil
	}
	if len(d.fields) > 0 {
		f := &d.fields[d.index]
		switch key {
		case "ctrl+s":
			return d.submit(m, d.fields)
		case "enter":
			if f.area != nil {
				return f.update(msg)
			}
			if d.index == len(d.fields)-1 {
				return d.submit(m, d.fields)
			}
			return d.moveField(1)
		case "tab":
			return d.moveField(1)
		case "shift+tab":
			return d.moveField(-1)
		case "left", "right", "up", "down", "space":
			if len(f.options) > 0 {
				delta := 1
				if key == "left" || key == "up" {
					delta = -1
				}
				f.choice = (f.choice + delta + len(f.options)) % len(f.options)
				return nil
			}
		}
		return f.update(msg)
	}
	if d.menu != nil {
		items := d.visibleMenu()
		switch key {
		case "up", "down", "pgup", "pgdown", "j", "k":
			if d.input != nil && (key == "j" || key == "k") {
				return m.forwardInput(msg)
			}
			d.index = clamp(d.index+scrollDelta(key, m.dialogBodyHeight()), len(items))
		case "enter":
			if len(items) > 0 {
				m.dialog = nil
				return items[d.index].run(m)
			}
		default:
			return m.forwardInput(msg)
		}
		return nil
	}
	if d.input != nil {
		if key == "enter" {
			if d.submit != nil {
				return d.submit(m, []field{*d.input})
			}
			m.dialog = nil
			return nil
		}
		return m.forwardInput(msg)
	}
	switch key {
	case "up", "down", "pgup", "pgdown", "j", "k":
		d.top = max(0, min(d.top+scrollDelta(key, m.dialogBodyHeight()), len(m.helpBody(d))-m.dialogBodyHeight()))
	case "enter", "?":
		m.dialog = nil
	}
	return nil
}

func (d *dialog) moveField(delta int) tea.Cmd {
	d.fields[d.index].blur()
	d.index = (d.index + delta + len(d.fields)) % len(d.fields)
	return d.fields[d.index].focus()
}

func (d *dialog) visibleMenu() []menuItem {
	if d.input == nil {
		return d.menu
	}
	q := strings.ToLower(strings.TrimSpace(d.input.value()))
	visible := make([]menuItem, 0, len(d.menu))
	for _, item := range d.menu {
		if strings.Contains(strings.ToLower(item.label), q) {
			visible = append(visible, item)
		}
	}
	return visible
}

func (m *model) forwardInput(msg tea.Msg) tea.Cmd {
	if paste, ok := msg.(tea.PasteMsg); ok {
		paste.Content = cleanInput(paste.Content)
		msg = paste
	}
	d := m.dialog
	if d.input != nil {
		before := d.input.value()
		cmd := d.input.update(msg)
		if before != d.input.value() {
			d.index, d.top = 0, 0
			if d.live != nil {
				d.live(m, d.input.value())
			}
		}
		return cmd
	}
	if len(d.fields) > 0 {
		return d.fields[d.index].update(msg)
	}
	return nil
}

func scrollDelta(key string, page int) int {
	switch key {
	case "up", "k":
		return -1
	case "pgup":
		return -page
	case "pgdown":
		return page
	default:
		return 1
	}
}

func pick(label, current string, values []string, apply func(*model, string) tea.Cmd) []menuItem {
	items := make([]menuItem, 0, len(values))
	for _, value := range values {
		name := value
		if value == current {
			name = fmt.Sprintf("%s (current)", value)
		}
		items = append(items, menuItem{label + name, func(m *model) tea.Cmd { return apply(m, value) }})
	}
	return items
}
