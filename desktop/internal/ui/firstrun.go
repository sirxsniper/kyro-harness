package ui

import (
	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// The first run's offer to copy what Kyro Code has into Kyro Desktop's own
// folder: the engine does it (internal/desktop/tool, importer.go), reading
// Kyro Code's folder and never changing it. Kyro account sign-ins are not
// copied (a shared one would sign Kyro Code out): ImportServer.SignedIn
// says to sign in again.

// ImportOffer says what Kyro Code's folder holds that can be copied.
func (d *Desktop) ImportOffer() (api.ImportOffer, error) {
	off := api.ImportOffer{Servers: []api.ImportServer{}}
	err := d.runTool(map[string]any{"op": "import_offer", "declined": d.prefs.Get().ImportDeclined}, &off)
	if off.Servers == nil {
		off.Servers = []api.ImportServer{}
	}
	return off, err
}

// Import copies what was chosen.
func (d *Desktop) Import(choice api.ImportChoice) (api.ImportResult, error) {
	res := api.ImportResult{Copied: []string{}, Problems: []string{}}
	if err := d.runTool(map[string]any{"op": "import", "choice": choice}, &res); err != nil {
		return res, err
	}
	d.log.info("import: %d copied, %d problems", len(res.Copied), len(res.Problems))
	d.emit(api.EvProjects, nil)
	return res, nil
}

// DeclineImport records that the offer was declined.
func (d *Desktop) DeclineImport() error {
	d.prefs.Change(func(v *api.Prefs) { v.ImportDeclined = true })
	return nil
}
