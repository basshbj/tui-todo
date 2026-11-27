package storage

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/basshbj/tui-todo/internal/task"
)

const sample = `# repository comment
version: 1
tasks:
  - id: T-0001
    title: "東京: prepare workshop"
    category: customer
    account: さくら研究所
    status: next
    priority: high
    due: '2026-12-01'
    scheduled: null
    follow_up: null
    tags: [foundry, 日本語]
    notes: |
      Line one.
      Line two.
    sources: [notes/example.md]
    subtasks:
      - title: Review original
        completed: false
  - id: T-0100
    title: Historical task # leave this comment
    category: other
    status: done
    priority: none
`

func openFixture(t *testing.T) (*Repository, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tasks.yaml")
	write(t, path, sample)
	repo, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return repo, path
}

func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRoundTripAndUndo(t *testing.T) {
	repo, path := openFixture(t)
	original, _ := repo.Find("T-0001")
	todo := original.Clone()
	todo.Subtasks[0].Completed = true
	todo.Scheduled = task.Optional("2026-11-30")
	if _, err := repo.Put(todo); err != nil {
		t.Fatal(err)
	}
	raw := read(t, path)
	if !strings.Contains(raw, `scheduled: "2026-11-30"`) || !strings.Contains(raw, "Historical task # leave this comment") ||
		!strings.Contains(raw, "notes: |") || !strings.Contains(raw, "due: '2026-12-01'") {
		t.Fatalf("lost scalar style, comments or layout:\n%s", raw)
	}
	reloaded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := reloaded.Find(todo.ID)
	if !reflect.DeepEqual(got, todo) || got.Done() {
		t.Fatalf("round trip lost task data: %+v", got)
	}
	if backup := read(t, path+".bak"); backup != sample {
		t.Fatalf("backup was not exact pre-save data: %s", backup)
	}
	if _, err := repo.Undo(); err != nil || read(t, path) != sample {
		t.Fatalf("undo did not restore exact input: %v", err)
	}
}

func TestCreateUsesLargestIDAndUndoRetainsIt(t *testing.T) {
	repo, _ := openFixture(t)
	draft := task.New()
	draft.Title = "New"
	first, err := repo.Put(draft)
	if err != nil || first.ID != "T-0101" {
		t.Fatalf("creation: %s, %v", first.ID, err)
	}
	if _, err := repo.Undo(); err != nil {
		t.Fatal(err)
	}
	archived, ok := repo.Find(first.ID)
	if !ok || !archived.Done() {
		t.Fatal("undo creation did not retain ID in Completed")
	}
	second, err := repo.Put(draft)
	if err != nil || second.ID != "T-0102" {
		t.Fatalf("reused ID: %s, %v", second.ID, err)
	}
}

func TestInvalidYAML(t *testing.T) {
	for name, tc := range map[string][3]string{
		"version":   {"version: 1", "version: 2", "unsupported schema version"},
		"duplicate": {"T-0100", "T-0001", "duplicate task ID"},
		"status":    {"status: next", "status: active", "invalid status"},
		"priority":  {"priority: high", "priority: urgent", "invalid priority"},
		"date":      {"2026-12-01", "2026-02-30", "invalid date"},
		"date type": {"'2026-12-01'", "2026-12-01", "quote non-null dates"},
		"unknown":   {"    priority: high", "    priority: high\n    extra: true", "field extra not found"},
		"nested":    {"        completed: false", "        completed: false\n        owner: unknown", "field owner not found"},
		"trailing":  {"priority: none\n", "priority: none\n---\ntasks: []\n", "single YAML document"},
		"null task": {"tasks:\n", "tasks:\n  - null\n", "each task must be a YAML mapping"},
		"null sub":  {"    subtasks:\n", "    subtasks:\n      - null\n", "each subtask must be a YAML mapping"},
	} {
		t.Run(name, func(t *testing.T) {
			input := strings.Replace(sample, tc[0], tc[1], 1)
			if _, err := decode([]byte(input)); err == nil || !strings.Contains(err.Error(), tc[2]) {
				t.Fatalf("expected %q, got %v", tc[2], err)
			}
		})
	}
}

func TestSourcePathsStayInsideRepository(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "workspace")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tasks.yaml")
	inside := filepath.Join(dir, "東京 workshop.md")
	write(t, inside, "fictional notes")
	write(t, filepath.Join(root, "outside.md"), "")
	expected, err := filepath.EvalSymlinks(inside)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := sourcePath(path, "東京 workshop.md"); err != nil || got != expected {
		t.Fatalf("valid source: %q, %v", got, err)
	}
	for _, source := range []string{`..\outside.md`, inside, "C:outside.md", ".", "missing.md", "https://example.com"} {
		if _, err := sourcePath(path, source); err == nil {
			t.Errorf("accepted invalid source %q", source)
		}
	}
	if err := os.Symlink(filepath.Join(root, "outside.md"), filepath.Join(dir, "link.md")); err == nil {
		if _, err := sourcePath(path, "link.md"); err == nil {
			t.Error("accepted a symlink escaping repository")
		}
	}
}

func TestExternalChangeAndBackupFailureLeaveOriginalIntact(t *testing.T) {
	repo, path := openFixture(t)
	todo, _ := repo.Find("T-0001")
	todo.ToggleDone()
	if err := os.Mkdir(path+".bak", 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Put(todo); err == nil || read(t, path) != sample {
		t.Fatalf("backup failure should abort save: %v", err)
	}
	if after, _ := repo.Find(todo.ID); after.Done() {
		t.Fatal("failed save updated memory")
	}
	if err := os.Remove(path + ".bak"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Put(todo); err != nil {
		t.Fatal(err)
	}
	external := strings.Replace(read(t, path), "Historical task", "External edit", 1)
	write(t, path, external)
	if changed, err := repo.Changed(); !changed || err != nil {
		t.Fatalf("external write not detected: %v, %v", changed, err)
	}
	if _, err := repo.Undo(); !errors.Is(err, ErrConflict) {
		t.Fatalf("undo should report conflict: %v", err)
	}
	todo.Status = "waiting"
	if _, err := repo.Put(todo); !errors.Is(err, ErrConflict) || read(t, path) != external {
		t.Fatalf("stale save overwrote external edit: %v", err)
	}
	if err := repo.Reload(); err != nil {
		t.Fatal(err)
	}
	if loaded, _ := repo.Find("T-0100"); loaded.Title != "External edit" {
		t.Fatal("reload missed external edit")
	}
}

func TestInitNeverOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.yaml")
	if _, err := Open(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing repository: %v", err)
	}
	if err := Init(path); err != nil {
		t.Fatal(err)
	}
	if err := Init(path); err == nil || read(t, path) != "version: 1\ntasks: []\n" {
		t.Fatalf("second init should not overwrite: %v", err)
	}
}
