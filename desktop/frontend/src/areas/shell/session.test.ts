import { describe, expect, it } from "vitest";
import { crashWords, endedLine, sessionName } from "./session";

describe("session names", () => {
  it("names a session that started with a command by what it asked", () => {
    expect(sessionName("/plan make the page faster")).toBe("Make the page faster");
    expect(sessionName("/plan")).toBe("Plan");
    expect(sessionName("/skill:create-agent")).toBe("Create-agent");
    expect(sessionName("Fix the login page")).toBe("Fix the login page");
    expect(sessionName("  ")).toBe("");
    expect(sessionName(undefined)).toBe("");
  });

  const commands = [{ name: "goal" }, { name: "plan" }, { name: "btw", aliases: ["aside"] }];
  it("leaves out the command it starts with, and a plan's name", () => {
    expect(sessionName("/goal a hello file exists", commands)).toBe("A hello file exists");
    expect(sessionName("/plan keep: dark mode for the settings page", commands)).toBe("Dark mode for the settings page");
    expect(sessionName("/aside what time is it", commands)).toBe("What time is it");
    expect(sessionName("/plan", commands)).toBe("Plan");
  });
  it("keeps a title that starts with no command of the session's", () => {
    expect(sessionName("/usr is full", commands)).toBe("/usr is full");
    expect(sessionName("Fix the login page", commands)).toBe("Fix the login page");
  });
});

describe("an ended session", () => {
  it("says a crash in plain words, and nothing for an end that was asked for", () => {
    expect(crashWords("exit status 1\npanic: boom")).toBe("Kyro stopped unexpectedly (exit status 1).");
    expect(crashWords("read |0: file already closed")).toBe("Kyro stopped unexpectedly: read |0: file already closed.");
    for (const why of [undefined, "", "idle", "quit", "ended", "closed"]) expect(crashWords(why)).toBe("");
  });

  it("gives the bar's line: the crash, the trust question's no, or the plain end", () => {
    expect(endedLine("exit status 1")).toBe("This session ended: Kyro stopped unexpectedly (exit status 1). Its conversation is saved.");
    expect(endedLine("ended", true)).toBe("You did not trust this folder, so the session closed. Its conversation is saved.");
    expect(endedLine("ended")).toBe("This session ended. Its conversation is saved.");
    expect(endedLine("idle")).toBe("This session ended. Its conversation is saved.");
  });
});
