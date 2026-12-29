import { describe, expect, it } from "vitest";
import { messageOption } from "./rewind";
import type { PromptOption } from "../../../lib/contract";

// /rewind's options, newest first, as the engine lists them.
const rewind: PromptOption[] = [
  { id: "i0", label: "fix it", turn: 4 },
  { id: "i1", label: "fix it again", turn: 3 },
  { id: "i2", label: "fix it", turn: 2 },
  { id: "i3", label: "add a dark mode toggle to the settings page and keep the old colours as th…", turn: 1 },
];
const fork: PromptOption[] = [{ id: "i0", label: "All of it" }, ...rewind.map((o, i) => ({ ...o, id: "i" + (i + 1), label: "Before " + o.label }))];

describe("the option of the message pressed", () => {
  it("is the one of its turn, among others with the same words", () => {
    expect(messageOption(rewind, "fix it", 2)).toEqual({ id: "i2", sure: true });
    expect(messageOption(rewind, "fix it", 4)).toEqual({ id: "i0", sure: true });
    expect(messageOption(rewind, "fix it again", 3)).toEqual({ id: "i1", sure: true });
    expect(messageOption(fork, "fix it", 2)).toEqual({ id: "i3", sure: true });
    expect(messageOption(fork, "fix it again", 3)).toEqual({ id: "i2", sure: true });
  });

  it("is never one whose words only begin the same", () => {
    // "fix it" pressed with no turn known: two options are the same words, so the user chooses
    expect(messageOption(rewind, "fix it")).toEqual({ id: "i0", sure: false });
    // "fix it again" is one option alone, never the "fix it" before it
    expect(messageOption(rewind, "fix it again")).toEqual({ id: "i1", sure: true });
    // a turn whose words do not fit is not taken
    expect(messageOption(rewind, "fix it again", 4)).toEqual({ id: "i1", sure: true });
  });

  it("takes a label the engine cut, and a message of more lines", () => {
    const long = "add a dark mode toggle to the settings page and keep the old colours as they were\nand test it";
    expect(messageOption(rewind, long, 1)).toEqual({ id: "i3", sure: true });
    expect(messageOption(rewind, long)).toEqual({ id: "i3", sure: true });
    expect(messageOption([{ id: "i0", label: "first line …", turn: 1 }], "first line\nsecond", 1)).toEqual({ id: "i0", sure: true });
  });

  it("chooses nothing for a message no option fits", () => {
    expect(messageOption(rewind, "something else", 2)).toEqual({ sure: false });
    expect(messageOption(rewind, undefined, 2)).toEqual({ sure: false });
  });
});
