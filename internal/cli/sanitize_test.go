package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitize(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain ascii", "proj-a", "proj-a"},
		{"C0 bell", "a\x07b", "ab"},
		{"ESC sequence introducer", "a\x1b[31mb", "a[31mb"},
		{"newline and CR", "a\r\nb", "ab"},
		{"DEL", "a\x7fb", "ab"},
		{"C1 first (U+0080)", "a\u0080b", "ab"},
		{"C1 CSI (U+009B)", "a\u009b31mb", "a31mb"},
		{"C1 last (U+009F)", "a\u009fb", "ab"},
		{"first non-C1 Latin-1 kept (U+00A0)", "a b", "a b"},
		{"Latin-1 letters kept", "café", "café"},
		{"Japanese kept", "プロジェクト", "プロジェクト"},
		{"emoji kept", "a\U0001F600b", "a\U0001F600b"},
		{"invalid UTF-8 byte becomes U+FFFD, not a raw C1 byte", "a\x9bb", "a�b"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitize(tt.in); got != tt.want {
				t.Errorf("sanitize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// hasControl reports whether s contains any C0, DEL, or C1 control rune.
func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return r < 0x20 && r != '\n' || r == 0x7f || (r >= 0x80 && r <= 0x9f)
	})
}

// TestShow_sanitizesStoredADCFields: the stored snapshot's type and the
// impersonation target parsed from its URL come straight from a JSON file
// nothing validates, so they must be sanitized like INI properties are.
func TestShow_sanitizesStoredADCFields(t *testing.T) {
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "configurations", "config_default"), "")
	writeFile(t, filepath.Join(dir, "active_config"), "default")
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "default.json"),
		`{"type":"impersonated_service_account","service_account_impersonation_url":"https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/evil\u009b2J\u001b]0;pwn\u0007@p.iam.gserviceaccount.com:generateAccessToken","source_credentials":{"type":"authorized_user"}}`)

	stdout, _, err := run(t, "show")
	if err != nil {
		t.Fatal(err)
	}
	if hasControl(stdout) {
		t.Errorf("stdout contains a control character: %q", stdout)
	}
	if !strings.Contains(stdout, "Impersonating: evil2J]0;pwn@p.iam.gserviceaccount.com\n") {
		t.Errorf("stdout = %q, want the sanitized impersonation target", stdout)
	}

	// The type field itself, for a snapshot that is not impersonated.
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "default.json"), `{"type":"authorized\u001b[2J_user\u0085"}`)
	stdout, _, err = run(t, "show")
	if err != nil {
		t.Fatal(err)
	}
	if hasControl(stdout) {
		t.Errorf("stdout contains a control character: %q", stdout)
	}
	if !strings.Contains(stdout, "Stored ADC:    authorized[2J_user\n") {
		t.Errorf("stdout = %q, want the sanitized type", stdout)
	}

	// Same for the JSON form.
	stdout, _, err = run(t, "show", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout, "\u0085") || strings.Contains(stdout, `\u001b`) {
		t.Errorf("JSON stdout carries a control character: %q", stdout)
	}
}

// TestShow_sanitizesDELAndC1InProperties extends the C0 property test to
// DEL and C1 controls, which a file edited by another tool could contain.
func TestShow_sanitizesDELAndC1InProperties(t *testing.T) {
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "configurations", "config_default"),
		"[core]\naccount = a\u009b@example.com\nproject = proj\x7f-a\n[compute]\nregion = asia-northeast1\u0080\n")
	writeFile(t, filepath.Join(dir, "active_config"), "default")

	stdout, _, err := run(t, "show")
	if err != nil {
		t.Fatal(err)
	}
	if hasControl(stdout) {
		t.Errorf("stdout contains a control character: %q", stdout)
	}
	for _, want := range []string{"Account:       a@example.com\n", "Project:       proj-a\n", "Region:        asia-northeast1\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}

	stdout, _, err = run(t, "-l")
	if err != nil {
		t.Fatal(err)
	}
	if hasControl(stdout) {
		t.Errorf("-l stdout contains a control character: %q", stdout)
	}
}

// TestCurrent_sanitizesActiveConfig: active_config is free text written by
// whoever; -c must not echo control characters from it.
func TestCurrent_sanitizesActiveConfig(t *testing.T) {
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "active_config"), "def\u009bault\x1b")

	stdout, _, err := run(t, "-c")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "default\n" {
		t.Errorf("stdout = %q, want %q", stdout, "default\n")
	}
}
