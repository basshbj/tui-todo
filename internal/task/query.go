package task

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

type View struct {
	Kind  string
	Value string
}

type Filter struct {
	Statuses, Priorities, Categories, Accounts, Tags []string
	DateField, DateCondition                         string
	IncludeDone, IncludeAbandoned                    bool
}

var DateFields = []string{"any", "due", "scheduled", "follow_up"}
var DateConditions = []string{"any", "past", "today", "next 7 days", "no date"}

func Matches(t Task, view View, f Filter, query string, today time.Time) bool {
	now := today.Format(DateLayout)
	week := today.AddDate(0, 0, 7).Format(DateLayout)
	dates := []*string{t.Due, t.Scheduled, t.FollowUp}
	if t.Closed() && view.Kind != t.Status {
		if !slices.Contains([]string{"all", "category", "account", "tag"}, view.Kind) ||
			t.Done() && !f.IncludeDone || t.Status == "abandon" && !f.IncludeAbandoned {
			return false
		}
	}
	switch view.Kind {
	case "today":
		if !slices.ContainsFunc(dates, func(d *string) bool { return d != nil && *d <= now }) {
			return false
		}
	case "overdue":
		if t.Due == nil || *t.Due >= now {
			return false
		}
	case "upcoming":
		if !slices.ContainsFunc(dates, func(d *string) bool { return d != nil && *d > now && *d <= week }) {
			return false
		}
	case "next":
		if t.Status != "next" || t.Scheduled != nil && *t.Scheduled > now {
			return false
		}
	case "inbox", "waiting", "someday", "abandon", "done":
		if t.Status != view.Kind {
			return false
		}
	case "category":
		if t.Category != view.Value {
			return false
		}
	case "account":
		if t.Account == nil || *t.Account != view.Value {
			return false
		}
	case "tag":
		if !slices.Contains(t.Tags, view.Value) {
			return false
		}
	}
	if !matchValue(f.Statuses, t.Status) || !matchValue(f.Priorities, t.Priority) ||
		!matchValue(f.Categories, t.Category) || !matchValue(f.Accounts, Value(t.Account)) ||
		len(f.Tags) > 0 && !slices.ContainsFunc(t.Tags, func(tag string) bool { return slices.Contains(f.Tags, tag) }) {
		return false
	}
	switch f.DateField {
	case "due":
		dates = dates[:1]
	case "scheduled":
		dates = dates[1:2]
	case "follow_up":
		dates = dates[2:]
	}
	switch f.DateCondition {
	case "past":
		if !slices.ContainsFunc(dates, func(d *string) bool { return d != nil && *d < now }) {
			return false
		}
	case "today":
		if !slices.ContainsFunc(dates, func(d *string) bool { return d != nil && *d == now }) {
			return false
		}
	case "next 7 days":
		if !slices.ContainsFunc(dates, func(d *string) bool { return d != nil && *d > now && *d <= week }) {
			return false
		}
	case "no date":
		if slices.ContainsFunc(dates, func(d *string) bool { return d != nil }) {
			return false
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	for _, value := range []string{t.ID, t.Title, Value(t.Account), t.Category, t.Notes} {
		if strings.Contains(strings.ToLower(value), q) {
			return true
		}
	}
	return slices.ContainsFunc(t.Tags, func(tag string) bool { return strings.Contains(strings.ToLower(tag), q) })
}

func matchValue(choices []string, value string) bool {
	return len(choices) == 0 || slices.Contains(choices, value)
}

type Sort struct {
	Field string
	Desc  bool
}

var SortFields = []string{"default", "priority", "due", "scheduled", "follow_up", "title", "account", "id"}

func Query(tasks []Task, view View, f Filter, query string, sort Sort, today time.Time) []Task {
	result := make([]Task, 0)
	for _, t := range tasks {
		if Matches(t, view, f, query, today) {
			result = append(result, t)
		}
	}
	slices.SortStableFunc(result, func(a, b Task) int {
		id := func() int {
			na, _ := idNumber(a.ID)
			nb, _ := idNumber(b.ID)
			return cmp.Compare(na, nb)
		}
		priority := cmp.Compare(slices.Index(Priorities, a.Priority), slices.Index(Priorities, b.Priority))
		var order int
		switch sort.Field {
		case "priority":
			order = priority
		case "due":
			return compareDate(a.Due, b.Due, sort.Desc)
		case "scheduled":
			return compareDate(a.Scheduled, b.Scheduled, sort.Desc)
		case "follow_up":
			return compareDate(a.FollowUp, b.FollowUp, sort.Desc)
		case "title":
			order = strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		case "account":
			order = strings.Compare(strings.ToLower(Value(a.Account)), strings.ToLower(Value(b.Account)))
		case "id":
			order = id()
		default:
			order = priority
			if order == 0 {
				if d := compareDate(a.Due, b.Due, sort.Desc); d != 0 {
					return d
				}
				order = id()
			}
		}
		if sort.Desc {
			return -order
		}
		return order
	})
	return result
}

func compareDate(a, b *string, descending bool) int {
	if a == nil && b != nil {
		return 1
	}
	if b == nil && a != nil {
		return -1
	}
	order := strings.Compare(Value(a), Value(b))
	if descending {
		return -order
	}
	return order
}

type Grouping struct {
	Field          string
	Tags           []string
	NestedAccounts bool
}

type Group struct {
	Key, Label string
	Tasks      []Task
	Children   []Group
}

var GroupFields = []string{"none", "category", "account", "tag", "priority", "status", "due"}
var dueGroups = []string{"Overdue", "Today", "Tomorrow", "This week", "Later", "No deadline"}

func GroupTasks(tasks []Task, g Grouping, today time.Time) []Group {
	if g.Field == "" || g.Field == "none" {
		return []Group{{Tasks: tasks}}
	}
	var groups []Group
	index := make(map[string]int)
	order := []string(nil)
	for _, t := range tasks {
		var key, label string
		switch g.Field {
		case "category":
			key, label, order = t.Category, t.Category, Categories
		case "account":
			key, label = Value(t.Account), Value(t.Account)
			if key == "" {
				label = "No account"
			}
		case "tag":
			label = "Other / untagged"
			order = g.Tags
			for _, tag := range g.Tags {
				if slices.Contains(t.Tags, tag) {
					key, label = tag, "#"+tag
					break
				}
			}
		case "priority":
			key, label, order = t.Priority, t.Priority, Priorities
		case "status":
			key, label, order = t.Status, t.Status, Statuses
		case "due":
			key = dueGroup(t.Due, today)
			label, order = key, dueGroups
		}
		if _, ok := index[key]; !ok {
			index[key] = len(groups)
			groups = append(groups, Group{Key: g.Field + ":" + key, Label: label})
		}
		i := index[key]
		groups[i].Tasks = append(groups[i].Tasks, t)
	}
	prefix := g.Field + ":"
	slices.SortStableFunc(groups, func(a, b Group) int {
		ka, kb := strings.TrimPrefix(a.Key, prefix), strings.TrimPrefix(b.Key, prefix)
		ia, ib := slices.Index(order, ka), slices.Index(order, kb)
		if ia < 0 {
			ia = len(order)
		}
		if ib < 0 {
			ib = len(order)
		}
		return cmp.Or(cmp.Compare(ia, ib), strings.Compare(strings.ToLower(ka), strings.ToLower(kb)), strings.Compare(ka, kb))
	})
	for i := range groups {
		group := &groups[i]
		if group.Key == "category:customer" && g.NestedAccounts {
			group.Children = GroupTasks(group.Tasks, Grouping{Field: "account"}, today)
			for j := range group.Children {
				group.Children[j].Key = group.Key + "/" + group.Children[j].Key
			}
		}
	}
	return groups
}

func dueGroup(due *string, today time.Time) string {
	if due == nil {
		return dueGroups[5]
	}
	now := today.Format(DateLayout)
	tomorrow := today.AddDate(0, 0, 1).Format(DateLayout)
	daysToSunday := (7 - int(today.Weekday())) % 7
	switch {
	case *due < now:
		return dueGroups[0]
	case *due == now:
		return dueGroups[1]
	case *due == tomorrow:
		return dueGroups[2]
	case *due <= today.AddDate(0, 0, daysToSunday).Format(DateLayout):
		return dueGroups[3]
	default:
		return dueGroups[4]
	}
}
