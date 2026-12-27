//go:build portable

// The portable build: one program file that carries its session core,
// put once beside it (Kyro Desktop Data\bin\core-<version>.exe), its home
// beside it too (Kyro Desktop Data). Built by scripts/package.ps1 with
// -tags portable after the core is in bin\.

package main

import (
	_ "embed"
	"os"
	"path/filepath"

	"github.com/sirxsniper/kyro-harness/desktop/internal/ui"
)

//go:embed bin/kyro-desktop-core.exe
var coreExe []byte

func init() {
	ui.ForcePortable = true
	ui.ExtractCore = func(dir string) (string, error) {
		p := filepath.Join(dir, "core-"+ui.Version+".exe")
		if st, err := os.Stat(p); err == nil && st.Size() == int64(len(coreExe)) {
			return p, nil
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		tmp := p + ".part"
		if err := os.WriteFile(tmp, coreExe, 0o700); err != nil {
			return "", err
		}
		if err := os.Rename(tmp, p); err != nil {
			os.Remove(tmp)
			return "", err
		}
		return p, nil
	}
}
