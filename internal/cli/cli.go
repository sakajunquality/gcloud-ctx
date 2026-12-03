// Package cli implements gcloud-ctx's command-line interface: the
// kubectx-style root command grammar plus the create, show, impersonate, and
// adc save subcommands. It is thin orchestration over internal/gcloud,
// internal/adc, and internal/store.
package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/sakajunquality/gcloud-ctx/internal/gcloud"
	"github.com/sakajunquality/gcloud-ctx/internal/ui"
)

// Exit codes returned by Execute. They're part of the CLI contract (see
// DESIGN.md "Exit codes") so scripts and agents can branch on them without
// parsing error text.
const (
	ExitOK        = 0
	ExitError     = 1
	ExitNotExist  = 3
	ExitRefused   = 4
	ExitCancelled = 130
)

// errAlreadyReported signals that a command already printed its own
// "error: ..." lines (e.g. one per failed name in a multi-name delete) and
// Execute should just exit non-zero without printing anything further.
var errAlreadyReported = errors.New("gcloud-ctx: already reported")

// reportedError wraps an error a command has already printed itself, so
// Execute doesn't print it again but still derives the exit code from the
// underlying cause (e.g. a single-name delete of a missing context exits
// ExitNotExist).
type reportedError struct{ err error }

func (e *reportedError) Error() string { return e.err.Error() }
func (e *reportedError) Unwrap() error { return e.err }

// Is makes errors.Is(err, errAlreadyReported) true for a *reportedError.
func (e *reportedError) Is(target error) bool { return target == errAlreadyReported }

// errRefused is matched (via errors.Is) by every refusalError.
var errRefused = errors.New("gcloud-ctx: refused by guard")

// refusalError is an operation refused by a safety guard before anything
// was written: the non-interactive refresh guard and the
// GCLOUD_CTX_NO_GLOBAL_SWITCH guard. Execute maps it to ExitRefused.
type refusalError struct{ msg string }

func (e *refusalError) Error() string { return e.msg }

// Is makes errors.Is(err, errRefused) true for a *refusalError.
func (e *refusalError) Is(target error) bool { return target == errRefused }

// exitCode maps a command's error to the process exit code.
func exitCode(err error) int {
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, ui.ErrCancelled):
		return ExitCancelled
	case errors.Is(err, errRefused):
		return ExitRefused
	case errors.Is(err, gcloud.ErrNotExist):
		return ExitNotExist
	default:
		return ExitError
	}
}

// Execute builds the root command, runs it against os.Args, and returns the
// process exit code: 0 on success, 3 if a named context does not exist, 4
// if a safety guard refused the operation, 130 if the interactive picker
// was cancelled, 1 on any other error. Errors are printed to stderr as
// "error: ..." unless the command already reported them itself.
func Execute(version, commit, date string) int {
	root := NewRootCmd(fmt.Sprintf("%s (commit: %s, built: %s)", version, commit, date))
	err := root.Execute()
	if err != nil && !errors.Is(err, errAlreadyReported) && !errors.Is(err, ui.ErrCancelled) {
		// Sanitized: an error can quote file content verbatim (e.g. the INI
		// parser echoing a malformed line), control characters included.
		fmt.Fprintf(os.Stderr, "error: %s\n", sanitize(err.Error()))
	}
	return exitCode(err)
}
