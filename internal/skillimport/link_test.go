package skillimport

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

func TestParseLink(t *testing.T) {
	gh := "https://github.com/o/r.git"
	cases := []struct {
		in   string
		want Link // Typed is not compared
		code string
	}{
		// GitHub repositories.
		{"https://github.com/o/r", Link{Kind: "git", Repo: gh}, ""},
		{"https://github.com/o/r.git", Link{Kind: "git", Repo: gh}, ""},
		{"https://github.com/o/r/", Link{Kind: "git", Repo: gh}, ""},
		{"https://github.com/o/r?tab=readme#readme", Link{Kind: "git", Repo: gh}, ""},
		{"github.com/o/r", Link{Kind: "git", Repo: gh}, ""},
		{"o/r", Link{Kind: "git", Repo: gh}, ""},
		{"github:o/r", Link{Kind: "git", Repo: gh}, ""},
		{"o/r@v1.2", Link{Kind: "git", Repo: gh, Ref: "v1.2"}, ""},
		{"o/r#dev", Link{Kind: "git", Repo: gh, Ref: "dev"}, ""},
		{"git:github.com/o/r@main", Link{Kind: "git", Repo: gh, Ref: "main"}, ""},
		{"https://github.com/o/r@v1", Link{Kind: "git", Repo: gh, Ref: "v1"}, ""},
		{"github:o/r#0123456789abcdef0123456789abcdef01234567", Link{Kind: "git", Repo: gh, Ref: "0123456789abcdef0123456789abcdef01234567"}, ""},
		// Folders and files in a repository.
		{"https://github.com/o/r/tree/main/skills/pdf", Link{Kind: "git", Repo: gh, Ref: "main", Path: "skills/pdf", RefPath: "main/skills/pdf"}, ""},
		{"https://github.com/o/r/tree/main", Link{Kind: "git", Repo: gh, Ref: "main"}, ""},
		{"https://github.com/o/r/tree/feature/x/skills/a", Link{Kind: "git", Repo: gh, Ref: "feature", Path: "x/skills/a", RefPath: "feature/x/skills/a"}, ""},
		{"https://github.com/o/r/tree/main/skills/my%20skill", Link{Kind: "git", Repo: gh, Ref: "main", Path: "skills/my skill", RefPath: "main/skills/my skill"}, ""},
		{"https://github.com/o/r/blob/main/skills/pdf/SKILL.md", Link{Kind: "git", Repo: gh, Ref: "main", Path: "skills/pdf", RefPath: "main/skills/pdf"}, ""},
		{"https://raw.githubusercontent.com/o/r/main/skills/xlsx/SKILL.md", Link{Kind: "git", Repo: gh, Ref: "main", Path: "skills/xlsx", RefPath: "main/skills/xlsx"}, ""},
		{"https://github.com/o/r/blob/main/.claude-plugin/marketplace.json", Link{Kind: "git", Repo: gh, Ref: "main", File: "marketplace.json", RefPath: "main/.claude-plugin"}, ""},
		{"https://raw.githubusercontent.com/o/r/main/.claude-plugin/marketplace.json", Link{Kind: "git", Repo: gh, Ref: "main", File: "marketplace.json", RefPath: "main/.claude-plugin"}, ""},
		{"https://github.com/o/r/commit/0123456789abcdef0123456789abcdef01234567", Link{Kind: "git", Repo: gh, Ref: "0123456789abcdef0123456789abcdef01234567"}, ""},
		// GitLab, Codeberg, others.
		{"https://gitlab.com/g/p", Link{Kind: "git", Repo: "https://gitlab.com/g/p.git"}, ""},
		{"https://gitlab.com/g/sub/p/-/tree/main/skills/a", Link{Kind: "git", Repo: "https://gitlab.com/g/sub/p.git", Ref: "main", Path: "skills/a", RefPath: "main/skills/a"}, ""},
		{"https://codeberg.org/o/r", Link{Kind: "git", Repo: "https://codeberg.org/o/r.git"}, ""},
		{"https://codeberg.org/o/r/src/branch/main/skills/a", Link{Kind: "git", Repo: "https://codeberg.org/o/r.git", Ref: "main", Path: "skills/a", RefPath: "main/skills/a"}, ""},
		{"https://git.example.com/team/skills.git", Link{Kind: "git", Repo: "https://git.example.com/team/skills.git"}, ""},
		{"https://git.example.com/team/skills.git#v2:skills/a", Link{Kind: "git", Repo: "https://git.example.com/team/skills.git", Ref: "v2", Path: "skills/a"}, ""},
		{"https://dev.azure.com/org/proj/_git/repo", Link{Kind: "git", Repo: "https://dev.azure.com/org/proj/_git/repo"}, ""},
		{"https://gist.github.com/someone/abc123", Link{Kind: "git", Repo: "https://gist.github.com/abc123.git"}, ""},
		{"git@github.com:o/r.git", Link{Kind: "git", Repo: gh, Note: "Using https://github.com/o/r (Kyro imports over https only)."}, ""},
		{"git@gitlab.com:g/p.git", Link{Kind: "git", Repo: "https://gitlab.com/g/p.git", Note: "Using https://gitlab.com/g/p (Kyro imports over https only)."}, ""},
		// skills.sh, archives, npm, marketplace entries, other apps.
		{"https://skills.sh/o/r/pdf", Link{Kind: "git", Repo: gh, Pick: []string{"pdf"}}, ""},
		{"https://example.com/x/pdf.zip", Link{Kind: "archive", URL: "https://example.com/x/pdf.zip"}, ""},
		{"https://example.com/x/pdf.skill", Link{Kind: "archive", URL: "https://example.com/x/pdf.skill"}, ""},
		{"https://example.com/x/pkg-1.0.0.tgz", Link{Kind: "archive", URL: "https://example.com/x/pkg-1.0.0.tgz"}, ""},
		{"https://github.com/o/r/archive/refs/heads/main.zip", Link{Kind: "archive", URL: "https://github.com/o/r/archive/refs/heads/main.zip"}, ""},
		{"https://codeload.github.com/o/r/zip/refs/heads/main", Link{Kind: "archive", URL: "https://codeload.github.com/o/r/zip/refs/heads/main"}, ""},
		{"npm:@scope/pkg@1.2.3", Link{Kind: "npm", Repo: "@scope/pkg", Ref: "1.2.3"}, ""},
		{"npm:pkg", Link{Kind: "npm", Repo: "pkg"}, ""},
		{"https://www.npmjs.com/package/@scope/pkg", Link{Kind: "npm", Repo: "@scope/pkg"}, ""},
		{"https://pi.dev/packages/pkg", Link{Kind: "npm", Repo: "pkg"}, ""},
		{"frontend-design@claude-plugins-official", Link{Kind: "marketplace-entry", Repo: "claude-plugins-official", Pick: []string{"frontend-design"}}, ""},
		{"pi:anti-slop-repo", Link{Kind: "harness", Harness: "pi", Pick: []string{"anti-slop-repo"}}, ""},
		{"claude:frontend-design", Link{Kind: "harness", Harness: "claude", Pick: []string{"frontend-design"}}, ""},
		{"dsh:code-review", Link{Kind: "harness", Harness: "dsh", Pick: []string{"code-review"}}, ""},
		{"https://example.com/plugins/index.json", Link{Kind: "index", URL: "https://example.com/plugins/index.json"}, ""},
		{"https://example.com/skills/x/SKILL.md", Link{Kind: "file", URL: "https://example.com/skills/x/SKILL.md", File: "SKILL.md"}, ""},
		// Refused.
		{"http://example.com/o/r.git", Link{}, "E2"},
		{"git+http://example.com/r.git", Link{}, "E2"},
		{"ssh://git@example.com/r.git", Link{}, "E3"},
		{"git@example.com:team/r.git", Link{}, "E3"},
		{"https://x:y@github.com/o/r", Link{}, "E4"},
		{"https://token@github.com/o/r", Link{}, "E4"},
		{"javascript:alert(1)", Link{}, "E1"},
		{"data:text/plain,hi", Link{}, "E1"},
		{"file://server/share/x", Link{}, "E1"},
		{"just some words", Link{}, "E1"},
		{"https://example.com/page", Link{}, "E1"},
	}
	for _, c := range cases {
		got, err := ParseLink(c.in)
		if c.code != "" {
			if Code(err) != c.code {
				t.Errorf("%q: error %v (%s), want %s", c.in, err, Code(err), c.code)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got.Typed != c.in {
			t.Errorf("%q: typed %q", c.in, got.Typed)
		}
		got.Typed = ""
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q:\n got %+v\nwant %+v", c.in, got, c.want)
		}
	}
	if _, err := ParseLink("https://x:secret-token@github.com/o/r"); err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("a token is never said back: %v", err)
	}
}

// An install command pasted from a README is read, never run.
func TestInstallCommandForms(t *testing.T) {
	cases := []struct {
		in   string
		want Link
	}{
		{"npx skills add o/r --skill x", Link{Kind: "git", Repo: "https://github.com/o/r.git", Pick: []string{"x"}}},
		{"npx skills add anthropics/skills --skill pdf -g -y -a claude-code", Link{Kind: "git", Repo: "https://github.com/anthropics/skills.git", Pick: []string{"pdf"}}},
		{"$ npx -y skills@latest add https://github.com/o/r --skill=a,b", Link{Kind: "git", Repo: "https://github.com/o/r.git", Pick: []string{"a", "b"}}},
		{"pi install npm:p", Link{Kind: "npm", Repo: "p"}},
		{"pi install git:github.com/o/r@v1 -l", Link{Kind: "git", Repo: "https://github.com/o/r.git", Ref: "v1"}},
		{"claude plugin install a@m", Link{Kind: "marketplace-entry", Repo: "m", Pick: []string{"a"}}},
		{"/plugin install a@m", Link{Kind: "marketplace-entry", Repo: "m", Pick: []string{"a"}}},
		{"/plugin marketplace add o/r", Link{Kind: "git", Repo: "https://github.com/o/r.git"}},
		{"claude plugin marketplace add https://gitlab.com/g/p", Link{Kind: "git", Repo: "https://gitlab.com/g/p.git"}},
		{"dsh plugin --profile web add github:o/r#0123456789abcdef0123456789abcdef01234567", Link{Kind: "git", Repo: "https://github.com/o/r.git", Ref: "0123456789abcdef0123456789abcdef01234567"}},
		{"pnpm add @scope/pkg", Link{Kind: "npm", Repo: "@scope/pkg"}},
		{"pnpm add dsh-foo@1.2.0", Link{Kind: "npm", Repo: "dsh-foo", Ref: "1.2.0"}},
		{"git clone https://github.com/o/r.git", Link{Kind: "git", Repo: "https://github.com/o/r.git"}},
		{"git clone --depth 1 -b dev https://github.com/o/r my-dir", Link{Kind: "git", Repo: "https://github.com/o/r.git", Ref: "dev"}},
	}
	for _, c := range cases {
		got, err := ParseLink(c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got.Command == "" {
			t.Errorf("%q: the command is kept", c.in)
		}
		got.Typed, got.Command = "", ""
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q:\n got %+v\nwant %+v", c.in, got, c.want)
		}
	}
}

func TestPnpmGitSpec(t *testing.T) {
	cases := map[string]Link{
		"git+https://git.example.com/r.git#0123456789abcdef0123456789abcdef01234567&path:/packages/bar": {Kind: "git", Repo: "https://git.example.com/r.git", Ref: "0123456789abcdef0123456789abcdef01234567", Path: "packages/bar"},
		"github:o/r#abc1234&path:/skills/x": {Kind: "git", Repo: "https://github.com/o/r.git", Ref: "abc1234", Path: "skills/x"},
		"git+https://git.example.com/r.git": {Kind: "git", Repo: "https://git.example.com/r.git"},
	}
	for in, want := range cases {
		got, err := ParseLink(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		got.Typed = ""
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q:\n got %+v\nwant %+v", in, got, want)
		}
	}
}

// A folder that is there wins over the owner/repo shorthand; a folder that
// is a git repository is still copied as a folder, git: makes it a git
// source; files name their folder.
func TestLocalPathBeatsShorthand(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "skills", "pdf", "SKILL.md"), skillMD("pdf", "PDFs.", "x"))
	write(t, filepath.Join(root, "pack.zip"), "PK")
	t.Chdir(root)
	l, err := ParseLink("skills/pdf")
	if err != nil || l.Kind != "local" || l.Repo != filepath.Join(root, "skills", "pdf") {
		t.Fatalf("a folder here: %+v %v", l, err)
	}
	its := filepath.Join("skills", "pdf", "SKILL.md") // skills\pdf\SKILL.md on Windows
	l, err = ParseLink(its)
	if err != nil || l.Kind != "local" || l.Repo != filepath.Join(root, "skills", "pdf") {
		t.Fatalf("its SKILL.md: %+v %v", l, err)
	}
	l, err = ParseLink("pack.zip")
	if err != nil || l.Kind != "archive" || l.URL != filepath.Join(root, "pack.zip") {
		t.Fatalf("an archive here: %+v %v", l, err)
	}
	if l, _ := ParseLink("acme/tools"); l.Kind != "git" || l.Repo != "https://github.com/acme/tools.git" {
		t.Fatalf("no folder: the shorthand %+v", l)
	}
	if l, err := ParseLink("git:" + filepath.Join(root, "skills")); err != nil || l.Kind != "git" || l.Repo != filepath.Join(root, "skills") {
		t.Fatalf("git: a folder: %+v %v", l, err)
	}
	home := t.TempDir()
	write(t, filepath.Join(home, ".pi", "agent", "skills", "x", "SKILL.md"), skillMD("x", "X.", "x"))
	if l, err := parseLinkIn("~/.pi/agent/skills", "", home); err != nil || l.Kind != "local" || l.Repo != filepath.Join(home, ".pi", "agent", "skills") {
		t.Fatalf("~/: %+v %v", l, err)
	}
	os.Chdir(t.TempDir())
}

// An http link to GitHub, GitLab or Codeberg is taken as its https one,
// and said so; any other http link is refused.
func TestHTTPLinkToGitHubIsHTTPS(t *testing.T) {
	l, err := ParseLink("http://github.com/anthropics/skills")
	if err != nil || l.Kind != "git" || l.Repo != "https://github.com/anthropics/skills.git" || !strings.Contains(l.Note, "Using https://github.com/anthropics/skills (Kyro fetches over https only).") {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := ParseLink("http://codeberg.org/o/r/src/branch/main/skills/x"); err != nil {
		t.Fatalf("codeberg: %v", err)
	}
	if _, err := ParseLink("http://example.com/o/r"); Code(err) != "E2" {
		t.Fatalf("another host: %v", err)
	}
}

// A host's sign-in request (GitHub's answer for a repository that is not
// there, or a private one) leads with the likely typo; the git command to
// check a private one is Kyro Code's only, a terminal's.
func TestSignInErrorLeadsWithTypo(t *testing.T) {
	repo := "https://github.com/anthropics/no-such-repo-xyz"
	if got := errSignIn("github.com", repo).Error(); !strings.HasPrefix(got, "Nothing found at "+repo+": check the link for a typo.") || !strings.Contains(got, "git ls-remote "+repo) {
		t.Fatalf("Kyro Code: %s", got)
	}
	was := product.Get()
	product.Set(product.KyroDesktop)
	defer product.Set(was)
	if got := errSignIn("github.com", repo).Error(); !strings.HasPrefix(got, "Nothing found at "+repo+": check the link for a typo.") || strings.Contains(got, "git ls-remote") || strings.Contains(got, "terminal") {
		t.Fatalf("Kyro Desktop: %s", got)
	}
}

// pi's git: form with a query is refused as a link with a sign-in in it,
// and the query is never said back.
func TestPiGitQueryRefused(t *testing.T) {
	_, err := ParseLink("git:example.invalid/o/r?token=abc123secretvalue")
	if Code(err) != "E4" || strings.Contains(err.Error(), "abc123") {
		t.Fatalf("%v", err)
	}
	if l, err := ParseLink("git:github.com/o/r@v1"); err != nil || l.Ref != "v1" {
		t.Fatalf("a plain one: %+v %v", l, err)
	}
}
