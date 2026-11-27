package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/basshbj/tui-todo/internal/task"
)

func (m *model) quickAdd() tea.Cmd {
	return m.form("Quick add", `Examples: Draft plan #workshop @"Example Lab" !1 due:tomorrow`,
		true, []field{input("Task", "", "Enter a title and optional properties")}, func(m *model, fields []field) tea.Cmd {
			t, err := parseQuickAdd(m.newTask(), fields[0].value(), m.today)
			if err != nil {
				m.notice("Quick add", err)
				return nil
			}
			previous := m.dialog
			cmd := m.editor("Review quick add", "Task created", t)
			m.dialog.cancel = func(m *model) tea.Cmd {
				m.dialog = previous
				m.resizeDialog()
				return previous.fields[0].focus()
			}
			m.dialog.pending = true
			return cmd
		})
}

type word struct {
	text    string
	literal bool
}

func quickWords(s string) ([]word, error) {
	var words []word
	runes := []rune(s)
	for i := 0; i < len(runes); {
		if unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		var text strings.Builder
		var quote rune
		literal := false
		for ; i < len(runes); i++ {
			r := runes[i]
			if quote != 0 {
				switch {
				case r == '\\' && i+1 < len(runes) && (runes[i+1] == quote || runes[i+1] == '\\'):
					i++
					text.WriteRune(runes[i])
				case r == quote:
					quote = 0
				default:
					text.WriteRune(r)
				}
				continue
			}
			if unicode.IsSpace(r) {
				break
			}
			if r == '"' || r == '\'' {
				prefix := text.String()
				if slices.Contains([]string{"", "@", "#", "due:", "schedule:", "followup:"}, prefix) {
					quote, literal = r, prefix == ""
					continue
				}
			}
			text.WriteRune(r)
		}
		if quote != 0 {
			return nil, errors.New("unclosed quote")
		}
		words = append(words, word{text.String(), literal})
	}
	return words, nil
}

func parseQuickAdd(t task.Task, raw string, today time.Time) (task.Task, error) {
	words, err := quickWords(raw)
	if err != nil {
		return task.Task{}, err
	}
	var title []string
	for _, word := range words {
		text := word.text
		key, arg, hasColon := strings.Cut(text, ":")
		switch {
		case word.literal:
			title = append(title, text)
		case strings.HasPrefix(text, "#") && len(text) > 1:
			if tag := text[1:]; !slices.Contains(t.Tags, tag) {
				t.Tags = append(t.Tags, tag)
			}
		case strings.HasPrefix(text, "@") && len(text) > 1:
			t.Account = task.Optional(text[1:])
		case text == "!1" || text == "!2" || text == "!3":
			t.Priority = task.Priorities[text[1]-'1']
		case hasColon && (key == "due" || key == "schedule" || key == "followup"):
			date, err := task.DateInput(arg, today)
			if err != nil {
				return task.Task{}, fmt.Errorf("%s: %w", key, err)
			}
			if date == nil {
				return task.Task{}, fmt.Errorf("%s requires a date", key)
			}
			switch key {
			case "due":
				t.Due = date
			case "schedule":
				t.Schedule(date)
			case "followup":
				t.FollowUp = date
			}
		default:
			title = append(title, text)
		}
	}
	t.Title = strings.TrimSpace(strings.Join(title, " "))
	if t.Title == "" {
		return task.Task{}, errors.New("title is required")
	}
	return t, nil
}
