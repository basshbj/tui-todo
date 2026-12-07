package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/basshbj/tui-todo/internal/storage"
	"github.com/basshbj/tui-todo/internal/task"
	"github.com/charmbracelet/x/ansi"
)

var testDay = time.Date(2026, 11, 26, 1, 0, 0, 0, time.Local)

func testModel(t *testing.T) *model {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tasks.yaml")
	if err := storage.Init(path); err != nil {
		t.Fatal(err)
	}
	repo, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	draft := task.New()
	draft.Title = "さくら研究所: 日本語ワークショップ"
	draft.Due = task.Optional("2026-11-26")
	draft.Notes = strings.Repeat("A fictional demo note.\n", 130)
	if _, err := repo.Put(draft); err != nil {
		t.Fatal(err)
	}
	return newModel(repo, Options{}, func() time.Time { return testDay })
}

func key(m *model, code rune, text string, mod tea.KeyMod) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: code, Text: text, Mod: mod}))
	return cmd
}

func TestUnicodeLayoutResizes(t *testing.T) {
	m := testModel(t)
	if got := m.clip("東京わ", 5); got != "東京…" || ansi.StringWidth(got) != 5 {
		t.Fatalf("wide characters split incorrectly: %q", got)
	}
	if got := m.clip("e\u0301x東京", 2); got != "e\u0301…" {
		t.Fatalf("combining grapheme split incorrectly: %q", got)
	}
	for _, size := range []struct{ w, h, panels int }{{128, 32, 3}, {80, 23, 2}, {42, 14, 1}, {24, 10, 1}} {
		m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		panels := m.layout()
		n := 0
		for _, w := range []int{panels.nav, panels.list, panels.details} {
			if w > 0 {
				n++
			}
		}
		if n != size.panels {
			t.Fatalf("width %d: got %d panels", size.w, n)
		}
		for _, overlay := range []bool{false, true} {
			if overlay {
				m.edit(m.currentRow().task)
			}
			view := m.render()
			lines := strings.Split(view, "\n")
			if len(lines) != size.h {
				t.Fatalf("%dx%d overlay=%v: rendered %d lines", size.w, size.h, overlay, len(lines))
			}
			for _, line := range lines {
				if width := ansi.StringWidth(line); width > size.w {
					t.Fatalf("%dx%d overlay=%v: line is %d columns: %q", size.w, size.h, overlay, width, ansi.Strip(line))
				}
			}
			if !overlay && !strings.Contains(view, "さくら") {
				t.Fatalf("width %d: missing Japanese title: %s", size.w, ansi.Strip(view))
			}
			m.dialog = nil
		}
	}
}

func TestEditorGuardsDraftsAndPreservesLongNotes(t *testing.T) {
	m := testModel(t)
	key(m, 'e', "e", 0)
	if m.dialog == nil || strings.Count(m.dialog.fields[9].value(), "\n") != 130 {
		t.Fatal("editor did not load all note lines")
	}
	key(m, 'q', "q", 0)
	if !strings.Contains(m.dialog.fields[0].value(), "q") {
		t.Fatal("typing q did not stay in editor")
	}
	original := m.repo.Tasks()[0]
	disk, err := os.ReadFile(m.repo.Path())
	if err != nil {
		t.Fatal(err)
	}
	external := strings.Replace(string(disk), original.Title, "External update", 1)
	if err := os.WriteFile(m.repo.Path(), []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	m.updateDisk()
	if !m.external || m.repo.Tasks()[0].Title != original.Title || !m.dialog.dirty() {
		t.Fatal("polling discarded draft or did not surface conflict")
	}
	key(m, 's', "", tea.ModCtrl)
	if !m.failure || m.dialog == nil || !strings.Contains(m.message, "changed on disk") {
		t.Fatalf("stale edit not blocked: %s", m.message)
	}
	key(m, 'r', "", tea.ModCtrl)
	if m.dialog.confirm == nil {
		t.Fatal("reload did not confirm discarding draft")
	}
	key(m, tea.KeyEnter, "", 0)
	if m.dialog != nil || m.external || m.repo.Tasks()[0].Title != "External update" {
		t.Fatalf("confirmed reload failed: %s", m.message)
	}
}

func TestTaskKeysCreateCompleteAndReopen(t *testing.T) {
	m := testModel(t)
	key(m, 'n', "n", 0)
	m.Update(tea.PasteMsg{Content: "Write a fictional recap"})
	key(m, 's', "", tea.ModCtrl)
	if len(m.repo.Tasks()) != 2 || m.dialog != nil {
		t.Fatalf("could not create task: %s", m.message)
	}
	m.selectView(smartViews[2])
	for m.currentRow().id != "T-0002" && m.rowIndex+1 < len(m.rows) {
		key(m, 'j', "j", 0)
	}
	key(m, tea.KeySpace, " ", 0)
	if updated, _ := m.repo.Find("T-0002"); !updated.Done() {
		t.Fatalf("Space did not complete selected task: %s", m.message)
	}
	m.selectView(smartViews[len(smartViews)-1])
	key(m, tea.KeySpace, " ", 0)
	if updated, _ := m.repo.Find("T-0002"); updated.Status != "next" {
		t.Fatal("Space did not reopen completed task to next")
	}
}

func TestAbandonStatusPersistsAndReopens(t *testing.T) {
	m := testModel(t)
	m.options.ASCII = true
	key(m, 'm', "m", 0)
	if m.dialog == nil {
		t.Fatal("status menu did not open")
	}
	index := slices.IndexFunc(m.dialog.menu, func(item menuItem) bool { return item.label == "abandon" })
	if index < 0 {
		t.Fatal("abandon missing from status menu")
	}
	for m.dialog.index < index {
		key(m, tea.KeyDown, "", 0)
	}
	key(m, tea.KeyEnter, "", 0)
	if m.dialog != nil || m.failure || len(m.rows) != 0 {
		t.Fatalf("abandoned task not saved or still in Today: %s", m.message)
	}
	reloaded, err := storage.Open(m.repo.Path())
	if err != nil {
		t.Fatal(err)
	}
	abandoned, ok := reloaded.Find("T-0001")
	if !ok || abandoned.Status != "abandon" || abandoned.Done() {
		t.Fatalf("abandoned task not persisted distinctly: %#v", abandoned)
	}
	for _, row := range m.nav {
		if row.key == "abandon" && row.count != 1 ||
			(row.key == "all" || row.key == "done" || row.view.Kind == "category") && row.count != 0 {
			t.Fatalf("incorrect navigation count: %#v", row)
		}
	}
	view := slices.IndexFunc(m.nav, func(row navRow) bool { return row.key == "abandon" })
	if view < 0 {
		t.Fatal("Abandoned view missing")
	}
	m.selectView(m.nav[view])
	if m.currentRow().id != abandoned.ID || !strings.Contains(ansi.Strip(m.taskLine(abandoned, 62, "", false)), "[-]") {
		t.Fatal("Abandoned view did not display task with its distinct indicator")
	}
	all := slices.IndexFunc(smartViews, func(row navRow) bool { return row.key == "all" })
	m.selectView(smartViews[all])
	key(m, 'f', "f", 0)
	m.dialog.fields[8].choice = 1
	key(m, 's', "", tea.ModCtrl)
	if !m.filter.IncludeAbandoned || m.currentRow().id != abandoned.ID || !strings.Contains(describeFilter(m.filter, true), "+abandoned") {
		t.Fatal("include-abandoned filter did not restore task to All tasks")
	}
	for _, row := range m.nav {
		if (row.key == "all" || row.view.Kind == "category") && row.count != 1 {
			t.Fatalf("filter did not update navigation count: %#v", row)
		}
	}
	key(m, tea.KeySpace, " ", 0)
	reopened, _ := m.repo.Find(abandoned.ID)
	if reopened.Status != "next" || reopened.Notes != abandoned.Notes || !reflect.DeepEqual(reopened.Due, abandoned.Due) {
		t.Fatalf("Space did not reopen while preserving data: %#v", reopened)
	}
	key(m, 'u', "u", 0)
	if restored, _ := m.repo.Find(abandoned.ID); restored.Status != "abandon" {
		t.Fatal("undo did not restore abandon status")
	}
}

func TestQuickAddQuotesAndExplicitDates(t *testing.T) {
	draft, err := parseQuickAdd(task.New(),
		`Don't move on Friday !9 #"demo prep" @"さくら 研究所" !2 due:tomorrow schedule:today "followup:later"`, testDay)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Title != "Don't move on Friday !9 followup:later" || !reflect.DeepEqual(draft.Tags, []string{"demo prep"}) ||
		task.Value(draft.Account) != "さくら 研究所" || draft.Priority != "medium" || draft.Status != "scheduled" ||
		task.Value(draft.Due) != "2026-11-27" || task.Value(draft.Scheduled) != "2026-11-26" || draft.FollowUp != nil {
		t.Fatalf("quick add misparsed: %#v", draft)
	}
	for _, input := range []string{`#"only a tag"`, `title @"oops`, "title due:yesterday"} {
		if _, err := parseQuickAdd(task.New(), input, testDay); err == nil {
			t.Errorf("invalid quick add accepted: %s", input)
		}
	}
}
