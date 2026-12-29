package ui

import (
	"strings"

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
	// Each problem by name: the log said only "1 problems", and a report
	// from it could not tell a server to sign in to again from a failure
	// (kd-014). The engine's lines name servers and files, never a key.
	switch n := len(res.Problems); n {
	case 0:
		d.log.info("import: %d copied", len(res.Copied))
	default:
		word := "problems"
		if n == 1 {
			word = "problem"
		}
		d.log.info("import: %d copied, %d %s: %s", len(res.Copied), n, word, strings.Join(shortLines(res.Problems, 200), " | "))
	}
	d.emit(api.EvProjects, nil)
	return res, nil
}

// shortLines are lines cut at most runes each, each on one line (a line
// break in a problem would start what reads as another log line).
func shortLines(lines []string, most int) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		l = strings.Join(strings.Fields(l), " ")
		if r := []rune(l); len(r) > most {
			l = string(r[:most-1]) + "…"
		}
		out[i] = strings.TrimSpace(l)
	}
	return out
}

// DeclineImport records that the offer was declined.
func (d *Desktop) DeclineImport() error {
	d.prefs.Change(func(v *api.Prefs) { v.ImportDeclined = true })
	return nil
}
