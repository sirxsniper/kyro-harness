import { describe, expect, it } from "vitest";
import { contextColor, contextFigures, contextSize, tokens } from "./context";
import { duration, resetsAt } from "./format";
import { toolLook } from "./icons";
import { pixels } from "./wordmark";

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

  it("names a window as the engine does", () => {
    expect(contextSize(131_072)).toBe("128k");
    expect(contextSize(65_536)).toBe("64k");
    expect(contextSize(32_000)).toBe("32k");
    expect(contextSize(262_144)).toBe("256k");
    expect(contextSize(1_048_576)).toBe("1M");
    expect(contextSize(1_000_000)).toBe("1M");
    expect(contextSize(0)).toBe("");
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
