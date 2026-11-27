package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"

	"github.com/basshbj/tui-todo/internal/task"
	"go.yaml.in/yaml/v3"
)

type document struct {
	root *yaml.Node
	data task.Repository
}

func decode(raw []byte) (document, error) {
	var root yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&root); err != nil {
		return document{}, fmt.Errorf("read YAML: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		if err != nil {
			return document{}, fmt.Errorf("read trailing YAML: %w", err)
		}
		return document{}, errors.New("expected a single YAML document")
	}
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return document{}, errors.New("repository must be a YAML mapping")
	}
	if err := validateNodes(&root); err != nil {
		return document{}, err
	}
	version := field(root.Content[0], "version")
	if version == nil || version.Tag != "!!int" {
		return document{}, errors.New("version must be an integer")
	}
	tasks := field(root.Content[0], "tasks")
	if tasks == nil || tasks.Kind != yaml.SequenceNode {
		return document{}, errors.New("tasks must be a YAML sequence (use [] for an empty repository)")
	}
	dec = yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var data task.Repository
	if err := dec.Decode(&data); err != nil {
		return document{}, fmt.Errorf("incompatible schema (unknown fields are not writable): %w", err)
	}
	if err := data.Validate(); err != nil {
		return document{}, err
	}
	if err := validateTasks(tasks); err != nil {
		return document{}, err
	}
	return document{&root, data}, nil
}

func validateNodes(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Anchor != "" || n.Tag == "!!merge" || n.Style&yaml.TaggedStyle != 0 {
		return fmt.Errorf("line %d: YAML aliases, anchors, merge keys and explicit tags are not supported", n.Line)
	}
	for _, child := range n.Content {
		if err := validateNodes(child); err != nil {
			return err
		}
	}
	return nil
}

func validateTasks(tasks *yaml.Node) error {
	for _, t := range tasks.Content {
		if t.Kind != yaml.MappingNode {
			return fmt.Errorf("line %d: each task must be a YAML mapping", t.Line)
		}
		for i := 0; i < len(t.Content); i += 2 {
			key, value := t.Content[i].Value, t.Content[i+1]
			switch key {
			case "account", "due", "scheduled", "follow_up":
				if value.Tag == "!!null" {
					continue
				}
				fallthrough
			case "id", "title", "category", "status", "priority", "notes":
				if value.Tag != "!!str" {
					return fmt.Errorf("line %d: %s must be a string (quote non-null dates)", value.Line, key)
				}
			case "tags", "sources":
				for _, item := range value.Content {
					if item.Tag != "!!str" {
						return fmt.Errorf("line %d: %s entries must be strings", item.Line, key)
					}
				}
			case "subtasks":
				for _, sub := range value.Content {
					if sub.Kind != yaml.MappingNode {
						return fmt.Errorf("line %d: each subtask must be a YAML mapping", sub.Line)
					}
					if title := field(sub, "title"); title != nil && title.Tag != "!!str" {
						return fmt.Errorf("line %d: subtask title must be a string", title.Line)
					}
					if done := field(sub, "completed"); done != nil && done.Tag != "!!bool" {
						return fmt.Errorf("line %d: subtask completed must be a boolean", done.Line)
					}
				}
			}
		}
	}
	return nil
}

func field(n *yaml.Node, name string) *yaml.Node {
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			if n.Content[i].Value == name {
				return n.Content[i+1]
			}
		}
	}
	return nil
}

func encodeTask(t task.Task) (*yaml.Node, error) {
	var node yaml.Node
	if err := node.Encode(t); err != nil {
		return nil, err
	}
	for _, key := range []string{"due", "scheduled", "follow_up"} {
		if value := field(&node, key); value.Tag == "!!str" {
			value.Style = yaml.DoubleQuotedStyle
		}
	}
	return &node, nil
}

func (d document) put(t task.Task) ([]byte, error) {
	next, err := encodeTask(t)
	if err != nil {
		return nil, err
	}
	tasks := field(d.root.Content[0], "tasks")
	index := slices.IndexFunc(d.data.Tasks, func(old task.Task) bool { return old.ID == t.ID })
	if index < 0 {
		tasks.Content = append(tasks.Content, next)
		if len(tasks.Content) == 1 {
			tasks.Style = 0
		}
	} else {
		previous, err := encodeTask(d.data.Tasks[index])
		if err != nil {
			return nil, err
		}
		current := tasks.Content[index]
		for i := 0; i < len(next.Content); i += 2 {
			key, value := next.Content[i], next.Content[i+1]
			if reflect.DeepEqual(field(previous, key.Value), value) {
				continue
			}
			if old := field(current, key.Value); old != nil {
				style := old.Style
				if value.Tag != old.Tag || value.Kind != old.Kind || key.Value == "notes" {
					style = value.Style
				}
				if isDate(key.Value) {
					style = value.Style
				}
				value.Style = style
				value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
				*old = *value
			} else {
				current.Content = append(current.Content, key, value)
			}
		}
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(d.root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func isDate(key string) bool {
	return key == "due" || key == "scheduled" || key == "follow_up"
}
