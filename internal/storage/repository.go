package storage

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/basshbj/tui-todo/internal/task"
)

var ErrConflict = errors.New("repository changed on disk; reload before saving")

type Repository struct {
	path string
	raw  []byte
	hash [sha256.Size]byte
	data task.Repository
	undo *mutation
}

type mutation struct {
	before    []byte
	createdID string
}

func Open(path string) (*Repository, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	r := &Repository{path: path}
	if err := r.Reload(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Repository) Path() string { return r.path }

func (r *Repository) Tasks() []task.Task {
	tasks := make([]task.Task, 0, len(r.data.Tasks))
	for _, t := range r.data.Tasks {
		tasks = append(tasks, t.Clone())
	}
	return tasks
}

func (r *Repository) Find(id string) (task.Task, bool) {
	i := slices.IndexFunc(r.data.Tasks, func(t task.Task) bool { return t.ID == id })
	if i < 0 {
		return task.Task{}, false
	}
	return r.data.Tasks[i].Clone(), true
}

func (r *Repository) Reload() error {
	raw, _, err := readRegular(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w; use taskflow init to create a repository", err)
	}
	if err != nil {
		return err
	}
	if r.raw != nil && sha256.Sum256(raw) == r.hash {
		return nil
	}
	doc, err := decode(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", r.path, err)
	}
	r.set(raw, doc.data)
	r.undo = nil
	return nil
}

func (r *Repository) set(raw []byte, data task.Repository) {
	r.raw, r.hash, r.data = raw, sha256.Sum256(raw), data
}

func (r *Repository) Changed() (bool, error) {
	raw, _, err := readRegular(r.path)
	if err != nil {
		return true, err
	}
	return sha256.Sum256(raw) != r.hash, nil
}

func (r *Repository) Put(t task.Task) (task.Task, error) {
	created := t.ID == ""
	if created {
		id, err := r.data.NextID()
		if err != nil {
			return task.Task{}, err
		}
		t.ID = id
	} else if old, ok := r.Find(t.ID); !ok {
		return task.Task{}, fmt.Errorf("task %s not found", t.ID)
	} else if reflect.DeepEqual(old, t) {
		return t, nil
	}
	if err := t.Validate(); err != nil {
		return task.Task{}, err
	}
	if old, _ := r.Find(t.ID); created || old.Status != t.Status || task.Value(old.Scheduled) != task.Value(t.Scheduled) {
		if err := t.ValidateSchedule(); err != nil {
			return task.Task{}, err
		}
	}
	doc, err := decode(r.raw)
	if err != nil {
		return task.Task{}, err
	}
	raw, err := doc.put(t)
	if err != nil {
		return task.Task{}, fmt.Errorf("serialize task %s: %w", t.ID, err)
	}
	previous := r.raw
	if err := r.save(raw); err != nil {
		return task.Task{}, err
	}
	r.undo = &mutation{before: previous}
	if created {
		r.undo.createdID = t.ID
	}
	return t, nil
}

func (r *Repository) Undo() (string, error) {
	if r.undo == nil {
		return "", errors.New("no mutation to undo")
	}
	if r.undo.createdID != "" {
		t, _ := r.Find(r.undo.createdID)
		t.Status = "done"
		doc, err := decode(r.raw)
		if err != nil {
			return "", err
		}
		raw, err := doc.put(t)
		if err != nil {
			return "", err
		}
		if err := r.save(raw); err != nil {
			return "", err
		}
		r.undo = nil
		return "Creation undone: " + t.ID + " retained in Completed", nil
	}
	if err := r.save(r.undo.before); err != nil {
		return "", err
	}
	r.undo = nil
	return "Last change undone", nil
}

func (r *Repository) save(raw []byte) error {
	// The lock serializes Taskflow writers; the fingerprint also checks non-cooperating editors.
	lockPath := r.path + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("acquire repository lock: %w", err)
	}
	defer os.Remove(lockPath)
	defer lock.Close()
	original, mode, err := readRegular(r.path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConflict, err)
	}
	if sha256.Sum256(original) != r.hash {
		return ErrConflict
	}
	doc, err := decode(raw)
	if err != nil {
		return fmt.Errorf("refusing invalid serialized repository: %w", err)
	}
	if bytes.Equal(original, raw) {
		return nil
	}
	temp, err := stage(r.path, raw, mode)
	if err != nil {
		return fmt.Errorf("stage repository: %w", err)
	}
	defer os.Remove(temp)
	backup := r.path + ".bak"
	// An exclusive staging file avoids following symlinks or truncating an existing backup.
	backupTemp, err := stage(backup, original, 0600)
	if err != nil {
		return fmt.Errorf("stage backup: %w", err)
	}
	defer os.Remove(backupTemp)
	if err := replace(backupTemp, backup); err != nil {
		return fmt.Errorf("replace backup: %w", err)
	}
	changed, err := r.Changed()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConflict, err)
	}
	if changed {
		return ErrConflict
	}
	if err := replace(temp, r.path); err != nil {
		return fmt.Errorf("replace repository: %w", err)
	}
	r.set(raw, doc.data)
	return nil
}

func Init(path string) error {
	const initial = "version: 1\ntasks: []\n"
	temp, err := stage(path, []byte(initial), 0600)
	if err != nil {
		return fmt.Errorf("stage repository: %w", err)
	}
	defer os.Remove(temp)
	if err := publishNew(temp, path); err != nil {
		return fmt.Errorf("initialize %s without overwriting: %w", path, err)
	}
	return nil
}

func stage(path string, raw []byte, mode os.FileMode) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".taskflow-*")
	if err != nil {
		return "", err
	}
	_, writeErr := f.Write(raw)
	chmodErr := f.Chmod(mode.Perm())
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, chmodErr, syncErr, closeErr); err != nil {
		if cleanupErr := os.Remove(f.Name()); cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
		return "", err
	}
	return f.Name(), nil
}

func readRegular(path string) ([]byte, os.FileMode, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%s is not a regular file", path)
	}
	raw, err := os.ReadFile(path)
	return raw, info.Mode(), err
}
