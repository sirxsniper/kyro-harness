import { describe, expect, it } from "vitest";
import { plainTitle } from "./app.svelte";
import { crashWords, endedLine } from "./session";

describe("a session's title", () => {
  const commands = [{ name: "goal" }, { name: "plan" }, { name: "btw", aliases: ["aside"] }];
  it("leaves out the command it starts with, and a plan's name", () => {
    expect(plainTitle("/goal a hello file exists", commands)).toBe("A hello file exists");
    expect(plainTitle("/plan keep: dark mode for the settings page", commands)).toBe("Dark mode for the settings page");
    expect(plainTitle("/aside what time is it", commands)).toBe("What time is it");
  });
  it("keeps a title that starts with no command, or has nothing after it", () => {
    expect(plainTitle("/usr is full", commands)).toBe("/usr is full");
    expect(plainTitle("/plan", commands)).toBe("/plan");
    expect(plainTitle("Fix the login page", commands)).toBe("Fix the login page");
  });
});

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
