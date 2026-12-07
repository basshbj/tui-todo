package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/basshbj/tui-todo/internal/storage"
	"github.com/basshbj/tui-todo/internal/task"
)

type screenWriter struct {
	ready chan struct{}
}

func (w screenWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("Today")) {
		select {
		case w.ready <- struct{}{}:
		default:
		}
	}
	return len(p), nil
}

func TestTUIRendersAndQuits(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yaml")
	path := filepath.Join(dir, "tasks.yaml")
	for name, data := range map[string]string{path: "version: 1\ntasks: []\n", config: "file: tasks.yaml\n"} {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	ready := make(chan struct{}, 1)
	cmd := New()
	cmd.SetArgs([]string{"--config", config})
	cmd.SetIn(r)
	cmd.SetOut(screenWriter{ready})
	go func() {
		select {
		case <-ready:
			_, _ = io.WriteString(w, "q")
		case <-ctx.Done():
		}
	}()
	if err := cmd.ExecuteContext(ctx); err != nil {
		t.Fatalf("TUI didn't render Today and quit via q: %v", err)
	}
}

func TestCLIQueriesAndMutation(t *testing.T) {
	dir := t.TempDir()
	input := `version: 1
tasks:
  - id: T-0001
    title: 東京 for today
    category: customer
    account: Fictional Lab
    status: next
    priority: high
    scheduled: "2026-11-25"
    tags: [demo]
  - id: T-0002
    title: Wait for reply
    category: other
    status: waiting
    priority: low
`
	path := filepath.Join(dir, "tasks.yaml")
	config := filepath.Join(dir, "config.yaml")
	for name, data := range map[string]string{path: input, config: "file: tasks.yaml\nui:\n  ascii: true\n"} {
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}

	}
	now := func() time.Time { return time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local) }
	run := func(args ...string) (string, error) {
		var output bytes.Buffer
		cmd := newCommand(now)
		cmd.SetOut(&output)
		cmd.SetArgs(append(args, "--config", config))
		err := cmd.Execute()
		return output.String(), err
	}
	for _, args := range [][]string{
		{"today", "--format", "json"},
		{"list", "--status", "next", "--account", "Fictional Lab", "--tag", "demo", "--format", "json"},
	} {
		got, err := run(args...)
		var list []task.Task
		if err != nil || json.Unmarshal([]byte(got), &list) != nil || len(list) != 1 ||
			list[0].ID != "T-0001" || list[0].Due != nil || strings.ContainsRune(got, '\x1b') {
			t.Fatalf("query %v: %q, %v", args, got, err)
		}
	}
	if out, err := run("waiting", "--format", "markdown"); err != nil || !strings.Contains(out, "(no follow-up)") {
		t.Fatalf("waiting: %q, %v", out, err)
	}
	if _, err := run("done", "T-0001"); err != nil {
		t.Fatal(err)
	}
	if out, err := run("today", "--format", "json"); err != nil || strings.TrimSpace(out) != "[]" {
		t.Fatalf("empty JSON: %q, %v", out, err)
	}
	if out, err := run("show", "T-0001", "--format", "json"); err != nil || !strings.Contains(out, `"status":"done"`) {
		t.Fatalf("persisted status: %q, %v", out, err)
	}
	if _, err := run("--file", filepath.Join(dir, "missing.yaml"), "validate"); err == nil || !strings.Contains(err.Error(), "taskflow init") {
		t.Fatalf("--file did not take precedence over config: %v", err)
	}
}

func TestCLIAbandonedQueries(t *testing.T) {
	dir := t.TempDir()
	path, config := filepath.Join(dir, "tasks.yaml"), filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(config, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := storage.Init(path); err != nil {
		t.Fatal(err)
	}
	repo, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"next", "done", "abandon"} {
		draft := task.New()
		draft.Title, draft.Status, draft.Due = status+" task", status, task.Optional("2026-11-25")
		if _, err := repo.Put(draft); err != nil {
			t.Fatal(err)
		}
	}
	now := func() time.Time { return time.Date(2026, 11, 26, 12, 0, 0, 0, time.Local) }
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"list"}, []string{"next"}},
		{[]string{"list", "--status", "abandon"}, []string{"abandon"}},
		{[]string{"list", "--include-abandoned"}, []string{"next", "abandon"}},
		{[]string{"list", "--include-completed"}, []string{"next", "done"}},
		{[]string{"list", "--include-abandoned", "--include-completed"}, []string{"next", "done", "abandon"}},
		{[]string{"list", "--status", "done,abandon"}, []string{"done", "abandon"}},
		{[]string{"today"}, []string{"next"}},
		{[]string{"overdue"}, []string{"next"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var out bytes.Buffer
			cmd := newCommand(now)
			cmd.SetOut(&out)
			cmd.SetArgs(append(tc.args, "--file", path, "--config", config, "--format", "json"))
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			var tasks []task.Task
			if err := json.Unmarshal(out.Bytes(), &tasks); err != nil {
				t.Fatalf("invalid JSON %q: %v", out.String(), err)
			}
			if len(tasks) != len(tc.want) {
				t.Fatalf("got %v, want statuses %v", tasks, tc.want)
			}
			for i, status := range tc.want {
				if tasks[i].Status != status {
					t.Fatalf("got status %q at %d, want %q", tasks[i].Status, i, status)
				}
			}
		})
	}
}
