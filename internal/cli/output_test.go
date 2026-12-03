package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testSA       = "sa@proj.iam.gserviceaccount.com"
	testDelegate = "d1@proj.iam.gserviceaccount.com"
	testImpURL   = "https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/" + testSA + ":generateAccessToken"
)

// outputFixture builds two contexts: "work" (active, fully populated,
// impersonating with a delegate, impersonated snapshot installed live) and
// "personal" (account only, no snapshot).
func outputFixture(t *testing.T) string {
	t.Helper()
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "configurations", "config_work"),
		"[core]\naccount = a@example.com\nproject = proj-a\n[compute]\nregion = asia-northeast1\nzone = asia-northeast1-a\n[auth]\nimpersonate_service_account = "+testDelegate+","+testSA+"\n")
	writeFile(t, filepath.Join(dir, "configurations", "config_personal"), "[core]\naccount = b@example.com\n")
	writeFile(t, filepath.Join(dir, "active_config"), "work")
	snap := `{"type":"impersonated_service_account","service_account_impersonation_url":"` + testImpURL + `","source_credentials":{"type":"authorized_user","refresh_token":"SECRET-RT","client_secret":"SECRET-CS"}}`
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "work.json"), snap)
	writeFile(t, filepath.Join(dir, "application_default_credentials.json"), snap)
	return dir
}

// TestShow_textUnchangedWithoutOutputFlag pins show's full text output
// byte for byte, so the JSON refactor can't drift it.
func TestShow_textUnchangedWithoutOutputFlag(t *testing.T) {
	outputFixture(t)

	stdout, stderr, err := run(t, "show")
	if err != nil {
		t.Fatal(err)
	}
	want := "Context:       work\n" +
		"Account:       a@example.com\n" +
		"Project:       proj-a\n" +
		"Region:        asia-northeast1\n" +
		"Zone:          asia-northeast1-a\n" +
		"Impersonation: " + testSA + "\n" +
		"Delegates:     " + testDelegate + "\n" +
		"Stored ADC:    impersonated_service_account\n" +
		"Impersonating: " + testSA + "\n" +
		"Live ADC:      matches stored\n"
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}

	stdout, _, err = run(t, "show", "personal")
	if err != nil {
		t.Fatal(err)
	}
	want = "Context:       personal\n" +
		"Account:       b@example.com\n" +
		"Project:       -\n" +
		"Region:        -\n" +
		"Zone:          -\n" +
		"Impersonation: -\n" +
		"Delegates:     -\n" +
		"Stored ADC:    none\n"
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}

	// An explicit "-o text" is the same as no flag.
	stdout2, _, err := run(t, "show", "personal", "-o", "text")
	if err != nil {
		t.Fatal(err)
	}
	if stdout2 != stdout {
		t.Errorf("-o text stdout = %q, want %q", stdout2, stdout)
	}
}

func TestList_textUnchangedWithoutOutputFlag(t *testing.T) {
	outputFixture(t)

	stdout, _, err := run(t, "-l")
	if err != nil {
		t.Fatal(err)
	}
	want := "NAME      ACTIVE  ACCOUNT        PROJECT  IMPERSONATION                    ADC\n" +
		"personal          b@example.com  -        -                                no\n" +
		"work      *       a@example.com  proj-a   " + testSA + "  yes\n"
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}

	stdout, _, err = run(t)
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "personal\nwork\n" {
		t.Errorf("plain list stdout = %q", stdout)
	}
}

func TestShow_json(t *testing.T) {
	outputFixture(t)

	stdout, stderr, err := run(t, "show", "-o", "json")
	if err != nil {
		t.Fatalf("show -o json: %v (stderr %s)", err, stderr)
	}
	if strings.Contains(stdout, "SECRET") {
		t.Fatalf("show JSON leaks credential material: %s", stdout)
	}
	want := `{
  "name": "work",
  "active": true,
  "account": "a@example.com",
  "project": "proj-a",
  "region": "asia-northeast1",
  "zone": "asia-northeast1-a",
  "impersonation_target": "` + testSA + `",
  "delegates": [
    "` + testDelegate + `"
  ],
  "stored_adc": {
    "state": "present",
    "type": "impersonated_service_account",
    "impersonation_target": "` + testSA + `"
  },
  "live_adc": "matches_stored"
}
`
	if stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout, want)
	}
}

// showJSON runs "show -o json" with args and decodes the result generically,
// so tests can assert null vs absent precisely.
func showJSON(t *testing.T, args ...string) map[string]any {
	t.Helper()
	stdout, stderr, err := run(t, append([]string{"show", "-o", "json"}, args...)...)
	if err != nil {
		t.Fatalf("show -o json %v: %v (stderr %s)", args, err, stderr)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(stdout), &m); err != nil {
		t.Fatalf("stdout is not a JSON object: %v\n%s", err, stdout)
	}
	return m
}

func TestShow_json_nullsAndStates(t *testing.T) {
	dir := outputFixture(t)

	// No snapshot: unset properties are null (not "-"), delegates is [],
	// stored_adc.state is "none", live_adc is null.
	m := showJSON(t, "personal")
	for _, k := range []string{"project", "region", "zone", "impersonation_target", "live_adc"} {
		v, ok := m[k]
		if !ok || v != nil {
			t.Errorf("%s = %v (present %v), want null", k, v, ok)
		}
	}
	if m["active"] != false {
		t.Errorf("active = %v, want false", m["active"])
	}
	if d, ok := m["delegates"].([]any); !ok || len(d) != 0 {
		t.Errorf("delegates = %#v, want []", m["delegates"])
	}
	stored := m["stored_adc"].(map[string]any)
	if stored["state"] != "none" || stored["type"] != nil || stored["impersonation_target"] != nil {
		t.Errorf("stored_adc = %v, want state none, type/target null", stored)
	}

	// Live differs from stored.
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "personal.json"), `{"type":"authorized_user"}`)
	m = showJSON(t, "personal")
	stored = m["stored_adc"].(map[string]any)
	if stored["state"] != "present" || stored["type"] != "authorized_user" || stored["impersonation_target"] != nil {
		t.Errorf("stored_adc = %v", stored)
	}
	if m["live_adc"] != "differs_from_stored" {
		t.Errorf("live_adc = %v, want differs_from_stored", m["live_adc"])
	}

	// Unparseable snapshot.
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "personal.json"), `not json`)
	m = showJSON(t, "personal")
	if s := m["stored_adc"].(map[string]any)["state"]; s != "unparseable" {
		t.Errorf("stored_adc.state = %v, want unparseable", s)
	}
	if m["live_adc"] != nil {
		t.Errorf("live_adc = %v, want null with no parseable snapshot", m["live_adc"])
	}

	// No live ADC at all.
	writeFile(t, filepath.Join(dir, "gcloud-ctx", "adc", "personal.json"), `{"type":"authorized_user"}`)
	removeFile(t, filepath.Join(dir, "application_default_credentials.json"))
	m = showJSON(t, "personal")
	if m["live_adc"] != "not_present" {
		t.Errorf("live_adc = %v, want not_present", m["live_adc"])
	}
}

func TestShow_json_none(t *testing.T) {
	dir := testEnv(t)
	writeFile(t, filepath.Join(dir, "active_config"), "NONE")
	m := showJSON(t)
	if m["name"] != "NONE" || m["active"] != true || m["account"] != nil || m["live_adc"] != nil {
		t.Errorf("NONE JSON = %v", m)
	}
}

// TestShow_json_warningsStayOnStderr: env-var warnings must not corrupt the
// JSON on stdout.
func TestShow_json_warningsStayOnStderr(t *testing.T) {
	outputFixture(t)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/tmp/x.json")
	stdout, stderr, err := run(t, "show", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid([]byte(stdout)) {
		t.Errorf("stdout is not valid JSON: %s", stdout)
	}
	if !strings.Contains(stderr, "warning: GOOGLE_APPLICATION_CREDENTIALS") {
		t.Errorf("stderr = %q, want the env warning", stderr)
	}
}

func TestShow_json_missingContext(t *testing.T) {
	outputFixture(t)
	stdout, _, err := run(t, "show", "nope", "-o", "json")
	if exitCode(err) != ExitNotExist {
		t.Errorf("exit code = %d (err %v), want %d", exitCode(err), err, ExitNotExist)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want nothing on error in JSON mode", stdout)
	}
}

func TestList_json(t *testing.T) {
	outputFixture(t)

	for _, args := range [][]string{{"-l", "-o", "json"}, {"--long", "--output", "json"}, {"-o", "json"}} {
		stdout, stderr, err := run(t, args...)
		if err != nil {
			t.Fatalf("%v: %v (stderr %s)", args, err, stderr)
		}
		want := `[
  {
    "name": "personal",
    "active": false,
    "account": "b@example.com",
    "project": null,
    "impersonation_target": null,
    "has_stored_adc": false,
    "parse_error": false
  },
  {
    "name": "work",
    "active": true,
    "account": "a@example.com",
    "project": "proj-a",
    "impersonation_target": "` + testSA + `",
    "has_stored_adc": true,
    "parse_error": false
  }
]
`
		if stdout != want {
			t.Errorf("%v stdout =\n%s\nwant\n%s", args, stdout, want)
		}
	}
}

func TestList_json_emptyAndParseError(t *testing.T) {
	dir := testEnv(t)
	stdout, _, err := run(t, "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if stdout != "[]\n" {
		t.Errorf("empty list JSON = %q, want []", stdout)
	}

	writeFile(t, filepath.Join(dir, "configurations", "config_broken"), "[core\naccount = x\n")
	stdout, _, err = run(t, "-l", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var entries []map[string]any
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0]["parse_error"] != true || entries[0]["account"] != nil {
		t.Errorf("entries = %v, want one parse_error entry with null properties", entries)
	}
}

func TestOutput_rejectsUnknownFormat(t *testing.T) {
	outputFixture(t)
	for _, args := range [][]string{{"show", "-o", "yaml"}, {"-l", "-o", "yaml"}, {"-o", "JSON"}} {
		stdout, _, err := run(t, args...)
		if err == nil || !strings.Contains(err.Error(), `unsupported output format`) {
			t.Errorf("%v: err = %v, want unsupported output format", args, err)
		}
		if exitCode(err) != ExitError {
			t.Errorf("%v: exit code = %d, want %d", args, exitCode(err), ExitError)
		}
		if stdout != "" {
			t.Errorf("%v: stdout = %q, want empty", args, stdout)
		}
	}
}

// TestOutput_jsonRejectedOutsideListing: -o json on a switch, delete, -c,
// -u, or rename would otherwise be silently ignored — or worse, perform the
// mutation — so it's refused up front.
func TestOutput_jsonRejectedOutsideListing(t *testing.T) {
	dir := outputFixture(t)
	for _, args := range [][]string{{"personal", "-o", "json"}, {"-c", "-o", "json"}, {"-d", "personal", "-o", "json"}, {"-u", "-o", "json"}, {"x=personal", "-o", "json"}} {
		_, _, err := run(t, args...)
		if err == nil || !strings.Contains(err.Error(), "--output json is only supported") {
			t.Errorf("%v: err = %v, want refusal", args, err)
		}
	}
	if got := readFile(t, filepath.Join(dir, "active_config")); got != "work" {
		t.Errorf("active_config = %q, want unchanged", got)
	}
	if !fileExists(t, filepath.Join(dir, "configurations", "config_personal")) {
		t.Error("personal was deleted or renamed despite the refusal")
	}
}
