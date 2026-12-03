package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMatchesAnyADC(t *testing.T) {
	s := New(t.TempDir())

	// No store directory yet: nothing matches, and that's not an error.
	if got, err := s.MatchesAnyADC([]byte(`{}`)); err != nil || got {
		t.Fatalf("MatchesAnyADC on empty store = %v, %v; want false, nil", got, err)
	}

	if err := s.SaveADC("work", []byte(`{"type":"authorized_user","refresh_token":"W"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveADC("staging", []byte(`{"type":"authorized_user","refresh_token":"S"}`)); err != nil {
		t.Fatal(err)
	}
	// Strays that must never count as snapshots: an in-flight temp file and
	// a badly named file.
	for _, stray := range []string{".adc-123.tmp", "Bad_Name.json"} {
		if err := os.WriteFile(filepath.Join(s.Dir, "gcloud-ctx", "adc", stray), []byte(`stray`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name string
		data string
		want bool
	}{
		{"matches work", `{"type":"authorized_user","refresh_token":"W"}`, true},
		{"matches staging", `{"type":"authorized_user","refresh_token":"S"}`, true},
		{"byte difference (whitespace) is not a match", `{"type": "authorized_user","refresh_token":"W"}`, false},
		{"unrelated", `{"type":"authorized_user","refresh_token":"X"}`, false},
		{"stray file content is ignored", `stray`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.MatchesAnyADC([]byte(tt.data))
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("MatchesAnyADC(%s) = %v, want %v", tt.data, got, tt.want)
			}
		})
	}
}
