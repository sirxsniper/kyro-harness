// Settings › Memory against the mock (the frontend in the installed Edge,
// headless; the mock's store answers as the core's program does:
// mock/skills.ts): the switches (memory, automatic saving, sharing with
// Kyro Code) and where memory is kept, the notes (yours and this
// project's; every project's, another's read only), a search for "CT 132"
// that finds the note and the machine, a kind filter, a note changed, its
// change undone, moved to yours, deleted with the inline confirm, one
// added (and a password refused), a note saved elsewhere shown when the
// window gets the focus back, the machines with what was done on each and
// one forgotten, the Instructions section's row to Memory, the empty,
// loading and error looks, and a phone-narrow window with no sideways
// scroll; light and dark screenshots at 1440 and 390 px go to $KD_SHOTS.

import { test, expect } from "../lib/fixtures.ts";
import { closeSettings as close, group, noSideScroll, openSection, send, shot, shotsDir, start } from "./settings-mock-lib.ts";

for (const theme of ["dark", "light"] as const) {
  test(`Settings › Memory: switches, notes, a search, change, undo, move, delete, add, machines (${theme})`, async ({ page, mockURL }, testInfo) => {
    const dir = shotsDir(testInfo.outputPath("memory"));
    const errors = await start(page, mockURL, theme);
    const sec = await openSection(page, "memory");
    await expect(sec.getByRole("heading", { level: 2 })).toHaveText("Memory");

    // the switches, and where it is kept
    const sws = group(sec, page, "Switches");
    await expect(sws.getByRole("switch", { name: "Memory", exact: true })).toHaveAttribute("aria-checked", "true");
    await expect(sws.getByRole("switch", { name: "Automatic saving" })).toHaveAttribute("aria-checked", "true");
    await expect(sws.getByRole("switch", { name: "Share with Kyro Code" })).toHaveAttribute("aria-checked", "true");
    await expect(sws).toContainText("Kept in C:\\Users\\you\\.kyro\\memory");

    // the notes: yours and this project's, newest first; the machines
    const notes = group(sec, page, "Notes");
    await expect(notes.locator(".item.note")).toHaveCount(5);
    await expect(notes.locator(".item.note").first()).toContainText("ct132 charades");
    await expect(notes).toContainText("3 yours · 2 this project");
    const machines = group(sec, page, "Machines");
    await expect(machines.locator(".host-row")).toHaveCount(3);
    // the line under a machine says what its label does not: never "CT 132 … root" twice
    await expect(machines.locator(".host-row").filter({ hasText: "192.0.2.4 CT 132 (root)" }).locator(".item-sub").first()).toHaveText(/^last used/);
    // Show folder: the engine's own path to memory's folder (made first on a fresh home), not a path that may not be there
    await page.evaluate(() => {
      type B = { openEngineFile: (r: unknown) => Promise<string>; openPath: (r: unknown) => Promise<void> };
      const w = window as unknown as { kdApp: { backend: B }; opened: unknown[] };
      w.opened = [];
      const b = w.kdApp.backend;
      const eng = b.openEngineFile.bind(b);
      b.openEngineFile = (r) => (w.opened.push(r), eng(r));
      b.openPath = async (r) => void w.opened.push(r);
    });
    await sws.getByRole("button", { name: "Show folder" }).click();
    await expect.poll(() => page.evaluate(() => (window as unknown as { opened: { which?: string }[] }).opened.map((r) => r.which ?? "path"))).toEqual(["memory"]);
    await shot(page, dir, `mock-memory-${theme}-1440`);

    // a search: "CT 132" finds the note saved as ct132 and the container
    const search = notes.getByRole("searchbox", { name: "Search memory" });
    await search.fill("CT 132");
    await expect(notes.locator(".item.note")).toHaveCount(1);
    await expect(notes.locator(".item.note")).toContainText("The charades page runs in LXC CT 132");
    await expect(machines.locator(".host-row")).toHaveCount(1);
    await expect(machines.locator(".host-row")).toContainText("192.0.2.4 CT 132 (root)");
    await shot(page, dir, `mock-memory-${theme}-search`);
    await search.fill("nothing like this");
    await expect(notes).toContainText("Nothing in memory matches “nothing like this”.");
    await search.fill("");
    await expect(notes.locator(".item.note")).toHaveCount(5);

    // the chips and the kind: every project's (another's is read only), one kind
    await notes.getByRole("button", { name: "All projects" }).click();
    const other = notes.locator(".item.note").filter({ hasText: "polls.db" });
    await expect(other).toContainText("poll-app");
    await expect(other.getByRole("button", { name: "Change" })).toHaveCount(0);
    await notes.getByRole("button", { name: "Yours" }).click();
    await expect(notes.locator(".item.note")).toHaveCount(3);
    await notes.getByRole("button", { name: "Kind: Every kind" }).click();
    await page.getByRole("menuitemradio", { name: "Machine" }).click();
    await expect(notes.locator(".item.note")).toHaveCount(1);
    await notes.getByRole("button", { name: "Kind: Machine" }).click();
    await page.getByRole("menuitemradio", { name: "Every kind" }).click();
    await notes.getByRole("button", { name: "This project" }).click();
    await expect(notes.locator(".item.note")).toHaveCount(5);

    // change a note, then undo it; move one to yours; delete one (asked inline)
    const dev = notes.locator(".item.note").filter({ hasText: "dev server" });
    await dev.getByRole("button", { name: "Change" }).click();
    await notes.getByLabel("The note").fill("Use php -S localhost:8124 for the dev server; 8080 is reserved.");
    await notes.getByRole("button", { name: "Save", exact: true }).click();
    await expect(notes.locator(".item.note").filter({ hasText: "localhost:8124" })).toBeVisible();
    await expect(notes.getByRole("status")).toContainText("Memory changed:");
    const changed = notes.locator(".item.note").filter({ hasText: "localhost:8124" });
    await changed.getByRole("button", { name: "More for this note" }).click();
    await page.getByRole("menuitem", { name: /Undo the last change/ }).click();
    await expect(notes.locator(".item.note").filter({ hasText: "localhost:8123" })).toBeVisible();
    await expect(notes.getByRole("status")).toContainText("Memory back to:");
    // as the core's store: the text undone stays, so Undo goes back to it (its menu says to what)
    await notes.locator(".item.note").filter({ hasText: "localhost:8123" }).getByRole("button", { name: "More for this note" }).click();
    await expect(page.getByRole("menuitem", { name: /Undo the last change.*localhost:8124/ })).toBeVisible();
    await page.keyboard.press("Escape");
    const theme_ = notes.locator(".item.note").filter({ hasText: "theme choice" });
    await theme_.getByRole("button", { name: "More for this note" }).click();
    await page.getByRole("menuitem", { name: /Move to yours/ }).click();
    await expect(notes.locator(".item.note").filter({ hasText: "theme choice" })).toContainText("yours");
    await expect(notes).toContainText("4 yours · 1 this project");
    const logs = notes.locator(".item.note").filter({ hasText: "console logs" });
    await logs.getByRole("button", { name: "More for this note" }).click();
    await page.getByRole("menuitem", { name: /Delete/ }).click();
    await notes.getByRole("group", { name: "Delete this memory?" }).getByRole("button", { name: "Delete it" }).click();
    await expect(notes.locator(".item.note").filter({ hasText: "console logs" })).toHaveCount(0);

    // add one (for this project); a password is refused, in plain words
    await notes.getByRole("button", { name: "Add a memory" }).click();
    const form = notes.getByRole("form", { name: "Add a memory" });
    await form.getByLabel("The note").fill("The admin password: hunter2hunter2");
    await form.getByRole("button", { name: "Save the note" }).click();
    await expect(form.getByRole("alert")).toContainText("this looks like it holds a password");
    await form.getByLabel("The note").fill("The members page pages 50 rows at a time.");
    // the refusal was for the text before: gone once the text changed
    await expect(form.getByRole("alert")).toHaveCount(0);
    await form.getByLabel("Subject (optional)").fill("members paging");
    await form.getByRole("radio", { name: "This project" }).click();
    await shot(page, dir, `mock-memory-${theme}-add`);
    await form.getByRole("button", { name: "Save the note" }).click();
    await expect(form).toBeHidden();
    const added = notes.locator(".item.note").filter({ hasText: "members paging" });
    await expect(added).toContainText("this project");

    // a note saved elsewhere (the model, Kyro Code) shows when the window has the focus again
    await page.evaluate(async () => {
      const b = (window as unknown as { kdApp: { backend: { memory: (r: unknown) => Promise<unknown> } } }).kdApp.backend;
      await b.memory({ action: "add", text: "The NAS backs up to 192.0.2.30 every night.", subject: "nas backup", kind: "host", scope: "user" });
    });
    await expect(notes.locator(".item.note").filter({ hasText: "nas backup" })).toHaveCount(0);
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await expect(notes.locator(".item.note").filter({ hasText: "nas backup" })).toBeVisible();

    // the machines: what was done on one; one forgotten (asked inline)
    const ct = machines.locator(".host-row").filter({ hasText: "CT 132" });
    await ct.getByRole("button", { name: /Show what was done/ }).click();
    const done = ct.getByRole("list", { name: /What was done on/ });
    await expect(done).toContainText("pct exec 132 -- systemctl reload nginx");
    await expect(done).toContainText("failed");
    await shot(page, dir, `mock-memory-${theme}-machines`);
    const pi = machines.locator(".host-row").filter({ hasText: "pi@192.0.2.2" });
    await pi.getByRole("button", { name: /Forget the machine/ }).click();
    await pi.getByRole("group", { name: /Forget/ }).getByRole("button", { name: "Forget it" }).click();
    await expect(machines.locator(".host-row")).toHaveCount(2);

    // the switches: automatic saving off (it says when it applies), memory off greys it out
    await sws.getByRole("switch", { name: "Automatic saving" }).click();
    await expect(sws.getByRole("switch", { name: "Automatic saving" })).toHaveAttribute("aria-checked", "false");
    await expect(sws.getByRole("status")).toContainText("Sessions take it at their next new conversation");
    await sws.getByRole("switch", { name: "Memory", exact: true }).click();
    await expect(sws.getByRole("switch", { name: "Automatic saving" })).toHaveAttribute("aria-disabled", "true");
    await expect(notes).toContainText("Memory is off: Kyro neither saves nor reads these notes");
    await sws.getByRole("switch", { name: "Memory", exact: true }).click();
    await sws.getByRole("switch", { name: "Automatic saving" }).click();

    // the phone-narrow window: nothing scrolls sideways, every card inside its section
    await page.setViewportSize({ width: 390, height: 844 });
    await sec.getByRole("heading", { level: 2 }).scrollIntoViewIfNeeded();
    await noSideScroll(page, sec);
    await shot(page, dir, `mock-memory-${theme}-390`);
    await notes.scrollIntoViewIfNeeded();
    await shot(page, dir, `mock-memory-${theme}-390-notes`);
    expect(errors).toEqual([]);
  });
}

test("Settings › Skills and Memory list with no session open", async ({ page, mockURL }, testInfo) => {
  const dir = shotsDir(testInfo.outputPath("memory"));
  const errors = await start(page, mockURL, "dark");
  // every session closed: the sections ask the backend's skill and memory, which need none
  await page.evaluate(async () => {
    type B = { sessions: () => Promise<{ id: string }[]>; closeSession: (id: string, force: boolean) => Promise<unknown> };
    const b = (window as unknown as { kdApp: { backend: B } }).kdApp.backend;
    for (const s of await b.sessions()) await b.closeSession(s.id, true);
  });
  await expect.poll(() => page.evaluate(async () => (await (window as unknown as { kdApp: { backend: { sessions: () => Promise<unknown[]> } } }).kdApp.backend.sessions()).length)).toBe(0);
  const mem = await openSection(page, "memory");
  await expect(group(mem, page, "Notes").locator(".item.note").first()).toBeVisible();
  await expect(group(mem, page, "Machines").locator(".host-row")).toHaveCount(3);
  await expect(group(mem, page, "Switches").getByRole("switch", { name: "Memory", exact: true })).toHaveAttribute("aria-checked", "true");
  const sk = await openSection(page, "skills");
  const yours = group(sk, page, "Your skills");
  await expect(yours.getByRole("switch", { name: "pdf", exact: true })).toBeVisible();
  await expect(yours.getByRole("button", { name: "Use pdf now" })).toHaveCount(0);
  await expect(group(sk, page, "Found on this computer")).toContainText("Claude Code");
  await shot(page, dir, "mock-no-session-skills");
  expect(errors).toEqual([]);
});

test("Settings › Memory: empty, loading and error, and the row from Instructions", async ({ page, mockURL }, testInfo) => {
  const dir = shotsDir(testInfo.outputPath("memory"));
  const errors = await start(page, mockURL, "dark");
  for (const [look, want] of [
    ["empty", /Kyro remembers nothing here yet/],
    ["slow", null],
    ["error", /Kyro could not read its memory: the memory folder could not be read/],
  ] as const) {
    await send(page, "memory state " + look);
    await expect(page.getByText(`Settings › Memory now reads: ${look}.`)).toBeVisible();
    const sec = await openSection(page, "memory");
    if (look === "empty") {
      await expect(group(sec, page, "Notes")).toContainText(want!);
      await expect(group(sec, page, "Machines")).toContainText("No machines yet. Kyro records the ones it works on over ssh, scp and pct");
    } else if (look === "slow") {
      await expect(group(sec, page, "Switches").locator(".skeleton[aria-busy=true]")).toBeVisible();
    } else {
      await expect(group(sec, page, "Switches")).toContainText(want!);
      await expect(group(sec, page, "Switches").getByRole("button", { name: "Try again" })).toBeVisible();
      await expect(group(sec, page, "Machines")).toContainText("The machines show once Kyro can read its memory.");
    }
    await shot(page, dir, `mock-memory-${look}`);
    await close(page);
  }
  await send(page, "memory state full");
  // Instructions' Memory card is one row that shows this section
  const ins = await openSection(page, "instructions");
  await expect(ins.getByRole("heading", { level: 2 })).toHaveText("Instructions");
  await ins.getByRole("link", { name: /Memory has its own section/ }).click();
  await expect(page.locator("section#set-memory").getByRole("heading", { level: 2 })).toBeInViewport();
  await close(page);
  expect(errors).toEqual([]);
});

test("Settings › Memory at the design's most: a page of notes and machines, Show more, a machine's visits, a focus that reads nothing new", async ({ page, mockURL }, testInfo) => {
  const dir = shotsDir(testInfo.outputPath("memory"));
  const errors = await start(page, mockURL, "dark");
  // 2,000 notes and 200 machines with 30 visits each, which the section drew all at once (40,000 elements)
  await send(page, "memory state many");
  await expect(page.getByText("Settings › Memory now reads: many.")).toBeVisible();
  await page.evaluate(() => {
    type B = { memory: (r: { action: string }) => Promise<unknown> };
    const w = window as unknown as { kdApp: { backend: B }; asked: string[] };
    w.asked = [];
    const b = w.kdApp.backend;
    const mem = b.memory.bind(b);
    b.memory = (r) => (w.asked.push(r.action), mem(r));
  });
  const sec = await openSection(page, "memory");
  const notes = group(sec, page, "Notes");
  const machines = group(sec, page, "Machines");
  await expect(notes.locator(".item.note")).toHaveCount(50);
  await expect(machines.locator(".host-row")).toHaveCount(20);
  await expect(notes).toContainText("1950 more notes not shown yet");
  await expect(machines).toContainText("200 machines");
  expect(await sec.locator("*").count()).toBeLessThan(4000);
  await shot(page, dir, "mock-memory-many");

  // a focus with nothing changed asks for the stamp alone, and reads the list only once memory changed
  const asked = () => page.evaluate(() => (window as unknown as { asked: string[] }).asked.splice(0));
  await asked();
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect.poll(asked).toEqual(["stamp"]);
  await page.evaluate(async () => {
    const b = (window as unknown as { kdApp: { backend: { memory: (r: unknown) => Promise<unknown> } } }).kdApp.backend;
    await b.memory({ action: "add", text: "The NAS backs up to 192.0.2.30 every night.", subject: "nas backup", scope: "user" });
  });
  await asked();
  await page.waitForTimeout(3100); // a burst of focus changes asks once every 3 s
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(notes.locator(".item.note").filter({ hasText: "nas backup" })).toBeVisible();
  expect(await asked()).toEqual(["stamp", "list"]);

  // Show more: the next 50, the count going down
  await notes.getByRole("button", { name: "Show 50 more" }).click();
  await expect(notes.locator(".item.note")).toHaveCount(100);
  await expect(notes).toContainText("1901 more notes not shown yet");
  await machines.getByRole("button", { name: "Show 20 more" }).click();
  await expect(machines.locator(".host-row")).toHaveCount(40);

  // a machine's newest visits come with the list; all 30 once it is opened
  const first = machines.locator(".host-row").first();
  await first.getByRole("button", { name: /Show what was done/ }).click();
  await expect(first.getByRole("list", { name: /What was done on/ }).locator("li")).toHaveCount(30);
  // read again (memory changed elsewhere): a machine left open still shows every visit
  await page.evaluate(async () => {
    const b = (window as unknown as { kdApp: { backend: { memory: (r: unknown) => Promise<unknown> } } }).kdApp.backend;
    await b.memory({ action: "add", text: "The NAS also keeps a weekly copy.", subject: "nas weekly", scope: "user" });
  });
  await page.waitForTimeout(3100);
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(notes.locator(".item.note").filter({ hasText: "nas weekly" })).toBeVisible();
  await expect(first.getByRole("list", { name: /What was done on/ }).locator("li")).toHaveCount(30);
  await expect(first).not.toContainText("earlier visits");
  expect(errors).toEqual([]);
});

test("Settings › Memory: turning Share with Kyro Code off is asked first, with what stays with Kyro Code, and Skills says so while it is off", async ({ page, mockURL }, testInfo) => {
  const dir = shotsDir(testInfo.outputPath("memory"));
  const errors = await start(page, mockURL, "dark");
  let sec = await openSection(page, "memory");
  const sws = group(sec, page, "Switches");
  const share = sws.getByRole("switch", { name: "Share with Kyro Code" });
  await share.click();
  const ask = sws.getByRole("group", { name: "Stop sharing with Kyro Code?" });
  await expect(ask).toContainText("Kyro Desktop will use its own memory and skills. Kyro Code's 6 notes and its 4 skills added from links stay with Kyro Code: nothing is deleted");
  await expect(share).toHaveAttribute("aria-checked", "true");
  await shot(page, dir, "mock-memory-unshare-ask");
  await ask.getByRole("button", { name: "Keep sharing" }).click();
  await expect(ask).toHaveCount(0);
  await expect(share).toHaveAttribute("aria-checked", "true");
  await share.click();
  await ask.getByRole("button", { name: "Stop sharing" }).click();
  await expect(share).toHaveAttribute("aria-checked", "false");
  await expect(sws.getByRole("status")).toContainText("Sharing with Kyro Code applies to the sessions opened from now on");
  await close(page);

  // Skills while sharing is off: Kyro Code's imports are not here, and the section says where they are
  const sk = await openSection(page, "skills");
  const yours = group(sk, page, "Your skills");
  await expect(yours).toContainText("Not shared with Kyro Code (Settings › Memory): Kyro Desktop uses its own memory and skills, and Kyro Code's 4 skills added from links stay with Kyro Code.");
  await expect(yours.getByRole("switch", { name: "pdf", exact: true })).toHaveCount(0);
  await shot(page, dir, "mock-skills-unshared");
  await close(page);

  // on again: no question
  sec = await openSection(page, "memory");
  await group(sec, page, "Switches").getByRole("switch", { name: "Share with Kyro Code" }).click();
  await expect(group(sec, page, "Switches").getByRole("switch", { name: "Share with Kyro Code" })).toHaveAttribute("aria-checked", "true");
  await expect(group(sec, page, "Switches").getByRole("group", { name: "Stop sharing with Kyro Code?" })).toHaveCount(0);
  await close(page);
  const again = group(await openSection(page, "skills"), page, "Your skills");
  await expect(again.getByRole("switch", { name: "pdf", exact: true })).toBeVisible();
  await expect(again).not.toContainText("Not shared with Kyro Code");
  expect(errors).toEqual([]);
});
