import { describe, expect, it, vi } from "vitest";
import { contextColor, contextFigures, tokens } from "./context";
import { wordsFlow, wordsRest } from "./flowing";
import { duration, resetsAt } from "./format";
import { toolLook } from "./icons";
import { pixels } from "./wordmark";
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
