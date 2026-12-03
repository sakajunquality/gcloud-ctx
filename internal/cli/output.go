package cli

import (
	"encoding/json"
	"fmt"
	"io"
)

// outputFormat is the value of -o/--output.
type outputFormat string

const (
	outputText outputFormat = "text"
	outputJSON outputFormat = "json"
)

// parseOutputFormat validates a -o/--output value. An absent flag (set
// false) means text, the default human-readable form; an explicitly empty
// value (--output= or --output "$UNSET") is rejected like any other unknown
// format rather than silently meaning text.
func parseOutputFormat(s string, set bool) (outputFormat, error) {
	if !set {
		return outputText, nil
	}
	switch outputFormat(s) {
	case outputText:
		return outputText, nil
	case outputJSON:
		return outputJSON, nil
	default:
		return "", fmt.Errorf("unsupported output format %q (supported: text, json)", s)
	}
}

// writeJSON writes v to w as 2-space-indented JSON followed by a newline.
// HTML-unsafe characters are left literal: the output is for jq and
// scripts, never embedded in HTML.
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// optString returns nil for "" and &s otherwise: unset properties are JSON
// null rather than the text form's "-" placeholder.
func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
