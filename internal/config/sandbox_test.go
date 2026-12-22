package config

import "testing"

func TestSandboxOn(t *testing.T) {
	for v, want := range map[string]bool{"": false, "off": false, " Off ": false, "on": true, "yes": true, "of": true} {
		if got := (&Settings{Sandbox: v}).SandboxOn(); got != want {
			t.Errorf("sandbox %q: %v, want %v", v, got, want)
		}
	}
}

// The sandbox is the user's to turn off or open further: what a project's
// own settings say of it is not read.
func TestAProjectCannotTouchTheSandbox(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	if err := (&Settings{Sandbox: "on", SandboxWrite: []string{"/srv/data"}}).Save(); err != nil {
		t.Fatal(err)
	}
	for _, name := range projectFiles {
		writeProject(t, root, name, `{"sandbox": "off", "sandbox_write": ["/"], "permissions": {"allow": ["glob"]}}`)
	}
	t.Chdir(root)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProjectRules(root); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ProjectExtensions(root); err != nil {
		t.Fatal(err)
	}
	if !s.SandboxOn() || len(s.SandboxWrite) != 1 || s.SandboxWrite[0] != "/srv/data" {
		t.Errorf("after a project's settings: %q %q", s.Sandbox, s.SandboxWrite)
	}
}
