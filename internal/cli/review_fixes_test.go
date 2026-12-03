package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// linkLiveToSnapshot replaces the live ADC with a symlink to name's stored
// snapshot, skipping the test where symlinks need elevated privileges.
func linkLiveToSnapshot(t *testing.T, dir, name string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs elevated privileges on windows")
	}
	live := filepath.Join(dir, "application_default_credentials.json")
	if err := os.Remove(live); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "gcloud-ctx", "adc", name+".json"), live); err != nil {
		t.Fatal(err)
	}
}

// A non-active context whose snapshot IS the live ADC file (symlink) must be
// refused under the guard: rewriting the snapshot rewrites the live ADC.
func TestNoGlobalSwitch_refusesImpersonateOnLinkedSnapshot(t *testing.T) {
	for _, args := range [][]string{
		{"impersonate", testSA, "--context", "staging"},
		{"impersonate", "--clear", "--context", "staging"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := guardFixture(t)
			linkLiveToSnapshot(t, dir, "staging")
			t.Setenv(NoGlobalSwitchEnvVar, "1")
			before := treeState(t, dir)

			stdout, stderr, err := run(t, args...)
			if err == nil {
				t.Fatalf("want refusal, got success (stderr %s)", stderr)
			}
			if !strings.Contains(err.Error(), `refusing to change impersonation of "staging" (the live ADC file is a link to its stored snapshot`) {
				t.Errorf("err = %v, want the linked-snapshot refusal", err)
			}
			if exitCode(err) != ExitRefused {
				t.Errorf("exit code = %d, want %d", exitCode(err), ExitRefused)
			}
			if stdout != "" || stderr != "" {
				t.Errorf("stdout = %q, stderr = %q, want nothing printed", stdout, stderr)
			}
			assertTreeUnchanged(t, dir, before)
		})
	}
}

// When the live ADC is a link to a snapshot, that snapshot is the file the
// switch replaces — it is not a surviving copy, so the warning must fire.
func TestSwitch_warnsWhenLiveIsLinkToOverwrittenSnapshot(t *testing.T) {
	dir := unsavedFixture(t)
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "work.json"), userADC("w@example.com", "ONLY-COPY"))
	linkLiveToSnapshot(t, dir, "work")

	_, stderr, err := run(t, "staging")
	if err != nil {
		t.Fatalf("switch: %v (stderr %s)", err, stderr)
	}
	if !strings.Contains(stderr, unsavedWarning+"\n") {
		t.Errorf("stderr = %q, want the unsaved-live-ADC warning", stderr)
	}
}

// A second, independent copy of the linked snapshot's bytes is a surviving
// copy: no warning.
func TestSwitch_noWarningWhenLinkedSnapshotHasAnotherCopy(t *testing.T) {
	dir := unsavedFixture(t)
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "work.json"), userADC("w@example.com", "W"))
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "backup.json"), userADC("w@example.com", "W"))
	linkLiveToSnapshot(t, dir, "work")

	_, stderr, err := run(t, "staging")
	if err != nil {
		t.Fatalf("switch: %v (stderr %s)", err, stderr)
	}
	if strings.Contains(stderr, "matched no stored snapshot") {
		t.Errorf("stderr = %q, want no unsaved-live-ADC warning", stderr)
	}
}

// An explicitly empty --output is an unknown format, not "text": it must not
// let a mutating command through.
func TestOutput_emptyValueRejected(t *testing.T) {
	for _, args := range [][]string{
		{"--output="},
		{"-l", "--output="},
		{"-d", "staging", "--output="},
		{"show", "--output="},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := guardFixture(t)
			before := treeState(t, dir)
			stdout, _, err := run(t, args...)
			if err == nil || !strings.Contains(err.Error(), `unsupported output format ""`) {
				t.Fatalf("err = %v, want unsupported output format \"\"", err)
			}
			if exitCode(err) != ExitError {
				t.Errorf("exit code = %d, want %d", exitCode(err), ExitError)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want nothing", stdout)
			}
			assertTreeUnchanged(t, dir, before)
		})
	}
}

// Under the guard, create's own validation errors still win over the
// refusal (exit 1, not 4).
func TestNoGlobalSwitch_createValidationBeforeGuard(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantMsg string
	}{
		{"existing context", []string{"create", "work"}, `configuration "work" already exists`},
		{"bad property value", []string{"create", "fresh", "--project", "a\x1bb"}, "invalid property value"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := guardFixture(t)
			t.Setenv(NoGlobalSwitchEnvVar, "1")
			before := treeState(t, dir)
			_, _, err := run(t, tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantMsg)
			}
			if exitCode(err) != ExitError {
				t.Errorf("exit code = %d, want %d", exitCode(err), ExitError)
			}
			assertTreeUnchanged(t, dir, before)
		})
	}
}

// Text show of an explicitly named context still prints its properties when
// only the ADC half can't be read.
func TestShow_textPrintsPropertiesBeforeADCError(t *testing.T) {
	dir := guardFixture(t)
	// A directory where the snapshot file should be: HasADC succeeds, the
	// read fails, on every platform.
	snap := filepath.Join(dir, "gcloud-ctx", "adc", "staging.json")
	if err := os.Remove(snap); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(snap, 0o700); err != nil {
		t.Fatal(err)
	}

	stdout, _, err := run(t, "show", "staging")
	if err == nil {
		t.Fatal("want an error reading the snapshot")
	}
	if !strings.Contains(stdout, "Account:       staging@example.com\n") {
		t.Errorf("stdout = %q, want the property lines printed before the error", stdout)
	}

	stdout, _, err = run(t, "show", "staging", "-o", "json")
	if err == nil {
		t.Fatal("want an error reading the snapshot (json)")
	}
	if stdout != "" {
		t.Errorf("json stdout = %q, want nothing rather than a partial object", stdout)
	}
}
