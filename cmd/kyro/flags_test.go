package main

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

func TestParseFlags(t *testing.T) {
	f, err := parseFlags([]string{"-C", "/work/proj", "sessions"})
	if err != nil || f.command == nil || f.prompt != "" || f.dir != "/work/proj" {
		t.Fatalf("a command after the flags must run as that command in the folder, not as a task: %+v %v", f, err)
	}
	f, err = parseFlags([]string{"--mode", "auto", "uninstall", "--all", "-y"})
	if err != nil || f.command == nil || f.prompt != "" {
		t.Fatalf("uninstall after a flag: %+v %v", f, err)
	}
	f, err = parseFlags([]string{"-C", "x", "fix", "the", "tests"})
	if err != nil || f.command != nil || f.prompt != "fix the tests" {
		t.Fatalf("plain words are a task: %+v %v", f, err)
	}
	f, err = parseFlags([]string{"-p", "sessions", "--output", "json"})
	if err != nil || f.command != nil || f.prompt != "sessions" || f.output != "json" {
		t.Fatalf("-p is always a task: %+v %v", f, err)
	}
	if _, err := parseFlags([]string{"--outptu", "json", "-p", "x"}); err == nil {
		t.Fatal("an unknown flag must be an error, so scripts see a non-zero exit")
	}
	if f, err := parseFlags([]string{"-C", "x", "-h"}); err != nil || f.command == nil {
		t.Fatalf("-h after a flag shows the help: %v", err)
	}
}

func TestKeyState(t *testing.T) {
	t.Setenv("KYRO_SWEEP_KEY", "")
	if got := keyState(config.Provider{KeyEnv: "KYRO_SWEEP_KEY"}); got != "no key: KYRO_SWEEP_KEY is not set" {
		t.Fatalf("a missing key must be named, got %q", got)
	}
	t.Setenv("KYRO_SWEEP_KEY", "sk-abcdefghijklmnop")
	if got := keyState(config.Provider{KeyEnv: "KYRO_SWEEP_KEY"}); !strings.HasPrefix(got, "key ") || strings.Contains(got, "abcdefghijklmnop") {
		t.Fatalf("a key is shown masked, got %q", got)
	}
	if got := keyState(config.Provider{}); got != "no key needed" {
		t.Fatalf("got %q", got)
	}
}
