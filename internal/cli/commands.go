package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/basshbj/tui-todo/internal/config"
	"github.com/basshbj/tui-todo/internal/storage"
	"github.com/basshbj/tui-todo/internal/task"
	"github.com/basshbj/tui-todo/internal/tui"
	"github.com/spf13/cobra"
)

func New() *cobra.Command {
	return newCommand(time.Now)
}

func newCommand(now func() time.Time) *cobra.Command {
	var file, configPath string
	var ascii bool
	var settings config.Config
	root := &cobra.Command{
		Use: "taskflow", Short: "Manage tasks in a shared YAML repository",
		Args: cobra.NoArgs, SilenceUsage: true, SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			var err error
			settings, err = config.Load(configPath, cmd.Flags().Changed("config"))
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("file") {
				if file == "" {
					return errors.New("--file requires a non-empty path")
				}
			} else if settings.File != "" {
				file = settings.File
			} else {
				file = "tasks.yaml"
			}
			if cmd.Flags().Changed("ascii") {
				settings.UI.ASCII = ascii
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			repo, err := storage.Open(file)
			if err != nil {
				return err
			}
			ui := settings.UI
			opts := tui.Options{ASCII: ui.ASCII, HideDetails: ui.HideDetails, GroupBy: ui.GroupBy, SortBy: ui.SortBy}
			_, err = tea.NewProgram(tui.New(repo, opts), tea.WithContext(cmd.Context()),
				tea.WithInput(cmd.InOrStdin()), tea.WithOutput(cmd.OutOrStdout()), tea.WithWindowSize(110, 28)).Run()
			return err
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&file, "file", "", "Path to tasks.yaml (default: ./tasks.yaml)")
	root.PersistentFlags().StringVar(&configPath, "config", "", "Path to an optional Taskflow config file")
	root.PersistentFlags().BoolVar(&ascii, "ascii", false, "Use ASCII interface indicators")
	root.AddCommand(&cobra.Command{Use: "init", Short: "Create a new, empty repository", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := storage.Init(file); err != nil {
				return err
			}
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "Initialized", file)
			return err
		}})
	root.AddCommand(&cobra.Command{Use: "validate", Short: "Check the repository schema", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			repo, err := storage.Open(file)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Valid repository: %d task(s)\n", len(repo.Tasks()))
			return err
		}})
	for _, command := range []struct{ name, view, summary string }{
		{"list", "all", "List tasks"}, {"today", "today", "List due, scheduled or follow-up tasks for today"},
		{"overdue", "overdue", "List unfinished tasks past their deadline"}, {"waiting", "waiting", "List tasks waiting for action"},
	} {
		root.AddCommand(queryCommand(command.name, command.summary, task.View{Kind: command.view}, &file, now))
	}
	var showFormat string
	show := &cobra.Command{Use: "show ID", Short: "Show all details for a task", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateFormat(showFormat); err != nil {
				return err
			}
			t, _, err := find(file, args[0])
			if err != nil {
				return err
			}
			if showFormat == "json" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(t)
			}
			return showTask(cmd.OutOrStdout(), t, showFormat == "markdown")
		}}
	show.Flags().StringVar(&showFormat, "format", "text", "Output format: text, json, markdown")
	root.AddCommand(show)
	root.AddCommand(&cobra.Command{Use: "done ID", Short: "Mark a task as completed", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			t, repo, err := find(file, args[0])
			if err != nil {
				return err
			}
			t.Status = "done"
			if _, err := repo.Put(t); err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "Completed", t.ID)
			return err
		}})
	return root
}

func queryCommand(name, summary string, view task.View, file *string, now func() time.Time) *cobra.Command {
	var format, search string
	var filter task.Filter
	cmd := &cobra.Command{Use: name, Short: summary, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := validateFormat(format); err != nil {
				return err
			}
			for _, status := range filter.Statuses {
				if !slices.Contains(task.Statuses, status) {
					return fmt.Errorf("invalid status %q (expected %s)", status, strings.Join(task.Statuses, ", "))
				}
			}
			if slices.Contains(filter.Statuses, "done") {
				filter.IncludeDone = true
			}
			if slices.Contains(filter.Statuses, "abandon") {
				filter.IncludeAbandoned = true
			}
			repo, err := storage.Open(*file)
			if err != nil {
				return err
			}
			today := now()
			tasks := task.Query(repo.Tasks(), view, filter, search, task.Sort{}, today)
			return listOutput(cmd.OutOrStdout(), tasks, format, today)
		}}
	cmd.Flags().StringVar(&format, "format", "text", "Output format: text, json, markdown")
	cmd.Flags().StringVar(&search, "search", "", "Case-insensitive search")
	if name == "list" {
		cmd.Flags().StringSliceVar(&filter.Statuses, "status", nil, "Only these statuses")
		cmd.Flags().StringArrayVar(&filter.Accounts, "account", nil, "Only these accounts (repeatable)")
		cmd.Flags().StringArrayVar(&filter.Tags, "tag", nil, "Only these tags (repeatable)")
		cmd.Flags().BoolVar(&filter.IncludeDone, "include-completed", false, "Include completed tasks")
		cmd.Flags().BoolVar(&filter.IncludeAbandoned, "include-abandoned", false, "Include abandoned tasks")
	}
	return cmd
}

func validateFormat(format string) error {
	if !slices.Contains([]string{"text", "json", "markdown"}, format) {
		return fmt.Errorf("invalid output format %q (expected text, json, or markdown)", format)
	}
	return nil
}

func find(path, id string) (task.Task, *storage.Repository, error) {
	repo, err := storage.Open(path)
	if err != nil {
		return task.Task{}, nil, err
	}
	t, ok := repo.Find(id)
	if !ok {
		return task.Task{}, nil, fmt.Errorf("task %s not found", id)
	}
	return t, repo, nil
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

var markdownEscape = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", "\\*", "_", "\\_",
	"[", "\\[", "]", "\\]", "<", "&lt;", ">", "&gt;", "|", "\\|")

func listOutput(w io.Writer, tasks []task.Task, format string, now time.Time) error {
	if format == "json" {
		return json.NewEncoder(w).Encode(tasks)
	}
	var out strings.Builder
	if len(tasks) == 0 {
		out.WriteString("No matching tasks.\n")
	}
	for _, t := range tasks {
		var dates []string
		for _, date := range []struct {
			label string
			value *string
		}{{"due", t.Due}, {"scheduled", t.Scheduled}, {"follow-up", t.FollowUp}} {
			if date.value != nil {
				label := date.label
				if label == "follow-up" && t.Status == "waiting" && *date.value < now.Format(task.DateLayout) {
					label = "overdue follow-up"
				}
				dates = append(dates, label+" "+*date.value)
			}
		}
		if t.Status == "waiting" && t.FollowUp == nil {
			dates = append(dates, "no follow-up")
		}
		suffix := ""
		if len(dates) > 0 {
			suffix = " (" + strings.Join(dates, "; ") + ")"
		}
		if format == "markdown" {
			fmt.Fprintf(&out, "- `%s` **%s** [%s, %s]%s\n", t.ID, markdownEscape.Replace(printable(t.Title)), t.Status, t.Priority, suffix)
		} else {
			fmt.Fprintf(&out, "%s  %-9s  %-6s  %s%s\n", t.ID, t.Status, t.Priority, printable(t.Title), suffix)
		}
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func showTask(w io.Writer, t task.Task, markdown bool) error {
	var out strings.Builder
	if markdown {
		out.WriteString("## ")
	}
	format := func(s string) string {
		if markdown {
			return markdownEscape.Replace(printable(s))
		}
		return printable(s)
	}
	fmt.Fprintf(&out, "%s  %s\n\n", t.ID, format(t.Title))
	for _, field := range []struct{ label, value string }{
		{"Category", t.Category}, {"Status", t.Status}, {"Priority", t.Priority}, {"Account", task.Value(t.Account)},
		{"Due", task.Value(t.Due)}, {"Scheduled", task.Value(t.Scheduled)}, {"Follow-up", task.Value(t.FollowUp)},
		{"Tags", strings.Join(t.Tags, ", ")},
	} {
		value := field.value
		if value == "" {
			value = "None"
		}
		if markdown {
			out.WriteString("- ")
		}
		fmt.Fprintf(&out, "%s: %s\n", field.label, format(value))
	}
	if len(t.Subtasks) > 0 {
		out.WriteString("\nSubtasks:\n")
		for _, sub := range t.Subtasks {
			mark := "[ ]"
			if sub.Completed {
				mark = "[x]"
			}
			fmt.Fprintf(&out, "- %s %s\n", mark, format(sub.Title))
		}
	}
	if t.Notes != "" {
		out.WriteString("\nNotes:\n")
		for line := range strings.SplitSeq(strings.TrimSuffix(t.Notes, "\n"), "\n") {
			fmt.Fprintln(&out, "    "+format(line))
		}
	}
	if len(t.Sources) > 0 {
		out.WriteString("\nSources:\n")
		for _, source := range t.Sources {
			fmt.Fprintln(&out, "- "+format(source))
		}
	}
	_, err := io.WriteString(w, out.String())
	return err
}
