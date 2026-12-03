package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/sakajunquality/gcloud-ctx/internal/ui"
)

// NoGlobalSwitchEnvVar names the environment variable that, when set to any
// non-empty value, makes gcloud-ctx refuse every operation that changes the
// machine-global identity other shells and agents see (active_config and
// the live ADC file). Agents export it so that a stray "gcloud-ctx NAME"
// fails loudly instead of switching the whole machine; "gcloud-ctx env
// NAME" is the per-shell alternative.
const NoGlobalSwitchEnvVar = "GCLOUD_CTX_NO_GLOBAL_SWITCH"

// globalSwitchBlocked reports whether NoGlobalSwitchEnvVar is in effect.
func globalSwitchBlocked() bool {
	return os.Getenv(NoGlobalSwitchEnvVar) != ""
}

// guardSwitch refuses a switch to name (including "-" and "-u", which
// resolve to a name before getting here) when NoGlobalSwitchEnvVar is set.
func guardSwitch(name string) error {
	if !globalSwitchBlocked() {
		return nil
	}
	return &refusalError{msg: fmt.Sprintf(
		"%s is set: refusing to switch the machine-global context to %q (active_config and the live ADC are shared by every shell); use eval \"$(gcloud-ctx env %s)\" to use it in this shell only",
		NoGlobalSwitchEnvVar, name, name)}
}

// guardCreateActivate refuses "create NAME" without --no-activate when
// NoGlobalSwitchEnvVar is set — before the configuration file is written.
func guardCreateActivate(name string) error {
	if !globalSwitchBlocked() {
		return nil
	}
	return &refusalError{msg: fmt.Sprintf(
		"%s is set: refusing to create and activate %q (active_config and the live ADC are shared by every shell); pass --no-activate, then use eval \"$(gcloud-ctx env %s)\" to use it in this shell only",
		NoGlobalSwitchEnvVar, name, name)}
}

// guardImpersonateActive refuses "impersonate" / "impersonate --clear" on
// the raw-active context (the only case in which they rewrite the live ADC)
// when NoGlobalSwitchEnvVar is set.
func guardImpersonateActive(name string) error {
	if !globalSwitchBlocked() {
		return nil
	}
	return &refusalError{msg: fmt.Sprintf(
		"%s is set: refusing to change impersonation of the active context %q (it rewrites the live ADC shared by every shell); target a non-active context with --context NAME, then use eval \"$(gcloud-ctx env NAME)\" to use it in this shell only",
		NoGlobalSwitchEnvVar, name)}
}

// guardImpersonateLinked refuses "impersonate" / "impersonate --clear" on a
// non-active context whose stored snapshot is the very file the live ADC
// path points at: rewriting that snapshot rewrites the live ADC.
func guardImpersonateLinked(name string) error {
	return &refusalError{msg: fmt.Sprintf(
		"%s is set: refusing to change impersonation of %q (the live ADC file is a link to its stored snapshot, so the change would reach every shell)",
		NoGlobalSwitchEnvVar, name)}
}

// stdinIsTerminal reports whether r (the command's stdin) is a terminal. It
// is a package variable so tests, whose stdin is always a buffer, can stub
// it alongside adcLoginRun.
var stdinIsTerminal = ui.IsTerminalReader

// guardInteractiveRefresh refuses "refresh" when stdin is not a terminal:
// the gcloud login it runs is interactive (browser hand-off, prompts, a
// pasted code with --no-launch-browser/--no-browser) and would otherwise
// hang an agent or script waiting on input that never comes.
func (a *app) guardInteractiveRefresh(name string, loginArgs []string) error {
	if stdinIsTerminal(a.in) {
		return nil
	}
	cmd := strings.Join(append([]string{"gcloud-ctx", "refresh", name}, loginArgs...), " ")
	return &refusalError{msg: fmt.Sprintf(
		"refresh needs an interactive terminal (stdin is not a TTY): it runs 'gcloud auth application-default login', which waits for a browser login; ask the user to run '%s' in their own terminal",
		cmd)}
}
