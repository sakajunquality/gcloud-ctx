package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const unsavedWarning = `warning: the previous live ADC matched no stored snapshot and was overwritten by "staging"'s; it was not saved anywhere (run 'gcloud-ctx adc save' before switching to keep it)`

// unsavedFixture: work (active) and staging, staging with a stored
// snapshot that a switch will install live.
func unsavedFixture(t *testing.T) string {
	t.Helper()
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "configurations", "config_work"), "")
	writeFile(t, filepath.Join(dir, "configurations", "config_staging"), "")
	writeFile(t, filepath.Join(dir, "active_config"), "work")
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "staging.json"), userADC("s@example.com", "S"))
	return dir
}

func TestSwitch_warnsWhenUnsavedLiveADCOverwritten(t *testing.T) {
	dir := unsavedFixture(t)
	live := filepath.Join(dir, "application_default_credentials.json")
	writeFile(t, live, userADC("fresh-login@example.com", "ONLY-COPY"))

	stdout, stderr, err := run(t, "staging")
	if err != nil {
		t.Fatalf("switch: %v (stderr %s)", err, stderr)
	}
	if !strings.Contains(stderr, unsavedWarning+"\n") {
		t.Errorf("stderr = %q, want the unsaved-live-ADC warning", stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want the warning on stderr only", stdout)
	}
	// The warning comes before the confirmation line.
	if strings.Index(stderr, unsavedWarning) > strings.Index(stderr, `Switched to context "staging".`) {
		t.Errorf("stderr = %q, want the warning before 'Switched to'", stderr)
	}
	// The switch still happened...
	if got := readFile(t, live); got != userADC("s@example.com", "S") {
		t.Errorf("live ADC = %s, want staging's snapshot", got)
	}
	if got := readFile(t, filepath.Join(dir, "active_config")); got != "staging" {
		t.Errorf("active_config = %q, want staging", got)
	}
	// ...and nothing was saved automatically: the store holds exactly the
	// one snapshot it held before.
	entries, err := os.ReadDir(filepath.Join(dir, "gcloud-ctx", "adc"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "staging.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("snapshot store = %v, want only staging.json (no automatic snapshotting)", names)
	}
}

func TestSwitch_noUnsavedWarning(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
	}{
		{"live matches the active context's snapshot", func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "work.json"), userADC("w@example.com", "W"))
			writeFile(t, filepath.Join(dir, "application_default_credentials.json"), userADC("w@example.com", "W"))
		}},
		{"live matches some other context's snapshot", func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, "configurations", "config_other"), "")
			writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "other.json"), userADC("o@example.com", "O"))
			writeFile(t, filepath.Join(dir, "application_default_credentials.json"), userADC("o@example.com", "O"))
		}},
		{"live already equals the target's snapshot", func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, "application_default_credentials.json"), userADC("s@example.com", "S"))
		}},
		{"no live ADC at all", func(*testing.T, string) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := unsavedFixture(t)
			tt.setup(t, dir)
			_, stderr, err := run(t, "staging")
			if err != nil {
				t.Fatalf("switch: %v (stderr %s)", err, stderr)
			}
			if strings.Contains(stderr, "matched no stored snapshot") {
				t.Errorf("stderr = %q, want no unsaved warning", stderr)
			}
		})
	}
}

// TestSwitch_noUnsavedWarning_whenLiveNotReplaced: the live file is only at
// risk when a snapshot is actually installed — not when the target has no
// snapshot, an unparseable one, or is NONE.
func TestSwitch_noUnsavedWarning_whenLiveNotReplaced(t *testing.T) {
	for _, target := range []string{"bare", "broken", "-u"} {
		t.Run(target, func(t *testing.T) {
			dir := unsavedFixture(t)
			writeFile(t, filepath.Join(dir, "configurations", "config_bare"), "")
			writeFile(t, filepath.Join(dir, "configurations", "config_broken"), "")
			writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "broken.json"), "not json")
			live := filepath.Join(dir, "application_default_credentials.json")
			writeFile(t, live, userADC("fresh-login@example.com", "ONLY-COPY"))

			_, stderr, err := run(t, target)
			if err != nil {
				t.Fatalf("switch: %v (stderr %s)", err, stderr)
			}
			if strings.Contains(stderr, "matched no stored snapshot") {
				t.Errorf("stderr = %q, want no unsaved warning", stderr)
			}
			if got := readFile(t, live); got != userADC("fresh-login@example.com", "ONLY-COPY") {
				t.Errorf("live ADC changed: %s", got)
			}
		})
	}
}
