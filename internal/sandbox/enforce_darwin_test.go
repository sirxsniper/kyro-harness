package sandbox

import "testing"

// needGuard is needSandbox: the profile shuts a folder inside an open one too.
func needGuard(t *testing.T) { t.Helper(); needSandbox(t) }
