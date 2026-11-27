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
	tasks := []Task{overdue, scheduled, waiting, future, done, high}
	for view, want := range map[string][]string{
		"today": {"T-0001", "T-0002"}, "overdue": {"T-0001"}, "upcoming": {"T-0003"},
		"next": {"T-0001"}, "waiting": {"T-0003"}, "done": {"T-0005"}, "inbox": {"T-0006"},
	} {
		if got := ids(Query(tasks, View{Kind: view}, Filter{}, "", Sort{}, today)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", view, got, want)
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
