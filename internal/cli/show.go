package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sakajunquality/gcloud-ctx/internal/adc"
	"github.com/sakajunquality/gcloud-ctx/internal/gcloud"
)

func newShowCmd() *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:               "show [NAME]",
		Short:             "Show context details, including impersonation and ADC status",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeContextNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(output, cmd.Flags().Changed("output"))
			if err != nil {
				return err
			}
			a, err := newApp(cmd)
			if err != nil {
				return err
			}
			var name string
			if len(args) == 1 {
				name = args[0]
			}
			return a.show(name, format)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "output format: text (default) or json")
	return cmd
}

// Stored-ADC states for showView.StoredADC.State.
const (
	storedADCNone        = "none"
	storedADCUnparseable = "unparseable"
	storedADCPresent     = "present"
)

// Live-ADC states for showView.LiveADC.
const (
	liveADCNotPresent        = "not_present"
	liveADCMatchesStored     = "matches_stored"
	liveADCDiffersFromStored = "differs_from_stored"
)

// showView is everything "show" reports about a context, and is also the
// stable JSON schema of "show -o json". Every string field holds sanitized
// display text; an unset value is JSON null (never "-"), and Delegates is
// always an array ([] when there are none). It never carries credential
// material: only the stored credential's type and impersonation target.
type showView struct {
	Name                string        `json:"name"`
	Active              bool          `json:"active"`
	Account             *string       `json:"account"`
	Project             *string       `json:"project"`
	Region              *string       `json:"region"`
	Zone                *string       `json:"zone"`
	ImpersonationTarget *string       `json:"impersonation_target"`
	Delegates           []string      `json:"delegates"`
	StoredADC           storedADCView `json:"stored_adc"`
	// LiveADC compares the live ADC file with the stored snapshot; null
	// when there's no parseable snapshot to compare against.
	LiveADC *string `json:"live_adc"`
}

// storedADCView describes a context's stored ADC snapshot.
type storedADCView struct {
	// State is "none", "unparseable", or "present".
	State string `json:"state"`
	// Type is the snapshot's credential type when State is "present".
	Type *string `json:"type"`
	// ImpersonationTarget is the service account an
	// impersonated_service_account snapshot impersonates, parsed from its
	// impersonation URL.
	ImpersonationTarget *string `json:"impersonation_target"`
}

// show implements "gcloud-ctx show [NAME]": defaults NAME to the current
// context, and prints properties, impersonation target, and stored-vs-live
// ADC status — as aligned text, or as one showView JSON object.
func (a *app) show(name string, format outputFormat) error {
	// The active lookup is needed to default NAME and for JSON's "active"
	// field. Text output of an explicitly named context uses neither, so an
	// unreadable active_config must not fail it.
	effective, err := a.gs.EffectiveActiveName()
	if err != nil && (name == "" || format == outputJSON) {
		return err
	}
	if name == "" {
		if effective == "" {
			return fmt.Errorf("no active configuration set")
		}
		name = effective
	}

	if format == outputText {
		// Printed before the existence check, as it always has been.
		fmt.Fprintf(a.out, "Context:       %s\n", sanitize(name))
	}

	v, err := a.collectShow(name, name == effective)
	if err != nil {
		// A failure reading the ADC half still leaves the properties known;
		// text mode prints them before reporting the error, as it always
		// has. JSON prints nothing: a partial object would look complete.
		if v != nil && format == outputText {
			a.renderShowProps(v)
		}
		return err
	}

	if format == outputJSON {
		if err := writeJSON(a.out, v); err != nil {
			return err
		}
	} else {
		a.renderShowText(v)
	}
	warnEnv(a.errw)
	return nil
}

// collectShow gathers the showView for name (which must exist, or be NONE).
func (a *app) collectShow(name string, active bool) (*showView, error) {
	v := &showView{
		Name:      sanitize(name),
		Active:    active,
		Delegates: []string{},
		StoredADC: storedADCView{State: storedADCNone},
	}
	if gcloud.IsNone(name) {
		return v, nil
	}

	exists, err := a.gs.Exists(name)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, &gcloud.NotExistError{Name: name}
	}

	props, err := a.gs.GetProperties(name)
	if err != nil {
		return nil, err
	}
	target, delegates := splitImpersonationChain(props.ImpersonateServiceAccount)
	v.Account = optString(sanitize(props.Account))
	v.Project = optString(sanitize(props.Project))
	v.Region = optString(sanitize(props.Region))
	v.Zone = optString(sanitize(props.Zone))
	v.ImpersonationTarget = optString(sanitize(target))
	for _, d := range delegates {
		v.Delegates = append(v.Delegates, sanitize(d))
	}

	if err := a.collectADCStatus(name, v); err != nil {
		return v, err // v still carries the properties; see show
	}
	return v, nil
}

// collectADCStatus fills in v's stored- and live-ADC fields. Only the
// snapshot's type and impersonation target are read out of it — every
// string that came from the file is sanitized before display.
func (a *app) collectADCStatus(name string, v *showView) error {
	hasADC, err := a.ss.HasADC(name)
	if err != nil {
		return err
	}
	if !hasADC {
		return nil
	}

	data, err := a.ss.LoadADC(name)
	if err != nil {
		return err
	}
	cred, err := adc.Parse(data)
	if err != nil {
		v.StoredADC.State = storedADCUnparseable
		return nil
	}
	v.StoredADC.State = storedADCPresent
	v.StoredADC.Type = optString(sanitize(string(cred.Type())))
	if cred.Type() == adc.TypeImpersonatedServiceAccount {
		if target, err := cred.TargetServiceAccount(); err == nil {
			v.StoredADC.ImpersonationTarget = optString(sanitize(target))
		}
	}

	live := liveADCNotPresent
	if _, err := os.Stat(a.liveADCPath()); err == nil {
		storedADCPath, err := a.ss.ADCPath(name)
		if err != nil {
			return err
		}
		identical, err := adc.FilesIdentical(a.liveADCPath(), storedADCPath)
		if err != nil {
			return err
		}
		live = liveADCDiffersFromStored
		if identical {
			live = liveADCMatchesStored
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	v.LiveADC = &live
	return nil
}

// renderShowText prints v in show's text layout, minus the "Context:" line
// (printed by show itself). NONE has no Delegates line and never has a
// stored ADC.
func (a *app) renderShowText(v *showView) {
	a.renderShowProps(v)
	a.renderShowADC(v)
}

// renderShowProps prints the property lines of show's text layout.
func (a *app) renderShowProps(v *showView) {
	str := showStr
	fmt.Fprintf(a.out, "Account:       %s\n", str(v.Account))
	fmt.Fprintf(a.out, "Project:       %s\n", str(v.Project))
	fmt.Fprintf(a.out, "Region:        %s\n", str(v.Region))
	fmt.Fprintf(a.out, "Zone:          %s\n", str(v.Zone))
	fmt.Fprintf(a.out, "Impersonation: %s\n", str(v.ImpersonationTarget))
	if v.Name != gcloud.NoneConfig {
		fmt.Fprintf(a.out, "Delegates:     %s\n", dash(strings.Join(v.Delegates, ", ")))
	}
}

// showStr renders an optional field in show's text layout.
func showStr(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}

// renderShowADC prints the stored/live ADC lines of show's text layout.
func (a *app) renderShowADC(v *showView) {
	switch v.StoredADC.State {
	case storedADCNone:
		fmt.Fprintln(a.out, "Stored ADC:    none")
		return
	case storedADCUnparseable:
		fmt.Fprintln(a.out, "Stored ADC:    unparseable")
		return
	}
	typ := ""
	if v.StoredADC.Type != nil {
		typ = *v.StoredADC.Type
	}
	fmt.Fprintf(a.out, "Stored ADC:    %s\n", typ)
	if v.StoredADC.ImpersonationTarget != nil {
		fmt.Fprintf(a.out, "Impersonating: %s\n", *v.StoredADC.ImpersonationTarget)
	}
	if v.LiveADC == nil {
		return
	}
	switch *v.LiveADC {
	case liveADCNotPresent:
		fmt.Fprintln(a.out, "Live ADC:      not present")
	case liveADCMatchesStored:
		fmt.Fprintln(a.out, "Live ADC:      matches stored")
	default:
		fmt.Fprintln(a.out, "Live ADC:      differs from stored")
	}
}
