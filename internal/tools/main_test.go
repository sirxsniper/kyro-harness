package tools

import (
	"os"
	"testing"
)

// The tests run git as a fresh install would: the user's own settings
// (signed commits, line end conversion, which untracked files status
// lists) are left out, and commits have an author. A test that wants a
// setting of its own sets GIT_CONFIG_GLOBAL itself. Started with
// KYRO_TEST_FAKE_BROWSER, the test program is a browser (testBrowser).
func TestMain(m *testing.M) {
	if mode := os.Getenv("KYRO_TEST_FAKE_BROWSER"); mode != "" {
		os.Exit(testBrowser(mode))
	}
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME":     "t",
		"GIT_AUTHOR_EMAIL":    "t@example.com",
		"GIT_COMMITTER_NAME":  "t",
		"GIT_COMMITTER_EMAIL": "t@example.com",
	} {
		os.Setenv(k, v)
	}
	os.Exit(m.Run())
}
