import { describe, expect, it } from "vitest";
import { buildPatch, parseNumbered, wordDiff } from "./diff";

const numbered = [
  " … ",
  " 14 .settings {",
  "-15   background: #fff;",
  "-16   color: #1f2328;",
  "+15   background: var(--surface);",
  "+16   color: var(--text);",
  " 17   padding: 24px;",
  " … ",
  " 86 .settings h2 { margin: 0; }",
  "+87 [data-theme=dark] { --surface: #12161c; }",
].join("\n");

describe("parseNumbered", () => {
  it("splits hunks at the marker and reads signs and numbers", () => {
    const h = parseNumbered(numbered);
    expect(h).toHaveLength(2);
    expect(h[0].line).toBe(14);
    expect(h[0].added).toBe(2);
    expect(h[0].removed).toBe(2);
    expect(h[0].lines[1]).toMatchObject({ sign: "-", n: 15, text: "  background: #fff;" });
    expect(h[1].line).toBe(86);
  });

  it("marks the changed words of a removed line and the added line after it", () => {
    const [h] = parseNumbered(numbered);
    const rem = h.lines[1].segs!;
    const add = h.lines[3].segs!;
    expect(rem.filter((s) => s.hl).map((s) => s.text.trim())).toEqual(["#fff"]);
    expect(add.filter((s) => s.hl).map((s) => s.text.trim()).join("")).toContain("var(--surface)");
    expect(rem.map((s) => s.text).join("")).toBe("  background: #fff;");
  });

  it("takes a diff without a marker as one hunk", () => {
    const h = parseNumbered("+1 export const theme = {};\n+2 ");
    expect(h).toHaveLength(1);
    expect(h[0].added).toBe(2);
    expect(h[0].lines[1].text).toBe("");
  });
});

describe("wordDiff", () => {
  it("gives nothing for lines with too little in common", () => {
    expect(wordDiff("alpha beta", "gamma delta")).toEqual([undefined, undefined]);
  });
});

describe("buildPatch", () => {
  it("writes git's form with hunk ranges worked out from the numbers", () => {
    const p = buildPatch([{ path: "web/settings.css", diff: numbered }]);
    expect(p).toContain("--- a/web/settings.css\n+++ b/web/settings.css\n");
    expect(p).toContain("@@ -14,4 +14,4 @@\n .settings {\n-  background: #fff;");
    // The second hunk: line 86 in both files (no net lines added before it).
    expect(p).toContain("@@ -86,1 +86,2 @@");
  });

  it("writes a new file against /dev/null", () => {
    const p = buildPatch([{ path: "web/theme.js", new: true, diff: "+1 export const theme = {};" }]);
    expect(p).toContain("new file mode 100644\n--- /dev/null\n+++ b/web/theme.js\n@@ -0,0 +1,1 @@\n+export const theme = {};");
  });
});
