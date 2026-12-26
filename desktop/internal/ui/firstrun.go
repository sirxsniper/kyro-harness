package ui

import "github.com/sirxsniper/kyro-harness/desktop/internal/api"

// The first run's offer to copy Kyro Code's servers, keys, sign-ins and
// files, reading ~/.kyro and never changing it. Built in the services
// phase (docs/desktop/PLAN.md, S3).

// ImportOffer says what Kyro Code's folder holds that can be copied.
func (d *Desktop) ImportOffer() (api.ImportOffer, error) { return api.ImportOffer{}, nil }

// Import copies what was chosen.
func (d *Desktop) Import(choice api.ImportChoice) (api.ImportResult, error) {
	return api.ImportResult{}, errNotYet
}

// DeclineImport records that the offer was declined.
func (d *Desktop) DeclineImport() error {
	d.prefs.Change(func(v *api.Prefs) { v.ImportDeclined = true })
	return nil
}
