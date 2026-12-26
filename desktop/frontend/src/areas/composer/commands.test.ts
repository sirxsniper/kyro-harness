import { describe, expect, it } from "vitest";
import { mergeCommands } from "./commands";

describe("skills in the palette", () => {
  it("say a built-in skill in the desktop's words with its built in tag, another by its first sentence", () => {
    const list = mergeCommands([
      { name: "skill:create-skill", description: "Create or improve a Kyro skill, a folder with a SKILL.md. Use when the user asks for a new skill.", group: "Skills" },
      { name: "skill:deploy", description: "Ship the site to staging. Use when the user says deploy.", group: "Skills" },
    ]);
    const made = list.find((c) => c.name === "skill:create-skill")!;
    expect(made.description).toBe("Make a new skill");
    expect(made.tag).toBe("built in");
    const own = list.find((c) => c.name === "skill:deploy")!;
    expect(own.description).toBe("Ship the site to staging");
    expect(own.tag).toBeUndefined();
  });
});
