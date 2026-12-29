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

describe("the palette's own commands", () => {
  it("say what Kyro Code's menu says: /host alone offers the machines, /skills and /memory what they hold", () => {
    const list = mergeCommands([]);
    const host = list.find((c) => c.name === "host")!;
    expect(host.usage).toContain("alone: the machines Kyro worked on");
    expect(host.usage).not.toContain("where the tools work now");
    expect(list.find((c) => c.name === "skills")!.description).toBe("Skills: turn on or off, add from a link");
    expect(list.find((c) => c.name === "memory")!.description).toBe("What Kyro remembers between conversations: notes, machines");
  });
});
