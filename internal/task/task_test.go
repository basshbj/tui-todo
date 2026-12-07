package task

import (
	"reflect"
	"testing"
	"time"
)

func fixture(id, status string) Task {
	t := New()
	t.ID, t.Title, t.Status = id, "Example "+id, status
	return t
}

func ids(tasks []Task) []string {
	result := []string{}
	for _, t := range tasks {
		result = append(result, t.ID)
	}
	return result
}

func TestSmartViews(t *testing.T) {
	local := time.FixedZone("JST", 9*3600)
	today := time.Date(2026, 11, 26, 1, 0, 0, 0, local)
	overdue := fixture("T-0001", "next")
	overdue.Due, overdue.FollowUp = Optional("2026-11-25"), Optional("2026-11-26")
	scheduled := fixture("T-0002", "scheduled")
	scheduled.Scheduled = Optional("2026-11-25")
	waiting := fixture("T-0003", "waiting")
	waiting.FollowUp = Optional("2026-12-03")
	future := fixture("T-0004", "next")
	future.Scheduled = Optional("2026-12-04")
	done := fixture("T-0005", "done")
	done.Due = Optional("2026-11-20")
	high := fixture("T-0006", "inbox")
	high.Priority = "high"
	abandoned := fixture("T-0007", "abandon")
	abandoned.Due, abandoned.Scheduled, abandoned.FollowUp = Optional("2026-11-20"), Optional("2026-11-26"), Optional("2026-11-27")
	tasks := []Task{overdue, scheduled, waiting, future, done, high, abandoned}
	for view, want := range map[string][]string{
		"today": {"T-0001", "T-0002"}, "overdue": {"T-0001"}, "upcoming": {"T-0003"},
		"next": {"T-0001"}, "waiting": {"T-0003"}, "done": {"T-0005"}, "inbox": {"T-0006"},
		"abandon": {"T-0007"}, "someday": {},
		"all": {"T-0006", "T-0001", "T-0002", "T-0003", "T-0004"},
	} {
		if got := ids(Query(tasks, View{Kind: view}, Filter{}, "", Sort{}, today)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", view, got, want)
		}
	}
}

func TestClosedTaskFilters(t *testing.T) {
	today := time.Date(2026, 11, 26, 0, 0, 0, 0, time.Local)
	tasks := []Task{fixture("T-0001", "next"), fixture("T-0002", "done"), fixture("T-0003", "abandon")}
	for i := range tasks {
		tasks[i].Account, tasks[i].Tags = Optional("Example Lab"), []string{"demo"}
	}
	for _, view := range []View{{Kind: "all"}, {Kind: "category", Value: "other"}, {Kind: "account", Value: "Example Lab"}, {Kind: "tag", Value: "demo"}} {
		for _, tc := range []struct {
			name   string
			filter Filter
			want   []string
		}{
			{"active", Filter{}, []string{"T-0001"}},
			{"completed", Filter{IncludeDone: true}, []string{"T-0001", "T-0002"}},
			{"abandoned", Filter{IncludeAbandoned: true}, []string{"T-0001", "T-0003"}},
			{"both", Filter{IncludeDone: true, IncludeAbandoned: true}, []string{"T-0001", "T-0002", "T-0003"}},
			{"only abandoned", Filter{IncludeAbandoned: true, Statuses: []string{"abandon"}}, []string{"T-0003"}},
		} {
			t.Run(view.Kind+"/"+tc.name, func(t *testing.T) {
				if got := ids(Query(tasks, view, tc.filter, "", Sort{}, today)); !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			})
		}
	}
	abandoned := tasks[2]
	abandoned.Due, abandoned.Scheduled, abandoned.FollowUp = Optional("2026-11-25"), Optional("2026-11-26"), Optional("2026-11-27")
	for _, view := range []string{"today", "overdue", "upcoming", "next", "inbox", "waiting", "someday", "done"} {
		if Matches(abandoned, View{Kind: view}, Filter{IncludeDone: true, IncludeAbandoned: true}, "", today) {
			t.Errorf("abandoned task matched %s even with inclusion filters", view)
		}
	}
}

func TestFilterGroupAndSort(t *testing.T) {
	a, b, c := fixture("T-9999", "next"), fixture("T-10000", "next"), fixture("T-0003", "done")
	a.Notes, a.Tags, a.Due = "Review FOUNDRY 東京", []string{"first", "second"}, Optional("2026-11-26")
	b.Notes, b.Tags = "Foundry", []string{"another"}
	c.Notes, c.Tags = "Foundry", []string{"second"}
	today := time.Date(2026, 11, 26, 0, 0, 0, 0, time.Local)
	all := []Task{b, c, a}
	filter := Filter{IncludeDone: true, Statuses: []string{"next", "done"}, Tags: []string{"first", "second"}}
	results := Query(all, View{Kind: "all"}, filter, "foundry", Sort{Field: "id", Desc: true}, today)
	if got := ids(results); !reflect.DeepEqual(got, []string{"T-9999", "T-0003"}) {
		t.Fatalf("combined filters: %v", got)
	}
	filter.DateField, filter.DateCondition = "due", "today"
	if got := ids(Query(all, View{Kind: "all"}, filter, "東京", Sort{}, today)); !reflect.DeepEqual(got, []string{"T-9999"}) {
		t.Errorf("date and notes search: %v", got)
	}
	groups := GroupTasks(Query(all, View{Kind: "all"}, Filter{IncludeDone: true}, "", Sort{Field: "id"}, today),
		Grouping{Field: "tag", Tags: []string{"second", "first"}}, today)
	if len(groups) != 2 || groups[0].Label != "#second" || !reflect.DeepEqual(ids(groups[0].Tasks), []string{"T-0003", "T-9999"}) ||
		groups[1].Label != "Other / untagged" || !reflect.DeepEqual(ids(groups[1].Tasks), []string{"T-10000"}) {
		t.Fatalf("first match and within-group sorting: %#v", groups)
	}
	if got := ids(Query(all, View{Kind: "all"}, Filter{IncludeDone: true}, "", Sort{}, today)); !reflect.DeepEqual(got, []string{"T-9999", "T-0003", "T-10000"}) {
		t.Errorf("default sort including numeric IDs and null due date: %v", got)
	}
}

func TestTaskMutations(t *testing.T) {
	a := fixture("T-0001", "next")
	a.Due = Optional("2026-12-01")
	a.Subtasks = []Subtask{{Title: "Draft", Completed: true}}
	if a.Done() {
		t.Fatal("completed subtasks changed parent status")
	}

	a.Schedule(Optional("2026-11-27"))
	if a.Status != "scheduled" || Value(a.Due) != "2026-12-01" {
		t.Fatalf("schedule changed deadline or missed status: %#v", a)
	}
	a.Schedule(nil)
	if a.Status != "next" || a.Scheduled != nil {
		t.Fatalf("clearing schedule: %#v", a)
	}
	a.Status = "waiting"
	a.Schedule(Optional("2026-11-27"))
	if a.Status != "waiting" {
		t.Fatalf("scheduling a review changed waiting status: %s", a.Status)
	}
	a.ToggleDone()
	if !a.Done() {
		t.Fatal("not completed")
	}
	a.ToggleDone()
	if a.Status != "next" {
		t.Fatal("not reopened")
	}
}

func TestAbandonedTaskMutations(t *testing.T) {
	a := fixture("T-0001", "abandon")
	a.Due = Optional("2026-12-01")
	a.Subtasks = []Subtask{{Title: "Draft", Completed: true}}
	if err := a.Validate(); err != nil {
		t.Fatalf("abandon status rejected: %v", err)
	}
	if a.Done() {
		t.Fatal("abandoned task counted as completed")
	}
	a.Schedule(Optional("2026-11-27"))
	if a.Status != "abandon" {
		t.Fatal("scheduling reopened abandoned task")
	}
	a.Schedule(nil)
	if a.Status != "abandon" {
		t.Fatal("clearing schedule reopened abandoned task")
	}
	a.ToggleDone()
	if a.Status != "next" || Value(a.Due) != "2026-12-01" || !a.Subtasks[0].Completed {
		t.Fatalf("reopening lost task data or failed: %#v", a)
	}
	a.ToggleDone()
	if !a.Done() {
		t.Fatal("reopened task could not be completed")
	}
}
