package main

import (
	"context"
	"fmt"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// loadModel asks the server of c, a Kyro console, to load c in place of the
// model it runs, as the user agreed to in /model, telling progress each
// step's text.
func loadModel(ctx context.Context, s *config.Settings, c tui.ModelChoice, progress func(string)) error {
	p, ok := s.Provider(c.Provider)
	if !ok {
		return fmt.Errorf("no server named %q", c.Provider)
	}
	_, err := clientFor(p, s).Load(ctx, c.Info.ID, progress)
	return err
}
