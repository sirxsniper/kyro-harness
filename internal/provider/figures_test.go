package provider

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Context sizes read as people say them: binary sizes as K and M, round
// thousands as written, anything else rounded.
func TestContextSize(t *testing.T) {
	for n, want := range map[int]string{
		0: "", -5: "",
		1_048_576: "1M", 2_097_152: "2M",
		262_144: "256K", 131_072: "128K", 163_840: "160K", 32_768: "32K", 65_536: "64K",
		200_000: "200K", 128_000: "128K", 400_000: "400K", 256_000: "256K",
		1_000_000: "1M", 1_500_000: "1.5M", 2_000_000: "2M", 999_999: "1M", 999_400: "999K",
		131_000: "131K", 8_192: "8K", 4_097: "4K",
	} {
		if got := ContextSize(n); got != want {
			t.Errorf("ContextSize(%d) = %q, want %q", n, got, want)
		}
	}
}

// Kyro Desktop writes thousands with a small k, as its window writes every
// token figure; millions stay M.
func TestContextSizeInKyroDesktop(t *testing.T) {
	product.Set(product.KyroDesktop)
	t.Cleanup(func() { product.Set(product.KyroCode) })
	for n, want := range map[int]string{131_072: "128k", 65_536: "64k", 200_000: "200k", 1_048_576: "1M", 1_500_000: "1.5M"} {
		if got := ContextSize(n); got != want {
			t.Errorf("ContextSize(%d) = %q, want %q", n, got, want)
		}
	}
}

// A row's description: its first line, spaces made one, control characters
// dropped, cut at a word near 160 cells; none when the row gives none.
func TestDescriptionRead(t *testing.T) {
	row := func(d any) ModelInfo {
		r := map[string]any{"id": "velo", "context_length": 1_048_576}
		if d != nil {
			r["description"] = d
		}
		return parseModel(r)
	}
	if got := row("  Quickest for everyday questions,\t drafts and chat.\nSecond line.").Description; got != "Quickest for everyday questions, drafts and chat." {
		t.Fatalf("first line: %q", got)
	}
	if got := row("Bell\x07 and \x1b[31mred‮ text").Description; got != "Bell and [31mred text" {
		t.Fatalf("controls: %q", got)
	}
	if got := row(nil).Description; got != "" {
		t.Fatalf("missing: %q", got)
	}
	if got := row(42).Description; got != "" {
		t.Fatalf("not a string: %q", got)
	}
	long := strings.Repeat("word ", 40) + "end" // 203 cells
	got := row(long).Description
	if !strings.HasSuffix(got, "…") || cellsOf(got) > DescriptionMax || cellsOf(got) < DescriptionMax*2/3 || strings.Contains(got, " …") {
		t.Fatalf("long: %d cells %q", cellsOf(got), got)
	}
	if got := CutWords("careful answers, reads pictures.", 23); got != "careful answers…" {
		t.Fatalf("cut at a word with the comma dropped: %q", got)
	}
	if got := CutWords(strings.Repeat("x", 30), 10); got != "xxxxxxxxx…" {
		t.Fatalf("no space: %q", got)
	}
}

func cellsOf(s string) int { return len([]rune(s)) }

// Summary is the short form: the context size and native tool calls.
func TestSummaryShort(t *testing.T) {
	m := ModelInfo{ID: "velo", Context: 1_048_576, ToolsNative: true, Vision: true, MaxOutput: 1_048_576,
		EffortLevels: []string{"low", "high"}, DefaultEffort: "high", LoadReported: true}
	if got := m.Summary(); got != "1M context · tools" {
		t.Fatalf("Summary = %q", got)
	}
	if got := (ModelInfo{ID: "x"}).Summary(); got != "context not said (32K assumed)" {
		t.Fatalf("no context: %q", got)
	}
	if got := (ModelInfo{Context: 262_144}).Figures(); len(got) != 1 || got[0] != "256K context" {
		t.Fatalf("Figures = %q", got)
	}
}
