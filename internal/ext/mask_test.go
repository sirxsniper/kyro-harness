package ext

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

const testKey = "s3cr3t9f8e7d6c5b4a3210"

func TestSecretsAreFoundAndMasked(t *testing.T) {
	for _, c := range []struct {
		name, value string
		secret      bool
		shown       string
	}{
		{"GITHUB_TOKEN", testKey, true, "••••3210"},
		{"DB_PASSWORD", "hunter2", true, config.Mask("")},
		{"SETTING", testKey, true, "••••3210"},
		{"GITHUB_TOKEN", "${GITHUB_TOKEN}", false, "${GITHUB_TOKEN}"},
		{"Authorization", "Bearer ${DOCS_TOKEN}", false, "Bearer ${DOCS_TOKEN}"},
		{"Authorization", "Bearer " + testKey, true, "Bearer ••••3210"},
		{"LANG", "en_GB.UTF-8", false, "en_GB.UTF-8"},
		{"ROOT", "/srv/data2024/files", false, "/srv/data2024/files"},
		{"ROOT", `C:\data2024\files`, false, `C:\data2024\files`},
		{"BASE", "https://docs2.example.com/v1", false, "https://docs2.example.com/v1"},
		{"EMPTY_KEY", "", false, ""},
	} {
		if got := IsSecret(c.name, c.value); got != c.secret {
			t.Errorf("IsSecret(%s, %s) = %v", c.name, c.value, got)
		}
		if got := MaskValue(c.name, c.value); got != c.shown {
			t.Errorf("MaskValue(%s, %s) = %q, want %q", c.name, c.value, got, c.shown)
		}
	}
	if got := ReplaceSecret("Authorization", "Bearer "+testKey, "${T}"); got != "Bearer ${T}" {
		t.Errorf("ReplaceSecret = %q", got)
	}
}

// No part of a server's settings shows a key, and settings with ${NAME}
// show as they are.
func TestMaskServer(t *testing.T) {
	for _, c := range []config.MCPServer{
		{Command: "npx", Args: []string{"-y", "thing", "--api-key", testKey}},
		{Command: "npx", Args: []string{"--token=" + testKey}},
		{Command: "npx", Args: []string{"mcp-remote", "https://x.example/mcp", "--header", "Authorization: Bearer " + testKey}},
		{Command: "npx", Args: []string{"mcp-remote", "https://x.example/mcp?api_key=" + testKey}},
		{Command: "npx", Args: []string{"-y", "thing", testKey}},
		{Command: "npx", Args: []string{"--account", "acc_" + testKey}},
		{URL: "https://user:" + testKey + "@x.example/mcp"},
		{URL: "https://x.example/mcp?token=" + testKey + "&a=1"},
		{URL: "https://x.example/s/" + testKey + "/mcp"},
	} {
		if got := Target(c); strings.Contains(got, testKey) || strings.Contains(got, "s3cr3t") {
			t.Errorf("shown: %s", got)
		}
		if !SecretInTarget(c) {
			t.Errorf("no secret found in %v %s", c.Args, c.URL)
		}
	}
	plain := config.MCPServer{Command: "npx", Args: []string{"-y", "@scope/server-github2", "--token", "${T}", "--root", "/srv/data2024", "mcp-server-with-a-long-name-2024"}, Env: map[string]string{"T": "${T}"}}
	if SecretInTarget(plain) || Target(plain) != "npx -y @scope/server-github2 --token ${T} --root /srv/data2024 mcp-server-with-a-long-name-2024" {
		t.Errorf("changed: %s", Target(plain))
	}
	// Colours and line breaks in a project's file never reach the terminal.
	if got := Target(config.MCPServer{Command: "a\x1b[2J\nb"}); got != "a b" {
		t.Errorf("target = %q", got)
	}
}

// What a failed server says is shown without the keys it was given.
func TestServerHider(t *testing.T) {
	t.Setenv("KYRO_TEST_REF", "from-the-environment-1")
	hide := serverHider(config.MCPServer{Command: "x", Args: []string{"--password", "correct-horse"},
		Env: map[string]string{"API_KEY": "abcdefgh", "OTHER_TOKEN": "${KYRO_TEST_REF}", "LANG": "en_GB"}})
	got := hide("bad key abcdefgh for en_GB\r\nand from-the-environment-1, correct-horse\x1b[31m!\x1b[0m")
	for _, s := range []string{"abcdefgh", "from-the-environment", "correct-horse", "\x1b", "\r"} {
		if strings.Contains(got, s) {
			t.Errorf("%q is left in %q", s, got)
		}
	}
	if !strings.Contains(got, "for en_GB\nand ") {
		t.Errorf("more was hidden than needed: %q", got)
	}
}

func TestUnsetVars(t *testing.T) {
	t.Setenv("KYRO_TEST_REF", "x")
	got := UnsetVars(config.MCPServer{Command: "${KYRO_TEST_REF}/run", Args: []string{"${KYRO_TEST_NONE_B}"}, Env: map[string]string{"A": "${KYRO_TEST_NONE_A} ${KYRO_TEST_NONE_B}"}})
	if strings.Join(got, ",") != "KYRO_TEST_NONE_A,KYRO_TEST_NONE_B" {
		t.Errorf("got %v", got)
	}
}
