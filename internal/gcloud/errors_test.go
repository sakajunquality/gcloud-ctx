package gcloud

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestNotExistError(t *testing.T) {
	err := error(&NotExistError{Name: "staging"})
	if got, want := err.Error(), `configuration "staging" does not exist`; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, ErrNotExist) {
		t.Error("errors.Is(err, ErrNotExist) = false, want true")
	}
	if !errors.Is(fmt.Errorf("wrapped: %w", err), ErrNotExist) {
		t.Error("errors.Is(wrapped, ErrNotExist) = false, want true")
	}
	if errors.Is(errors.New(`configuration "x" does not exist`), ErrNotExist) {
		t.Error("an unrelated error with the same text must not match: no string matching")
	}
}

// TestStore_missingConfig_isErrNotExist: every Store operation that names a
// missing configuration reports it as ErrNotExist.
func TestStore_missingConfig_isErrNotExist(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "configurations"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := NewStore(dir)
	ops := map[string]func() error{
		"Activate":      func() error { return s.Activate("nope") },
		"Delete":        func() error { return s.Delete("nope") },
		"Rename":        func() error { _, err := s.Rename("nope", "other"); return err },
		"GetProperties": func() error { _, err := s.GetProperties("nope"); return err },
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			err := op()
			if !errors.Is(err, ErrNotExist) {
				t.Errorf("%s error = %v, want errors.Is(ErrNotExist)", name, err)
			}
		})
	}
}
