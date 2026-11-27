package storage

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func OpenSource(repository, source string) error {
	file, err := sourcePath(repository, source)
	if err != nil {
		return err
	}
	code, err := exec.LookPath("code")
	if err != nil {
		return errors.New("VS Code's `code` command was not found on PATH")
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(code), ".exe") {
		// Run the installed executable instead of passing an untrusted path through cmd.exe.
		code = filepath.Join(filepath.Dir(code), "..", "Code.exe")
		if _, err := os.Stat(code); err != nil {
			return fmt.Errorf("could not find Code.exe beside the VS Code command: %w", err)
		}
	}
	if err := exec.Command(code, "--", file).Run(); err != nil {
		return fmt.Errorf("launch VS Code: %w", err)
	}
	return nil
}

func sourcePath(repository, source string) (string, error) {
	if source == "" || strings.ContainsRune(source, 0) || strings.Contains(source, ":") {
		return "", errors.New("source must be a relative local file path")
	}
	// Markdown repositories may use either separator even when opened on another OS.
	clean := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(source, `\`, "/")))
	if !filepath.IsLocal(clean) || clean == "." {
		return "", errors.New("source path must stay inside the repository directory")
	}
	base, err := filepath.EvalSymlinks(filepath.Dir(repository))
	if err != nil {
		return "", fmt.Errorf("resolve repository directory: %w", err)
	}
	path, err := filepath.EvalSymlinks(filepath.Join(base, clean))
	if err != nil {
		return "", fmt.Errorf("resolve source: %w", err)
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("source resolves outside the repository directory")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("source is not a regular file")
	}
	return path, nil
}
