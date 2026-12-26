import { describe, expect, it } from "vitest";
import { age, dayGroup, duration, endOfPath, firstLine, phaseName, relativePath, tokens } from "./format";

describe("format", () => {
  it("says spans as the design does", () => {
    expect(duration(18_000)).toBe("18s");
    expect(duration(62_000)).toBe("1m 02s");
    expect(duration(250_000)).toBe("4m 10s");
    expect(duration(3_780_000)).toBe("1h 03m");
    expect(duration(undefined)).toBe("");
    expect(age(2000)).toBe("now");
    expect(age(7_200_000)).toBe("2h");
  });

  it("says token counts short", () => {
    expect(tokens(940)).toBe("940");
    expect(tokens(38_000)).toBe("38k");
    expect(tokens(2_400)).toBe("2.4k");
    expect(tokens(1_210_000)).toBe("1.2M");
    expect(tokens(1_048_576)).toBe("1M");
  });

  it("keeps a path's end", () => {
    expect(endOfPath("a/b/c/d/e/settings.css", 16)).toBe("…/e/settings.css");
    // a Windows path keeps its own separator after the "…", never a "/"
    const log = "C:\\Users\\x\\AppData\\Local\\Temp\\kd\\home\\tmp\\project-f5983139\\job-4-4205858096.log";
    for (const max of [24, 40, 48]) {
      const s = endOfPath(log, max);
      expect(s.startsWith("…\\")).toBe(true);
      expect(s).not.toContain("/");
      expect(s.endsWith("job-4-4205858096.log")).toBe(true);
    }
    expect(relativePath("D:\\Projects\\x\\web\\a.css", "D:\\Projects\\x")).toBe("web/a.css");
  });

  it("heads days", () => {
    const now = new Date(2026, 11, 26, 15, 0).getTime();
    expect(dayGroup(now - 3_600_000, now)).toBe("Today");
    expect(dayGroup(now - 86_400_000, now)).toBe("Yesterday");
    expect(dayGroup(new Date(2026, 11, 21, 12).getTime(), now)).toBe("Mon 21 Dec");
  });

  it("names phases and first lines", () => {
    expect(phaseName("final_checks")).toBe("Final checks");
    expect(firstLine("\n  Add a dark mode toggle\nmore", 10)).toBe("Add a dar…");
  });
});
