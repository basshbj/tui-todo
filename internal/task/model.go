package task

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const DateLayout = "2006-01-02"

var (
	Categories = []string{"customer", "internal", "security", "learning", "personal", "other"}
	Statuses   = []string{"inbox", "next", "scheduled", "waiting", "someday", "abandon", "done"}
	Priorities = []string{"high", "medium", "low", "none"}
	idPattern  = regexp.MustCompile(`^T-[0-9]{4,}$`)
)

type Repository struct {
	Version int    `yaml:"version" json:"version"`
	Tasks   []Task `yaml:"tasks" json:"tasks"`
}

type Task struct {
	ID        string    `yaml:"id" json:"id"`
	Title     string    `yaml:"title" json:"title"`
	Category  string    `yaml:"category" json:"category"`
	Account   *string   `yaml:"account" json:"account"`
	Status    string    `yaml:"status" json:"status"`
	Priority  string    `yaml:"priority" json:"priority"`
	Due       *string   `yaml:"due" json:"due"`
	Scheduled *string   `yaml:"scheduled" json:"scheduled"`
	FollowUp  *string   `yaml:"follow_up" json:"follow_up"`
	Tags      []string  `yaml:"tags" json:"tags"`
	Notes     string    `yaml:"notes" json:"notes"`
	Sources   []string  `yaml:"sources" json:"sources"`
	Subtasks  []Subtask `yaml:"subtasks" json:"subtasks"`
}

type Subtask struct {
	Title     string `yaml:"title" json:"title"`
	Completed bool   `yaml:"completed" json:"completed"`
}

func New() Task {
	return Task{Category: "other", Status: "inbox", Priority: "none",
		Tags: []string{}, Sources: []string{}, Subtasks: []Subtask{}}
}

func Value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func Optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (t Task) Clone() Task {
	for _, p := range []**string{&t.Account, &t.Due, &t.Scheduled, &t.FollowUp} {
		if *p != nil {
			value := **p
			*p = &value
		}
	}
	t.Tags = slices.Clone(t.Tags)
	t.Sources = slices.Clone(t.Sources)
	t.Subtasks = slices.Clone(t.Subtasks)
	return t
}

func (t Task) Done() bool { return t.Status == "done" }

func (t Task) Closed() bool { return t.Done() || t.Status == "abandon" }

func (t *Task) ToggleDone() {
	if t.Closed() {
		t.Status = "next"
	} else {
		t.Status = "done"
	}
}

func (t *Task) Schedule(date *string) {
	t.Scheduled = date
	switch t.Status {
	case "inbox", "next", "scheduled", "someday":
		if date != nil {
			t.Status = "scheduled"
		} else if t.Status == "scheduled" {
			t.Status = "next"
		}
	}
}

func NextMonday(today time.Time) time.Time {
	days := (int(time.Monday) - int(today.Weekday()) + 7) % 7
	if days == 0 {
		days = 7
	}
	return today.AddDate(0, 0, days)
}

func DateInput(s string, today time.Time) (*string, error) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "":
		return nil, nil
	case "today":
		s = today.Format(DateLayout)
	case "tomorrow":
		s = today.AddDate(0, 0, 1).Format(DateLayout)
	case "next monday":
		s = NextMonday(today).Format(DateLayout)
	}
	return &s, validateDate(s)
}

func validateDate(s string) error {
	date, err := time.Parse(DateLayout, s)
	if err != nil || date.Year() == 0 || date.Format(DateLayout) != s {
		return fmt.Errorf("invalid date %q (expected YYYY-MM-DD)", s)
	}
	return nil
}

func idNumber(id string) (uint64, error) {
	if idPattern.MatchString(id) {
		if n, err := strconv.ParseUint(id[2:], 10, 64); err == nil && n > 0 && fmt.Sprintf("T-%04d", n) == id {
			return n, nil
		}
	}
	return 0, fmt.Errorf("invalid task ID %q (expected T-0001 format)", id)
}

func (r Repository) NextID() (string, error) {
	var max uint64
	for _, t := range r.Tasks {
		n, err := idNumber(t.ID)
		if err != nil {
			return "", err
		}
		if n > max {
			max = n
		}
	}
	if max == ^uint64(0) {
		return "", errors.New("task ID range exhausted")
	}
	return fmt.Sprintf("T-%04d", max+1), nil
}

func (r Repository) Validate() error {
	if r.Version != 1 {
		return fmt.Errorf("unsupported schema version %d (expected 1)", r.Version)
	}
	seen := make(map[string]bool, len(r.Tasks))
	for i, t := range r.Tasks {
		if err := t.Validate(); err != nil {
			return fmt.Errorf("task %d (%s): %w", i+1, t.ID, err)
		}
		if seen[t.ID] {
			return fmt.Errorf("duplicate task ID %s", t.ID)
		}
		seen[t.ID] = true
	}
	return nil
}

func (t Task) Validate() error {
	if _, err := idNumber(t.ID); err != nil {
		return err
	}
	if strings.TrimSpace(t.Title) == "" {
		return errors.New("title is required")
	}
	for _, field := range []struct {
		name, value string
		allowed     []string
	}{
		{"category", t.Category, Categories},
		{"status", t.Status, Statuses},
		{"priority", t.Priority, Priorities},
	} {
		if !slices.Contains(field.allowed, field.value) {
			return fmt.Errorf("invalid %s %q (expected %s)", field.name, field.value, strings.Join(field.allowed, ", "))
		}
	}
	for _, field := range []struct {
		name string
		date *string
	}{{"due", t.Due}, {"scheduled", t.Scheduled}, {"follow_up", t.FollowUp}} {
		if field.date != nil {
			if err := validateDate(*field.date); err != nil {
				return fmt.Errorf("%s: %w", field.name, err)
			}
		}
	}
	for i, sub := range t.Subtasks {
		if strings.TrimSpace(sub.Title) == "" {
			return fmt.Errorf("subtask %d: title is required", i+1)
		}
	}
	return nil
}

func (t Task) ValidateSchedule() error {
	if t.Status == "scheduled" && t.Scheduled == nil {
		return errors.New("scheduled status requires a scheduled date")
	}
	return nil
}
