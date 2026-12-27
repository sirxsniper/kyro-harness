import { describe, expect, it } from "vitest";
import { caption, names, review, reviewLines } from "./pictures";
import type { DesktopPicture } from "../../../lib/contract";

const pic = (p: Partial<DesktopPicture>): DesktopPicture => ({ sha: "a", turn: 1, tool: "screenshot", at: 0, number: 1, ...p });

describe("a picture's caption", () => {
  it("says a whole page as the design does", () => {
    expect(caption(pic({ number: 3, place: "/settings", size: "1280×800", full: true }))).toBe("#3 /settings · 1280×800 · full page");
    expect(caption(pic({ number: 4, place: "/settings", size: "390×844" }))).toBe("#4 /settings · 390×844");
  });
});

describe("a picture's review", () => {
  it("takes a wrong: or missing: that names nothing as nothing, as Kyro reads it", () => {
    for (const s of ["none", "None.", "nothing", "n/a", "-", "no", "no issues", "ok", ""]) expect(names(s)).toBe(false);
    for (const s of ["the button is cut off", "the footer"]) expect(names(s)).toBe(true);
  });

  it("is seen when it was reviewed and names no fault", () => {
    const p = pic({ reviewed: true, review: { seen: "the heading", wrong: "none", missing: "none" } });
    expect(review(p)).toBe("seen");
    expect(reviewLines(p)).toEqual([{ kind: "seen", text: "the heading" }]);
  });

  it("is wrong when its review names a fault, with every line it wrote", () => {
    const p = pic({ no_proof: "its review names something wrong or missing", review: { seen: "the heading", wrong: "the button is blue", missing: "the footer" } });
    expect(review(p)).toBe("wrong");
    expect(reviewLines(p).map((l) => l.kind)).toEqual(["wrong", "missing", "seen"]);
  });

  it("is missing when only a missing: names something", () => {
    const p = pic({ no_proof: "its review names something wrong or missing", review: { seen: "the heading", wrong: "none", missing: "the footer" } });
    expect(review(p)).toBe("missing");
    expect(reviewLines(p)).toEqual([
      { kind: "missing", text: "the footer" },
      { kind: "seen", text: "the heading" },
    ]);
  });

  it("is wrong for why it is no proof when no review says it", () => {
    const p = pic({ no_proof: "something covers the page: a dialog" });
    expect(review(p)).toBe("wrong");
    expect(reviewLines(p)).toEqual([{ kind: "wrong", text: "something covers the page: a dialog" }]);
  });
});
