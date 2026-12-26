import { describe, expect, it } from "vitest";
import { bytes, contextFigures, elapsed, tokens } from "./format";

describe("figures", () => {
  it("writes tokens as the composer shows them", () => {
    expect(tokens(38_000)).toBe("38k");
    expect(tokens(4_200)).toBe("4.2k");
    expect(tokens(262_144)).toBe("262k");
    expect(tokens(1_048_576)).toBe("1M");
    expect(tokens(612)).toBe("612");
  });

  it("writes sizes and times", () => {
    expect(bytes(1229)).toBe("1.2 KB");
    expect(bytes(266_240)).toBe("260 KB");
    expect(bytes(20 * 1024 * 1024)).toBe("20 MB");
    expect(elapsed(18_400)).toBe("18s");
    expect(elapsed(72_000)).toBe("1m 12s");
  });
});

describe("the context ring", () => {
  it("says what is left", () => {
    const f = contextFigures(38_000, 256_000, 230_000);
    expect(f.leftWords).toBe("192k left until compaction");
    expect(f.tick).toBeCloseTo(230 / 256);
    expect(contextFigures(240_000, 256_000, 230_000).leftWords).toBe("compacts at its next step");
    const none = contextFigures(36_000, 256_000);
    expect(none.tick).toBeUndefined();
    expect(none.leftWords).toBe("220k left of the window");
  });
});
