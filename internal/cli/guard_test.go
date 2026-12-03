package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ageTree backdates every file under dir by an hour, so a rewrite with
// identical content still shows up as an mtime change in
// assertTreeUnchanged regardless of filesystem timestamp granularity.
func ageTree(t *testing.T, dir string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return os.Chtimes(path, old, old)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// guardFixture: "work" active with a stored snapshot installed live,
// "staging" with its own snapshot, "personal" with none; previous = staging.
func guardFixture(t *testing.T) string {
	t.Helper()
	dir := testEnv(t)
	for _, n := range []string{"work", "staging", "personal"} {
		writeFile(t, filepath.Join(dir, "configurations", "config_"+n), "[core]\naccount = "+n+"@example.com\n")
	}
	writeFile(t, filepath.Join(dir, "active_config"), "work")
	writeFile(t, filepath.Join(dir, "config_sentinel"), "")
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "previous"), "staging")
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "work.json"), userADC("work@example.com", "W"))
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "staging.json"), userADC("staging@example.com", "S"))
	writeFile(t, filepath.Join(dir, "application_default_credentials.json"), userADC("work@example.com", "W"))
	ageTree(t, dir)
	return dir
}

func TestNoGlobalSwitch_refusesGlobalOperations(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantMsg string
	}{
		{"switch", []string{"staging"}, `refusing to switch the machine-global context to "staging"`},
		{"switch to previous", []string{"-"}, `refusing to switch the machine-global context to "staging"`},
		{"unset", []string{"-u"}, `refusing to switch the machine-global context to "NONE"`},
		{"create (activating)", []string{"create", "fresh"}, `refusing to create and activate "fresh"`},
		{"impersonate active", []string{"impersonate", testSA}, `refusing to change impersonation of the active context "work"`},
		{"impersonate --context active", []string{"impersonate", testSA, "--context", "work"}, `refusing to change impersonation of the active context "work"`},
		{"impersonate --clear active", []string{"impersonate", "--clear"}, `refusing to change impersonation of the active context "work"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := guardFixture(t)
			t.Setenv(NoGlobalSwitchEnvVar, "1")
			before := treeState(t, dir)

			stdout, stderr, err := run(t, tt.args...)
			if err == nil {
				t.Fatalf("want refusal, got success (stderr %s)", stderr)
			}
			if !strings.Contains(err.Error(), "GCLOUD_CTX_NO_GLOBAL_SWITCH is set: "+tt.wantMsg) {
				t.Errorf("err = %v, want it to contain %q", err, tt.wantMsg)
			}
			if !strings.Contains(err.Error(), `eval "$(gcloud-ctx env `) {
				t.Errorf("err = %v, want it to point at gcloud-ctx env", err)
			}
			if !errors.Is(err, errRefused) || exitCode(err) != ExitRefused {
				t.Errorf("exit code = %d, want %d", exitCode(err), ExitRefused)
			}
			if stdout != "" || stderr != "" {
				t.Errorf("stdout = %q, stderr = %q, want nothing printed before the refusal", stdout, stderr)
			}
			assertTreeUnchanged(t, dir, before)
		})
	}
}

func TestNoGlobalSwitch_allowsLocalOperations(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		check func(t *testing.T, dir string)
	}{
		{"list", []string{}, nil},
		{"list long", []string{"-l"}, nil},
		{"list json", []string{"-o", "json"}, nil},
		{"current", []string{"-c"}, nil},
		{"show", []string{"show", "staging"}, nil},
		{"env", []string{"env", "staging"}, nil},
		{"create --no-activate", []string{"create", "fresh", "--no-activate"}, func(t *testing.T, dir string) {
			if !fileExists(t, filepath.Join(dir, "configurations", "config_fresh")) {
				t.Error("config_fresh not created")
			}
		}},
		{"rename non-active", []string{"renamed=personal"}, func(t *testing.T, dir string) {
			if !fileExists(t, filepath.Join(dir, "configurations", "config_renamed")) {
				t.Error("rename didn't happen")
			}
		}},
		{"rename active (same identity)", []string{"main=work"}, func(t *testing.T, dir string) {
			if got := readFile(t, filepath.Join(dir, "active_config")); got != "main" {
				t.Errorf("active_config = %q, want main", got)
			}
		}},
		{"delete non-active", []string{"-d", "personal"}, func(t *testing.T, dir string) {
			if fileExists(t, filepath.Join(dir, "configurations", "config_personal")) {
				t.Error("personal not deleted")
			}
		}},
		{"adc save non-active", []string{"adc", "save", "personal"}, func(t *testing.T, dir string) {
			if !fileExists(t, filepath.Join(dir, "gcloud-ctx", "adc", "personal.json")) {
				t.Error("snapshot not saved")
			}
		}},
		{"adc save active", []string{"adc", "save"}, nil},
		{"impersonate non-active", []string{"impersonate", testSA, "--context", "staging"}, func(t *testing.T, dir string) {
			if got := readFile(t, filepath.Join(dir, "application_default_credentials.json")); got != userADC("work@example.com", "W") {
				t.Errorf("live ADC changed: %s", got)
			}
		}},
		{"impersonate --clear non-active", []string{"impersonate", "--clear", "--context", "staging"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := guardFixture(t)
			t.Setenv(NoGlobalSwitchEnvVar, "1")
			_, stderr, err := run(t, tt.args...)
			if err != nil {
				t.Fatalf("%v: %v (stderr %s)", tt.args, err, stderr)
			}
			if tt.check != nil {
				tt.check(t, dir)
			}
			// None of these may move the machine-global identity.
			active := readFile(t, filepath.Join(dir, "active_config"))
			if active != "work" && active != "main" {
				t.Errorf("active_config = %q, want unchanged", active)
			}
		})
	}
}

// TestNoGlobalSwitch_impersonateEffectiveButNotRawActive: a context pinned
// with "gcloud-ctx env" (CLOUDSDK_ACTIVE_CONFIG_NAME) is effectively active
// but not raw-active; impersonating it touches only its own snapshot and
// INI, so the guard allows it.
func TestNoGlobalSwitch_impersonateEffectiveButNotRawActive(t *testing.T) {
	dir := guardFixture(t)
	t.Setenv(NoGlobalSwitchEnvVar, "1")
	t.Setenv("CLOUDSDK_ACTIVE_CONFIG_NAME", "staging")
	live := readFile(t, filepath.Join(dir, "application_default_credentials.json"))

	if _, stderr, err := run(t, "impersonate", testSA); err != nil {
		t.Fatalf("impersonate: %v (stderr %s)", err, stderr)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "configurations", "config_staging")), testSA) {
		t.Error("staging's property not set")
	}
	if got := readFile(t, filepath.Join(dir, "application_default_credentials.json")); got != live {
		t.Error("live ADC changed")
	}
}

// TestNoGlobalSwitch_unsetOrEmptyAllows: an empty value is "not set".
func TestNoGlobalSwitch_emptyValueAllowsSwitch(t *testing.T) {
	dir := guardFixture(t)
	t.Setenv(NoGlobalSwitchEnvVar, "")
	if _, stderr, err := run(t, "staging"); err != nil {
		t.Fatalf("switch: %v (stderr %s)", err, stderr)
	}
	if got := readFile(t, filepath.Join(dir, "active_config")); got != "staging" {
		t.Errorf("active_config = %q, want staging", got)
	}
}

// TestNoGlobalSwitch_missingContextIsNotExist: existence is checked
// (read-only) before the guard, so a typo still exits 3, and the refusal
// message never suggests "env" for a context that doesn't exist.
func TestNoGlobalSwitch_missingContextIsNotExist(t *testing.T) {
	guardFixture(t)
	t.Setenv(NoGlobalSwitchEnvVar, "1")
	_, _, err := run(t, "nope")
	if exitCode(err) != ExitNotExist {
		t.Errorf("exit code = %d (err %v), want %d", exitCode(err), err, ExitNotExist)
	}
}

func TestRefresh_refusesWithoutTTY(t *testing.T) {
	for _, tt := range []struct {
		args    []string
		wantCmd string
	}{
		{[]string{"refresh"}, "'gcloud-ctx refresh work'"},
		{[]string{"refresh", "staging"}, "'gcloud-ctx refresh staging'"},
		{[]string{"refresh", "--no-launch-browser"}, "'gcloud-ctx refresh work --no-launch-browser'"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			dir := guardFixture(t)
			stubTTY(t, false)
			called := false
			orig := adcLoginRun
			adcLoginRun = func(...string) error { called = true; return nil }
			t.Cleanup(func() { adcLoginRun = orig })
			before := treeState(t, dir)

			stdout, stderr, err := run(t, tt.args...)
			if err == nil {
				t.Fatal("want refusal without a TTY")
			}
			if called {
				t.Error("gcloud login was run despite the refusal")
			}
			for _, want := range []string{"refresh needs an interactive terminal", tt.wantCmd} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %v, want it to contain %q", err, want)
				}
			}
			if exitCode(err) != ExitRefused {
				t.Errorf("exit code = %d, want %d", exitCode(err), ExitRefused)
			}
			if stdout != "" || stderr != "" {
				t.Errorf("stdout = %q, stderr = %q, want nothing (not even the 'Running' line)", stdout, stderr)
			}
			assertTreeUnchanged(t, dir, before)
		})
	}
}

// TestRefresh_realTTYCheck_bufferIsNotATerminal exercises the unstubbed
// check: test stdin is a buffer, which is never a terminal.
func TestRefresh_realTTYCheck_bufferIsNotATerminal(t *testing.T) {
	guardFixture(t)
	_, _, err := run(t, "refresh")
	if exitCode(err) != ExitRefused {
		t.Errorf("exit code = %d (err %v), want %d", exitCode(err), err, ExitRefused)
	}
}

func TestRefresh_missingContextBeforeTTYCheck(t *testing.T) {
	guardFixture(t)
	stubTTY(t, false)
	_, _, err := run(t, "refresh", "nope")
	if exitCode(err) != ExitNotExist {
		t.Errorf("exit code = %d (err %v), want %d", exitCode(err), err, ExitNotExist)
	}
}
