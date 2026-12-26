import { describe, expect, it } from "vitest";
import { sessionName } from "./session";

describe("session names", () => {
  it("names a session that started with a command by what it asked", () => {
    expect(sessionName("/plan make the page faster")).toBe("Make the page faster");
    expect(sessionName("/plan")).toBe("Plan");
    expect(sessionName("/skill:create-agent")).toBe("Create-agent");
    expect(sessionName("Fix the login page")).toBe("Fix the login page");
    expect(sessionName("  ")).toBe("");
    expect(sessionName(undefined)).toBe("");
  });
});
