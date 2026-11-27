package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/basshbj/tui-todo/internal/task"
	"go.yaml.in/yaml/v3"
)

type Config struct {
	File string `yaml:"file"`
	UI   UI     `yaml:"ui"`
}

type UI struct {
	ASCII       bool   `yaml:"ascii"`
	HideDetails bool   `yaml:"hide_details"`
	GroupBy     string `yaml:"group_by"`
	SortBy      string `yaml:"sort_by"`
}

func Load(path string, explicit bool) (Config, error) {
	if !explicit {
		dir, err := os.UserConfigDir()
		if err != nil {
			return Config{}, fmt.Errorf("locate user config directory: %w", err)
		}
		path = filepath.Join(dir, "taskflow", "config.yaml")
	} else if path == "" {
		return Config{}, errors.New("--config requires a non-empty path")
	}
	raw, err := os.ReadFile(path)
	if !explicit && errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	config, err := parse(raw)
	if err != nil {
		return Config{}, fmt.Errorf("invalid config %s: %w", path, err)
	}
	if config.File != "" && !filepath.IsAbs(config.File) {
		config.File = filepath.Join(filepath.Dir(path), config.File)
	}
	return config, nil
}

func parse(raw []byte) (Config, error) {
	var config Config
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil {
		return Config{}, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return Config{}, err
		}
		return Config{}, errors.New("expected a single YAML document")
	}
	if value := config.UI.GroupBy; value != "" && !slices.Contains(task.GroupFields, value) {
		return Config{}, fmt.Errorf("unsupported group_by %q", value)
	}
	if value := config.UI.SortBy; value != "" && !slices.Contains(task.SortFields, value) {
		return Config{}, fmt.Errorf("unsupported sort_by %q", value)
	}
	return config, nil
}
