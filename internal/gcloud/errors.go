package gcloud

import (
	"errors"
	"fmt"
)

// ErrNotExist is matched (via errors.Is) by every error gcloud-ctx returns
// because a named configuration does not exist. The CLI maps it to its own
// exit code; the message itself comes from NotExistError.
var ErrNotExist = errors.New("configuration does not exist")

// NotExistError reports that the named configuration has no backing file.
// Its message is the wording DESIGN.md specifies
// (`configuration "NAME" does not exist`); errors.Is(err, ErrNotExist)
// identifies it without string matching.
type NotExistError struct {
	Name string
}

func (e *NotExistError) Error() string {
	return fmt.Sprintf("configuration %q does not exist", e.Name)
}

// Is makes errors.Is(err, ErrNotExist) true for a *NotExistError.
func (e *NotExistError) Is(target error) bool {
	return target == ErrNotExist
}

// IsControlRune reports whether r is a control character that must never
// reach a terminal or an INI value: C0 controls (U+0000-U+001F, which
// include CR, LF, and ESC), DEL (U+007F), and C1 controls (U+0080-U+009F,
// which include CSI U+009B, a single-rune escape-sequence introducer on
// terminals that honor C1). It operates on decoded runes, so legitimate
// non-ASCII text is unaffected.
func IsControlRune(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}
