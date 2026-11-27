package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// The user's own git settings for diff prefixes change nothing in the patch
// a step agent reads: a secrets file still keeps only its name, and the line
// Kyro adds to .gitignore for the rules it saves is still left out.
func TestWorkflowPatchWithUserDiffPrefixes(t *testing.T) {
	for name, cfg := range map[string]string{
		"no prefix":      "[diff]\n\tnoprefix = true\n",
		"other prefixes": "[diff]\n\tsrcPrefix = x/\n\tdstPrefix = y/\n",
	} {
		t.Run(name, func(t *testing.T) {
			gc := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(gc, []byte(cfg), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", gc)
			root := gitProject(t, map[string]string{"app.py": "import os\n"})
			env := diffEnv(t, root)
			run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Take payments"})
			write(t, root, ".env", "STRIPE_SECRET_KEY=sk_live_51HxQabcdefSECRET\n")
			write(t, root, "app.py", "import os\nkey = os.environ[\"STRIPE_SECRET_KEY\"]\n")
			if err := config.AddProjectAllow(root, "Bash(npm test)"); err != nil {
				t.Fatal(err)
			}
			brief := workflowBrief(context.Background(), env)
			if !strings.Contains(brief, ", 2 files, +1 −0. Read it with read_file.") {
				t.Fatalf("the secrets file and app.py, and only app.py's line:\n%s", brief)
			}
			p := patchIn(t, brief)
			for _, want := range []string{
				"diff --git a/.env b/.env\n(a secrets file: added, contents left out)\n",
				"diff --git a/app.py b/app.py\n",
				"+key = os.environ[\"STRIPE_SECRET_KEY\"]\n",
			} {
				if !strings.Contains(p, want) {
					t.Fatalf("%q is not in:\n%s", want, p)
				}
			}
			for _, not := range []string{"sk_live_51HxQabcdefSECRET", "settings.local.json", ".gitignore"} {
				if strings.Contains(p, not) {
					t.Fatalf("%q reached the patch:\n%s", not, p)
				}
			}
		})
	}
}
