package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/sakajunquality/gcloud-ctx/internal/gcloud"
	"github.com/sakajunquality/gcloud-ctx/internal/ui"
)

func TestExitCode_mapping(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"nil", nil, 0},
		{"generic", errors.New("boom"), 1},
		{"already reported", errAlreadyReported, 1},
		{"cancelled", ui.ErrCancelled, 130},
		{"not exist", &gcloud.NotExistError{Name: "x"}, 3},
		{"wrapped not exist", fmt.Errorf("ctx: %w", &gcloud.NotExistError{Name: "x"}), 3},
		{"reported not exist", &reportedError{err: &gcloud.NotExistError{Name: "x"}}, 3},
		{"refused", &refusalError{msg: "no"}, 4},
		{"text that merely looks like not-exist", errors.New(`configuration "x" does not exist`), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exitCode(tt.err); got != tt.want {
				t.Errorf("exitCode(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

// TestExitCode_missingContext_endToEnd: every command that names a context
// exits 3 when it doesn't exist, keeping the existing message wording.
func TestExitCode_missingContext_endToEnd(t *testing.T) {
	cases := [][]string{
		{"nope"},
		{"show", "nope"},
		{"env", "nope"},
		{"adc", "save", "nope"},
		{"impersonate", testSA, "--context", "nope"},
		{"impersonate", "--clear", "--context", "nope"},
		{"x=nope"},
		{"-d", "nope"},
	}
	for _, args := range cases {
		t.Run(fmt.Sprint(args), func(t *testing.T) {
			dir := testEnv(t)
			writeFile(t, filepath.Join(dir, "configurations", "config_work"), "")
			writeFile(t, filepath.Join(dir, "active_config"), "work")
			_, _, err := run(t, args...)
			if got := exitCode(err); got != ExitNotExist {
				t.Errorf("exit code = %d (err %v), want %d", got, err, ExitNotExist)
			}
			if err != nil && err.Error() != `configuration "nope" does not exist` {
				t.Errorf("err = %q, want the unchanged wording", err)
			}
		})
	}
}

// TestExitCode_previousPointsAtDeleted: "-" to a stale previous context.
func TestExitCode_previousPointsAtDeleted(t *testing.T) {
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "configurations", "config_work"), "")
	writeFile(t, filepath.Join(dir, "active_config"), "work")
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "previous"), "gone")
	_, _, err := run(t, "-")
	if got := exitCode(err); got != ExitNotExist {
		t.Errorf("exit code = %d (err %v), want %d", got, err, ExitNotExist)
	}
}

func TestExitCode_otherErrorsStayOne(t *testing.T) {
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "configurations", "config_work"), "")
	writeFile(t, filepath.Join(dir, "configurations", "config_other"), "")
	writeFile(t, filepath.Join(dir, "active_config"), "work")
	cases := [][]string{
		{"Invalid_Name"},      // invalid name: a usage error, not "does not exist"
		{"-d", "work"},        // refusing to delete the active context is not a guard
		{"create", "work"},    // already exists
		{"-"},                 // no previous context
		{"-c", "extra"},       // usage
		{"--no-such-flag"},    // cobra usage error
		{"-d", "nope", "bad"}, // multi-name delete with failures
	}
	for _, args := range cases {
		t.Run(fmt.Sprint(args), func(t *testing.T) {
			_, _, err := run(t, args...)
			if err == nil {
				t.Fatal("want an error")
			}
			if got := exitCode(err); got != ExitError {
				t.Errorf("exit code = %d (err %v), want %d", got, err, ExitError)
			}
		})
	}
}

// TestExitCode_singleDelete_reportedOnce: a single-name delete prints its
// own error line and must not be printed again by Execute, yet keeps exit 3.
func TestExitCode_singleDelete_reportedOnce(t *testing.T) {
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "configurations", "config_work"), "")
	writeFile(t, filepath.Join(dir, "active_config"), "work")
	_, stderr, err := run(t, "-d", "nope")
	if !errors.Is(err, errAlreadyReported) {
		t.Errorf("err = %v, want it marked already-reported", err)
	}
	if stderr != "error: configuration \"nope\" does not exist\n" {
		t.Errorf("stderr = %q", stderr)
	}
	if exitCode(err) != ExitNotExist {
		t.Errorf("exit code = %d, want %d", exitCode(err), ExitNotExist)
	}
}
