import { describe, expect, it } from "vitest";
import { benchFolder, namedFile, parseBenchCard } from "./bench";

// A card as the engine prints it for the window (benchCard at 100 columns:
// 94 inside the box, labels in 12), its borders and padding kept.
function box(rows: string[]): string {
  const inner = 94;
  return ["╭" + "─".repeat(inner + 2) + "╮", ...rows.map((r) => ("│ " + r.padEnd(inner) + " │").trimEnd()), "╰" + "─".repeat(inner + 2) + "╯"].join("\n");
}
const row = (label: string, value: string) => label.padEnd(12) + value;

describe("bench result card", () => {
  it("reads the engine's card back into its parts", () => {
    const folder = "~\\AppData\\Local\\Temp\\kdw\\benchthepick-ar24FO\\home\\bench\\runs\\2026-12-26-070729-write-hello-txt-saying-hi";
    const text = box([
      "BENCH  Landing page · Web design".padEnd(83) + "✓ Finished",
      "Make a landing page that presents me as a freelance designer, with a hero, three projects and a",
      "contact form.",
      "",
      row("Score", "86 / 100 · requirements 34 · works 38 · efficiency 14"),
      row("Time", "3m 41s · the checks 22s · judged in 40s"),
      row("Folder", folder.slice(0, 82)),
      " ".repeat(12) + folder.slice(82),
      row("Files", "6 made: index.html, style.css, app.js, logo.svg and 2 more"),
      row("Try it", "index.html in the folder"),
      row("Report", "report.html in the folder"),
      row("Last run", "none: this is the first run of this test"),
    ]);
    const card = parseBenchCard(text)!;
    expect(card.name).toBe("Landing page");
    expect(card.category).toBe("Web design");
    expect(card.state).toBe("finished");
    expect(card.prompt).toBe("Make a landing page that presents me as a freelance designer, with a hero, three projects and a contact form.");
    expect(card.rows.map((r) => r.label)).toEqual(["Score", "Time", "Folder", "Files", "Try it", "Report", "Last run"]);
    // a path broken in the middle comes back whole, without a space
    expect(card.rows.find((r) => r.label === "Folder")?.value).toBe(folder);
    expect(namedFile(card.rows.find((r) => r.label === "Try it")!.value)).toBe("index.html");
    expect(namedFile("run it with cat hello.txt in the folder")).toBeUndefined();
  });

  it("reads a short card, a stopped one, and leaves other output alone", () => {
    const text = box([
      "BENCH  count to a billion".padEnd(85) + "■ Stopped",
      row("Outcome", "Stopped: you stopped it"),
      row("Questions", "none"),
      row("Tool errors", "none"),
      row("Checks", "none found: no tests or build Kyro can run in the folder and the words go on past"),
      " ".repeat(12) + "the end of the row",
    ]);
    const card = parseBenchCard(text)!;
    expect(card.state).toBe("stopped");
    expect(card.prompt).toBeUndefined();
    expect(card.rows[0]).toEqual({ label: "Outcome", value: "Stopped: you stopped it" });
    expect(card.rows.find((r) => r.label === "Tool errors")?.value).toBe("none");
    expect(card.rows.find((r) => r.label === "Checks")?.value).toBe("none found: no tests or build Kyro can run in the folder and the words go on past the end of the row");
    expect(parseBenchCard("╭─╮\n│ side answer │\n╰─╯")).toBeUndefined();
    expect(parseBenchCard("BENCH is a word")).toBeUndefined();
  });

  it("names the run's folder in full: the known run, or an earlier one in the same runs folder", () => {
    expect(benchFolder("~\\home\\bench\\runs\\2026-run", "C:\\Users\\x\\home\\bench\\runs\\2026-run")).toBe("C:\\Users\\x\\home\\bench\\runs\\2026-run");
    expect(benchFolder("~\\home\\bench\\runs\\older", "C:\\Users\\x\\home\\bench\\runs\\2026-run")).toBe("C:\\Users\\x\\home\\bench\\runs\\older");
    expect(benchFolder("~/bench/runs/older", "/home/x/bench/runs/2026-run")).toBe("/home/x/bench/runs/older");
    // not a run folder beside the known one: left as the card says it
    expect(benchFolder("~\\elsewhere\\older", "C:\\Users\\x\\home\\bench\\runs\\2026-run")).toBe("~\\elsewhere\\older");
    expect(benchFolder("~\\home\\bench\\runs\\older")).toBe("~\\home\\bench\\runs\\older");
  });
});
