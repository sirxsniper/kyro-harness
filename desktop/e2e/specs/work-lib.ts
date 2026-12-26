// What the work specs (work-app-*.spec.ts) share: the screenshots of each
// feature at its key state, waiting for a session to be idle, a docked
// card's option picked past its held-typing moment, and the backend calls
// that would reach the desktop (the browser, an editor, the clipboard)
// caught in the page so the test can check what the window asked for.

import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";
import type { Page } from "@playwright/test";
import { expect, type App } from "../lib/fixtures.ts";
import { e2eDir } from "../lib/env.ts";

/** Where the work specs' screenshots go: $KD_SHOTS_WORK, else the scratch folder beside the run. */
export const shotsDir = process.env.KD_SHOTS_WORK || resolve(e2eDir, "test-results", "work-shots");

/** A screenshot of the window at a feature's key state, named for it. */
export async function shot(app: App, name: string): Promise<void> {
  mkdirSync(shotsDir, { recursive: true });
  await app.page.screenshot({ path: join(shotsDir, name + ".png") });
}

/** The session's status state (ready, idle, working, connecting …). */
export async function status(app: App, id: string): Promise<string> {
  return String((await app.transcript(id)).state.status?.state);
}

/** Waits until the session is idle (no turn, no card). */
export async function idle(app: App, id: string, ms = 30_000): Promise<void> {
  await expect.poll(() => status(app, id), { timeout: ms }).toMatch(/^(ready|idle)$/);
}

/** Picks a docked card's option by its number, past the card's held-typing moment. */
export async function pick(page: Page, n: number): Promise<void> {
  const option = page.getByRole("radio").filter({ hasText: new RegExp(`^\\s*${n}\\s`) }).first();
  await option.waitFor({ timeout: 20_000 });
  await page.waitForTimeout(700);
  await option.click();
}

/** Picks a docked card's option by its label, past the card's held-typing moment. */
export async function pickLabel(page: Page, label: string | RegExp): Promise<void> {
  const option = page.getByRole("radio").filter({ hasText: label }).first();
  await option.waitFor({ timeout: 20_000 });
  await page.waitForTimeout(700);
  await option.click();
}

/** A backend call the window made, as caught. */
export interface Caught {
  method: string;
  args: unknown[];
}

/**
 * Catches the window's calls to the backend methods named (their Go names:
 * "ClipboardWrite", "OpenExternal", "OpenPath" …): each is recorded, and
 * answered in the page without reaching the desktop unless pass is set.
 */
export async function catchCalls(app: App, methods: string[], pass: string[] = []): Promise<void> {
  await app.page.evaluate(
    ({ methods, pass }) => {
      const w = window as any;
      w.__kdCaught = w.__kdCaught ?? [];
      const f = w.__kdFetch ?? window.fetch;
      w.__kdFetch = f;
      window.fetch = async (u: any, o: any) => {
        if (o && typeof o.body === "string") {
          try {
            const body = JSON.parse(o.body);
            const name = String(body?.args?.methodName ?? "");
            const m = methods.find((x) => name.endsWith("." + x));
            if (m) {
              w.__kdCaught.push({ method: m, args: body.args.args ?? [] });
              if (!pass.includes(m)) return new Response("", { status: 200 });
            }
          } catch {
            /* not a backend call */
          }
        }
        return f(u, o);
      };
    },
    { methods, pass },
  );
}

/** The calls caught so far (of one method, if given). */
export async function caught(app: App, method?: string): Promise<Caught[]> {
  const all: Caught[] = await app.page.evaluate(() => (window as any).__kdCaught ?? []);
  return method ? all.filter((c) => c.method === method) : all;
}

/** Waits for a caught call of a method, and returns its first argument. */
export async function waitCaught(app: App, method: string, pred: (arg: any) => boolean = () => true): Promise<any> {
  let hit: any;
  await expect
    .poll(
      async () => {
        hit = (await caught(app, method)).find((c) => pred(c.args[0]));
        return !!hit;
      },
      { timeout: 15_000, message: `the window to call ${method}` },
    )
    .toBe(true);
  return hit.args[0];
}

/** Forgets the calls caught so far. */
export async function forgetCaught(app: App): Promise<void> {
  await app.page.evaluate(() => {
    (window as any).__kdCaught = [];
  });
}

/** The view on screen: work, changes, sessions … (the region the shell shows), else the conversation. */
export async function openView(app: App, key: "Control+e" | "Control+d" | "Control+h"): Promise<void> {
  await app.page.keyboard.press(key);
}

/** The right panel, shown, on one of its tabs (Work, Changes, Pictures, Session). */
export async function rightTab(app: App, tab: "Work" | "Changes" | "Pictures" | "Session") {
  const page = app.page;
  const panel = page.getByRole("complementary", { name: "Work and session" });
  if (!(await panel.isVisible())) await page.getByRole("button", { name: "Show the right panel" }).click();
  await panel.getByRole("tab", { name: tab }).click();
  await expect(panel.getByRole("tab", { name: tab })).toHaveAttribute("aria-selected", "true");
  return panel;
}

/** How many turns of the session have ended. */
export async function turnsEnded(app: App, id: string): Promise<number> {
  return (await app.transcript(id)).items.filter((it) => it.kind === "turn_end").length;
}

/**
 * Sends a message and waits for its turn to end and the session to be
 * idle; a card the turn asks on the way is answered with its first option
 * (unless answer is false).
 */
export async function turn(app: App, id: string, text: string, o: { answer?: boolean; ms?: number } = {}): Promise<void> {
  const before = await turnsEnded(app, id);
  await app.sendMessage(text);
  const end = Date.now() + (o.ms ?? 45_000);
  for (;;) {
    if ((await turnsEnded(app, id)) > before && /^(ready|idle)$/.test(await status(app, id))) return;
    if (o.answer !== false && (await app.page.getByRole("radio").filter({ hasText: /^\s*1\s/ }).count()) > 0) await pick(app.page, 1);
    if (Date.now() > end) throw new Error(`the turn of "${text}" did not end`);
    await app.page.waitForTimeout(200);
  }
}
