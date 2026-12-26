import { describe, expect, it, vi } from "vitest";
import { contextColor, contextFigures, contextSize, tokens, windowSize } from "./context";
import { wordsFlow, wordsRest } from "./flowing";
import { duration, resetsAt } from "./format";
import { toolLook } from "./icons";
import { pixels } from "./wordmark";
import { ownID, themeCSS } from "./owntheme";
import { tokens as composerTokens } from "../../areas/composer/format";
import { tokens as panelTokens } from "../../areas/panel/lib/format";

describe("context", () => {
  it("follows the spec's worked colours", () => {
    expect(contextColor(38 / 230)).toBe("#73B6F4");
    expect(contextColor(0.5)).toBe("#7ACDC4");
    expect(contextColor(0.8)).toBe("#F8A04E");
    expect(contextColor(0.95)).toBe("#FD785A");
    expect(contextColor(1.2)).toBe("#FF6B5E");
  });

  it("says what is left", () => {
    expect(contextFigures(38000, 256000, 230000).leftText).toBe("192k left until compaction");
    expect(contextFigures(240000, 256000, 230000).leftText).toBe("compacts at its next step");
    expect(tokens(1_000_000)).toBe("1M");
    // the composer's figures: a tenth below 10k (6.9k, never 7k beside 6.9k)
    expect(tokens(6_900)).toBe("6.9k");
    expect(tokens(9_960)).toBe("10k");
    expect(tokens(38_400)).toBe("38k");
    expect(tokens(950)).toBe("950");
  });

  it("writes token figures one way everywhere: counts to a tenth below 10k, windows as the engine does", () => {
    expect(tokens(7_400)).toBe("7.4k");
    expect(tokens(8_300)).toBe("8.3k");
    expect(tokens(38_400)).toBe("38k");
    expect(tokens(950)).toBe("950");
    expect(windowSize(131_072)).toBe("128k");
    expect(windowSize(65_536)).toBe("64k");
    expect(windowSize(262_144)).toBe("256k");
    expect(windowSize(1_048_576)).toBe("1M");
    expect(windowSize(200_000)).toBe("200k");
    expect(windowSize(1_000_000)).toBe("1M");
  });

  it("names a window as the engine does", () => {
    expect(contextSize(131_072)).toBe("128k");
    expect(contextSize(65_536)).toBe("64k");
    expect(contextSize(32_000)).toBe("32k");
    expect(contextSize(262_144)).toBe("256k");
    expect(contextSize(1_048_576)).toBe("1M");
    expect(contextSize(1_000_000)).toBe("1M");
    expect(contextSize(0)).toBe("");
  });

  it("writes a token count one way, the status bar's as the composer's", () => {
    expect([7_400, 7_000, 9_960, 38_400, 131_072, 999_700, 1_250_000, 612].map(tokens)).toEqual(["7.4k", "7k", "10k", "38k", "131k", "1M", "1.3M", "612"]);
    expect(tokens(undefined)).toBe("…");
  });

  it("writes a token count one way everywhere (the status bar, the message box, the panel)", () => {
    expect([950, 7_300, 9_960, 38_400, 262_144, 999_600, 1_048_576, 1_210_000, 12_300_000].map(tokens)).toEqual(["950", "7.3k", "10k", "38k", "262k", "1M", "1M", "1.2M", "12M"]);
    for (const n of [950, 7_300, 38_400, 1_048_576]) expect(composerTokens(n)).toBe(tokens(n));
    for (const n of [950, 7_300, 38_400, 1_048_576]) expect(panelTokens(n)).toBe(tokens(n));
  });
});

describe("words", () => {
  it("writes times as the design does", () => {
    expect(duration(4100)).toBe("4.1s");
    expect(duration(221000)).toBe("3m 41s");
    expect(resetsAt("Mon 09:00")).toBe("Mon 09:00");
  });

  it("maps tools to their icon and colour", () => {
    expect(toolLook("run_shell_command").icon).toBe("terminal");
    expect(toolLook("edit").icon).toBe("pen");
    expect(toolLook("github__create_issue", "mcp").icon).toBe("plug");
    expect(toolLook("x", "read", "error").icon).toBe("close");
  });

  it("has the wordmark's 192 pixels", () => {
    expect(pixels(4, "#7FA5FF", "#5ED3E0")).toHaveLength(192);
  });
});

describe("a theme of your own", () => {
  it("draws its roles over Kyro's, dark and light, and nothing else", () => {
    const css = themeCSS({ id: "dusk", name: "Dusk", dark: { bg: "#0A0A0A", accent: "#f4a460", "evil;}": "#ffffff", text: "red" }, light: { accent: "#a0522d" } });
    expect(css).toContain(':root[data-palette="own"]:not([data-resolved="light"]) { --bg: #0a0a0a; --accent: #f4a460; }');
    expect(css).toContain(':root[data-palette="own"][data-resolved="light"] { --accent: #a0522d; }');
    expect(css).not.toContain("evil");
    expect(css).not.toContain("red");
    expect(ownID("own:dusk")).toBe("dusk");
    expect(ownID("mono")).toBe("");
  });
});

describe("flowing words", () => {
  it("rests the loops while a reply's words grow and lets them move 400 ms after the last", () => {
    vi.useFakeTimers();
    try {
      const root = { dataset: {} as Record<string, string | undefined> };
      wordsFlow(root);
      expect(root.dataset.flowing).toBe("");
      vi.advanceTimersByTime(300);
      wordsFlow(root); // more words: the rest starts again
      vi.advanceTimersByTime(300);
      expect(root.dataset.flowing).toBe("");
      vi.advanceTimersByTime(150);
      expect(root.dataset.flowing).toBeUndefined();
      wordsFlow(root);
      wordsRest(); // the reply is done: at once
      expect(root.dataset.flowing).toBeUndefined();
      expect(vi.getTimerCount()).toBe(0);
    } finally {
      vi.useRealTimers();
    }
  });
});
