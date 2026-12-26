import { describe, expect, it } from "vitest";
import { crashWords, endedLine } from "./session";

describe("an ended session", () => {
  it("says a crash in plain words, and nothing for an end that was asked for", () => {
    expect(crashWords("exit status 1\npanic: boom")).toBe("Kyro stopped unexpectedly (exit status 1).");
    expect(crashWords("read |0: file already closed")).toBe("Kyro stopped unexpectedly: read |0: file already closed.");
    for (const why of [undefined, "", "idle", "quit", "ended"]) expect(crashWords(why)).toBe("");
  });

  it("gives the bar's line: the crash, the trust question's no, or the plain end", () => {
    expect(endedLine("exit status 1")).toBe("This session ended: Kyro stopped unexpectedly (exit status 1). Its conversation is saved.");
    expect(endedLine("ended", true)).toBe("You did not trust this folder, so the session closed.");
    expect(endedLine("ended")).toBe("This session ended. Its conversation is saved.");
    expect(endedLine("idle")).toBe("This session ended. Its conversation is saved.");
  });
});
