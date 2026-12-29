import { describe, expect, it } from "vitest";
import { searchIndex } from "../../settings/sections";
import { findSettings } from "./settings";

const engine = [
  { key: "effort", label: "Reasoning effort", value: "medium", section: "models" },
  { key: "mode", label: "Default mode", value: "ask", section: "safety" },
];

describe("the palette's settings rows", () => {
  it("finds the window's own settings too: theme, text size, density, motion, keys", () => {
    expect(findSettings("theme", engine, searchIndex).map((r) => [r.label, r.section])).toContainEqual(["Theme", "appearance"]);
    expect(findSettings("text size", engine, searchIndex)[0]).toMatchObject({ label: "Text size", section: "appearance", value: "" });
    expect(findSettings("density", engine, searchIndex)[0]?.label).toBe("Density");
    expect(findSettings("motion", engine, searchIndex).map((r) => r.label)).toContain("Motion");
    expect(findSettings("shortcuts", engine, searchIndex)[0]?.section).toBe("keyboard");
  });

  it("puts Kyro's own rows (with their values) first, each label once, five at most", () => {
    const got = findSettings("mode", engine, searchIndex);
    expect(got[0]).toMatchObject({ key: "mode", value: "ask" });
    expect(got.filter((r) => r.label === "Default mode")).toHaveLength(1);
    expect(findSettings("e", engine, searchIndex).length).toBeLessThanOrEqual(5);
    expect(findSettings("  ", engine, searchIndex)).toEqual([]);
    expect(findSettings("zzzz", engine, searchIndex)).toEqual([]);
  });
});
