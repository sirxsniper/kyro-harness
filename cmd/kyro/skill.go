package main

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
)

// skillUsage is kyro skill's help.
const skillUsage = `Skills are instructions the model loads when a task needs one. Add them from a link, or from Claude Code, pi or
DeepSeek Harness on this computer.

Usage:
  kyro skill add <link|folder|harness:name>   install (shows what it adds and asks first)
  kyro skill list [--details]                 every skill: on or off, where it is from
  kyro skill on <name> [--bundle]             turn one on (enable works too)
  kyro skill off <name> [--bundle]            turn one off without removing it (disable works too);
                                              --bundle turns a whole import off (its commands, agents, hooks too)
  kyro skill update [bundle] [--check]        bring imports up to date (shows the changes and asks)
  kyro skill remove <name|bundle>             uninstall
  kyro skill rollback <bundle>                go back to the version before the last update
  kyro skill programs on|off <bundle>         let an import's hooks and MCP servers run, or stop them
  kyro skill find [claude|pi|dsh|agents|codex] skills in other tools on this computer
  kyro skill link <folder|claude|pi|dsh|agents|codex>   use another tool's skills in place (other_skills)
  kyro skill unlink <folder|harness>

Options for add:
  --pick a,b     take only these (skills or plugins of a collection or marketplace)
  --all          take everything without asking which
  --ref <ref>    a branch, tag or commit
  --name <name>  the bundle's name
  --project      this project's .kyro/plugins instead of yours (a trusted folder only)
  --with-programs  turn its hooks and MCP servers on (after you saw them)
  -y, --yes      do not ask

Links: GitHub/GitLab/Codeberg repos and their tree/blob/raw links, owner/repo, git:host/path@ref (pi), github:o/r#sha
(dsh), https .zip/.skill/.tgz, npm:<package>, name@marketplace, a folder, claude:/pi:/dsh:/agents:<name>.
A running session picks changes up in its next new conversation (/reload or /skills applies them at once).
`

// runSkill is kyro skill (and kyro skills).
func runSkill(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(skillUsage)
		return nil
	}
	fmt.Fprint(os.Stderr, skillUsage)
	return fmt.Errorf("kyro skill %s is not available in this build yet", strings.Join(args[:1], " "))
}

// newImporter is the import engine for this app's settings: imports go to
// config.ImportsDir (Kyro Code's plugins folder; Kyro Desktop's own or, when
// it shares, Kyro Code's).
func newImporter(s *config.Settings) *skillimport.Engine {
	home, _ := os.UserHomeDir()
	return skillimport.New(skillimport.Options{
		Settings: s, UserDir: config.ImportsDir(s), ProjectDir: config.ProjectPluginsDir, Trusted: config.IsTrusted,
		Home: home, Git: "git", HTTP: http.DefaultClient,
	})
}

// skillInstaller is what the skill tool installs with (nil: it says it
// cannot, until the import engine is in).
func skillInstaller(e *skillimport.Engine) ext.Installer {
	return nil
}
