import { describe, expect, it } from "vitest";
import { keyPlace, mcpSignInKept, secretsKept, signInKept, signinFolder } from "./kept";

const installed = { platform: "windows", home: "C:\\Users\\dana\\AppData\\Roaming\\Kyro Desktop", portable: false, isolated: false };
const portable = { platform: "windows", home: "D:\\Tools\\Kyro Desktop Data", portable: true, isolated: false };
const isolated = { platform: "windows", home: "C:\\temp\\kd-home\\", portable: false, isolated: true };

describe("where secrets are kept (internal/config/keys.go, internal/signin/store.go)", () => {
  it("keeps keys in Credential Manager only for the installed app's own folder", () => {
    expect(keyPlace(installed)).toBe("Windows Credential Manager");
    expect(keyPlace(portable)).toBe("D:\\Tools\\Kyro Desktop Data\\keys.json");
    expect(keyPlace(isolated)).toBe("C:\\temp\\kd-home\\keys.json");
    expect(keyPlace({ ...installed, platform: "darwin", home: "/Users/dana/Library/Application Support/Kyro Desktop" })).toBe("the macOS Keychain");
  });

  it("keeps a Kyro account sign-in in a file in the signin folder, never Credential Manager", () => {
    expect(signinFolder(installed)).toBe("C:\\Users\\dana\\AppData\\Roaming\\Kyro Desktop\\signin");
    expect(signInKept(installed)).toBe("Your sign-in is kept in a file only your Windows account can open, in C:\\Users\\dana\\AppData\\Roaming\\Kyro Desktop\\signin.");
    expect(signInKept(portable)).toBe("Your sign-in is kept in a file in D:\\Tools\\Kyro Desktop Data\\signin. Anyone who can open that folder can read it.");
    expect(signInKept()).not.toMatch(/Credential Manager,|kept in Windows/);
  });

  it("keeps an MCP sign-in where the keys go", () => {
    expect(mcpSignInKept(installed)).toBe("Its sign-in is kept in Windows Credential Manager, never in a settings file.");
    expect(mcpSignInKept(portable)).toBe("Its sign-in is kept in D:\\Tools\\Kyro Desktop Data\\keys.json, never in a settings file.");
  });

  it("says both in Settings, and who can open them", () => {
    expect(secretsKept(installed)).toBe(
      "Keys are kept in Windows Credential Manager, and Kyro account sign-ins in files only your Windows account can open, in C:\\Users\\dana\\AppData\\Roaming\\Kyro Desktop\\signin. Never in a settings file.",
    );
    expect(secretsKept(portable)).toBe(
      "Keys are kept in D:\\Tools\\Kyro Desktop Data\\keys.json, and Kyro account sign-ins in D:\\Tools\\Kyro Desktop Data\\signin: anyone who can open that folder can read them. Never in a settings file.",
    );
  });
});
