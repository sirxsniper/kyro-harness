// The first run in the real window: the welcome's ways to connect, each
// leading to the engine's own steps drawn as wizard pages (a cloud
// provider's list; an open-source server by its address, key, name, the
// model and how much to ask); the Kyro console's device sign-in against a
// fake console (the code shown, confirmed, the console's model used); the
// import from a fake Kyro Code folder, and "Not now". Each path ends with
// what the engine saved and the session it opened. The welcome's line on
// the app's update check, where the app checks.

import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { test, expect, type App } from "../lib/fixtures.ts";
import { FakeModel } from "../lib/fake.ts";
import { until } from "../lib/env.ts";
import { FakeConsole, releaseFeed, shot, waitPrefs, waitSettings } from "./settings-lib.ts";

/** One answer to a wizard page whose title matches: a choice (then Continue), a field's text, or a function. */
interface Step {
  title: RegExp;
  pick?: string | RegExp;
  text?: string;
  back?: boolean;
  run?: (page: Page) => Promise<void>;
}

/** Answers the wizard's engine pages by the steps until the session is shown (the composer). */
async function wizard(app: App, steps: Step[], ms = 90_000): Promise<string[]> {
  const page = app.page;
  const fr = page.locator("[data-testid=first-run]");
  const seen: string[] = [];
  let last = "";
  const end = Date.now() + ms;
  while (Date.now() < end) {
    if (!(await fr.isVisible().catch(() => false))) return seen;
    const h = fr.locator(".wp h2.h").first();
    if (!(await h.isVisible().catch(() => false))) {
      await page.waitForTimeout(150);
      continue;
    }
    const title = ((await h.textContent()) ?? "").trim();
    const key = title + "|" + (await fr.locator(".wp").first().innerText().catch(() => "")).slice(0, 400);
    if (key === last) {
      await page.waitForTimeout(150);
      continue;
    }
    const step = steps.find((s) => s.title.test(title));
    if (!step) throw new Error(`no step for the wizard page "${title}"; seen: ${seen.join(" / ")}`);
    last = key;
    seen.push(title);
    const wp = fr.locator(".wp").first();
    if (step.run) await step.run(page);
    else if (step.back) await wp.getByRole("button", { name: "Back" }).click();
    else if (step.text !== undefined) {
      const input = wp.locator("form input").first();
      await input.fill(step.text);
      await wp.getByRole("button", { name: "Continue" }).click();
    } else if (step.pick !== undefined) {
      await wp.getByRole("radio", { name: step.pick }).first().click();
      await wp.getByRole("button", { name: "Continue" }).click();
    }
    await page.waitForTimeout(250);
  }
  throw new Error(`the wizard went on for ${ms} ms: ${seen.join(" / ")}`);
}

/** The welcome's choice made, Continue, the project opened (the folder picker answered), its trust given. */
async function toProject(app: App, choice: string): Promise<void> {
  const page = app.page;
  await app.waitForText("Welcome to Kyro Desktop.");
  const ways = page.getByRole("radiogroup", { name: "Where your models run" });
  await expect(ways.getByRole("radio")).toHaveCount(4);
  await ways.getByRole("radio", { name: new RegExp("^" + choice) }).click();
  await expect(ways.getByRole("radio", { name: new RegExp("^" + choice) })).toHaveAttribute("aria-checked", "true");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("heading", { name: "Open a project" })).toBeVisible();
  await page.evaluate((dir) => {
    const f = window.fetch;
    window.fetch = async (u, o) =>
      o && typeof o.body === "string" && o.body.includes("PickFolder") ? new Response(JSON.stringify(dir), { status: 200, headers: { "content-type": "application/json" } }) : f(u, o);
  }, app.home.project);
  await page.getByRole("button", { name: "Open a folder…" }).click();
  await app.waitForText("Do you trust the files in this folder?");
  await page.getByRole("button", { name: "Yes, trust this folder" }).click();
}

test("first run: a cloud provider's list, then an open-source server by its address, key, name, model and mode", async ({ launch }) => {
  const local = await FakeModel.start({ models: [{ id: "local-coder", context: 65536, loaded: true }], default: { reply: [{ text: "Local reply to: {{user}}" }] } });
  try {
    const app = await launch({ noServer: true, folder: false, trust: false, waitReady: false });
    const page = app.page;
    await shot(app, "firstrun-welcome");
    await toProject(app, "A cloud provider");
    const seen = await wizard(app, [
      {
        title: /^Which cloud provider/,
        run: async (p) => {
          const wp = p.locator("[data-testid=first-run] .wp").first();
          await expect(wp.getByRole("radio", { name: /OpenAI/ }).first()).toBeVisible();
          await expect(wp.getByRole("radio", { name: /Anthropic/ }).first()).toBeVisible();
          await shot(app, "firstrun-cloud-providers");
          await wp.getByRole("button", { name: "Back" }).click();
        },
      },
      { title: /^Connect a server/, pick: /^An open-source server/ },
      { title: /^Which server/, pick: /llama\.cpp/ },
      {
        title: /^Address of the/,
        run: async (p) => {
          const wp = p.locator("[data-testid=first-run] .wp").first();
          await expect(wp.locator("form input")).toHaveValue(/localhost:\d+/);
          await shot(app, "firstrun-server-address");
          await wp.locator("form input").fill(local.url);
          await wp.getByRole("button", { name: "Continue" }).click();
        },
      },
      { title: /^API key/, text: "" },
      { title: /Name this server/, text: "local" },
      { title: /^(Choose a model|Which model)/, pick: /local-coder/ },
      {
        title: /^How much should Kyro ask/,
        run: async (p) => {
          const wp = p.locator("[data-testid=first-run] .wp").first();
          await shot(app, "firstrun-mode");
          await wp.getByRole("radio", { name: /^Auto/ }).click();
          await wp.getByRole("button", { name: "Continue" }).click();
        },
      },
    ]);
    expect(seen.join(" / ")).toMatch(/Which cloud provider.*Connect a server.*Which server/);
    // Done: the session is shown, on the welcome, with the server's model.
    await expect(app.composer()).toBeVisible({ timeout: 30_000 });
    await app.waitForText("Ready when you are");
    // what the engine said along the steps was the wizard's: the session opens empty
    await expect(app.page.getByRole("log", { name: "Conversation" })).not.toContainText(/Folder trusted|Connected to|One more choice/);
    await shot(app, "firstrun-done");
    const s = await waitSettings(app, (s) => s.providers?.some((p: any) => p.name === "local") && s.model?.model === "local-coder");
    expect(s.providers.find((p: any) => p.name === "local").base_url).toBe(local.url);
    const id = (await app.sessions())[0].id;
    await expect.poll(async () => (await app.transcript(id)).state.status?.mode).toBe("auto");
    await app.sendMessage("hello local");
    await app.waitForText("Local reply to: hello local");
    expect(readFileSync(join(app.home.dir, "trusted.json"), "utf8").toLowerCase()).toContain(JSON.stringify(app.home.project).slice(1, -1).toLowerCase());
  } finally {
    await local.stop();
  }
});

test("first run: the Kyro console's device sign-in against a fake console, then its model", async ({ launch }) => {
  const upstream = await FakeModel.start({ models: [{ id: "velo", context: 131072, reasoning: true }], default: { reply: [{ text: "Velo reply to: {{user}}" }] } });
  const kyro = await FakeConsole.start(upstream.url, [{ id: "velo", filters: true, ultracode: true }]);
  try {
    // SSH_CONNECTION: the engine says where to sign in instead of opening the tester's browser.
    const app = await launch({ noServer: true, folder: false, trust: false, waitReady: false, env: { SSH_CONNECTION: "127.0.0.1 1 127.0.0.1 2" } });
    await toProject(app, "Kyro");
    let code = "";
    const seen = await wizard(app, [
      {
        title: /^Address of your Kyro console/,
        run: async (p) => {
          const wp = p.locator("[data-testid=first-run] .wp").first();
          await expect(wp.locator("form input")).toHaveValue("https://kyro.skynest.uk/v1");
          await wp.locator("form input").fill(kyro.base);
          await wp.getByRole("button", { name: "Continue" }).click();
        },
      },
      { title: /(How should this computer|Sign in or|connect to)/i, pick: /^Sign in with your Kyro account/ },
      {
        title: /^Sign in/,
        run: async (p) => {
          const fr = p.locator("[data-testid=first-run]");
          await expect(fr.locator(".code")).toHaveText("KDTS-7Q4X", { timeout: 20_000 });
          await expect(fr).toContainText(kyro.url + "/device");
          await expect(fr.getByRole("status")).toContainText("Waiting for you to confirm");
          // Where the sign-in will be kept: a file in this home's signin folder (a throwaway home is as open as its folder).
          await expect(fr).toContainText(`Your sign-in is kept in a file in ${join(app.home.dir, "signin")}. Anyone who can open that folder can read it.`);
          await expect(fr.locator("nav[aria-label='Setup steps'] li[aria-current=step]")).toContainText("Sign in");
          code = "KDTS-7Q4X";
          await shot(app, "firstrun-kyro-sign-in-code");
          kyro.approve(); // the user confirmed the code on the console
        },
      },
      {
        // "Signed in as Test User (member) · 1 model" said above the page's question; still the Sign in step.
        title: /^Name this server/,
        run: async (p) => {
          const fr = p.locator("[data-testid=first-run]");
          const wp = fr.locator(".wp").first();
          await expect(wp.locator(".done")).toContainText(/^Signed in as Test User/);
          await expect(fr.locator("nav[aria-label='Setup steps'] li[aria-current=step]")).toContainText("Sign in");
          await shot(app, "firstrun-kyro-signed-in");
          await wp.locator("form input").fill("kyro");
          await wp.getByRole("button", { name: "Continue" }).click();
        },
      },
      { title: /^(Choose a model|Which model)/, pick: /velo/ },
      { title: /^Load /, pick: /^(Yes|Load)/ },
      { title: /^How much should Kyro ask/, pick: /^Ask/ },
    ]);
    expect(code).toBe("KDTS-7Q4X");
    await expect(app.composer()).toBeVisible({ timeout: 30_000 });
    await app.waitForText("Ready when you are");
    await expect(app.page.getByRole("log", { name: "Conversation" })).not.toContainText(/Folder trusted|sign-in code|Signed in as|Connected to|reads freely/);
    await shot(app, "firstrun-kyro-done");
    const s = await waitSettings(app, (s) => s.providers?.some((p: any) => p.preset === "kyro") && s.model?.model === "velo");
    const p = s.providers.find((p: any) => p.preset === "kyro");
    expect(p.base_url).toBe(kyro.base);
    // The sign-in is kept in the home's signin folder, never in settings.json.
    expect(JSON.stringify(s)).not.toMatch(/at-[0-9a-f]{8}|rt-[0-9a-f]{8}/);
    const signins = join(app.home.dir, "signin");
    await until("the sign-in kept", () => existsSync(signins) && readdirSync(signins).some((f) => f.endsWith(".json") && /rt-[0-9a-f]{16}/.test(readFileSync(join(signins, f), "utf8"))));
    expect(kyro.paths).toContain("POST /oauth/device");
    expect(kyro.paths).toContain("POST /oauth/token");
    await app.sendMessage("hello console");
    await app.waitForText("Velo reply to: hello console");
    expect(kyro.chats.length).toBeGreaterThan(0);
    test.info().annotations.push({ type: "pages", description: seen.join(" / ") });
  } finally {
    await kyro.stop();
    await upstream.stop();
  }
});

/** Every file under a folder with its SHA-256 and time, to see that nothing changed. */
function digest(dir: string): Record<string, string> {
  const out: Record<string, string> = {};
  const walk = (d: string) => {
    if (!existsSync(d)) return;
    for (const f of readdirSync(d)) {
      const p = join(d, f);
      if (statSync(p).isDirectory()) walk(p);
      else out[p.slice(dir.length)] = createHash("sha256").update(readFileSync(p)).digest("hex") + ":" + statSync(p).mtimeMs;
    }
  };
  walk(dir);
  return out;
}

test("first run: the welcome says the app asks GitHub for a newer version, and how to turn that off", async ({ launch }) => {
  const feed = await releaseFeed("0.1.0"); // stands for GitHub; nothing is asked before the first minute
  const first = { noServer: true, folder: false, trust: false, waitReady: false } as const;
  try {
    // An app that checks: the line, and the way to turn it off.
    const app = await launch({ ...first, env: { KYRO_DESKTOP_UPDATE_FEED: feed.url } });
    await app.waitForText("Welcome to Kyro Desktop.");
    const line = app.page.locator("[data-testid=firstrun-updates]");
    await expect(line).toContainText("asks GitHub for a newer version every two hours");
    await expect(line).toContainText("Settings › Updates and about › Off");
    await shot(app, "firstrun-welcome-updates");
    await app.quit();

    // Turned off in the installer (prefs.updates off): it asks only when told to.
    const off = await launch({ ...first, env: { KYRO_DESKTOP_UPDATE_FEED: feed.url }, prefs: { updates: "off" } });
    await off.waitForText("Welcome to Kyro Desktop.");
    await expect(off.page.locator("[data-testid=firstrun-updates]")).toContainText("only when you press Check now in Settings › Updates and about");
    await off.quit();

    // A build that never checks (a throwaway home without a feed): no line.
    const never = await launch(first);
    await never.waitForText("Welcome to Kyro Desktop.");
    await never.page.waitForTimeout(1000);
    await expect(never.page.locator("[data-testid=firstrun-updates]")).toHaveCount(0);
  } finally {
    await feed.stop();
  }
});

test("first run: the import from a fake Kyro Code folder, and Not now", async ({ launch }) => {
  const kyroCode = {
    "settings.json": JSON.stringify({ providers: [{ name: "lab", kind: "openai", base_url: "http://127.0.0.1:47999/v1", preset: "custom" }], model: { provider: "lab", model: "m1" } }, null, 2),
    "KYRO.md": "Prefer small commits.\n",
    "skills/kd-old/SKILL.md": "---\nname: kd-old\ndescription: An imported skill.\n---\nDo it.\n",
    "commands/kd-old.md": "Say old.\n",
  };
  const app = await launch({ noServer: true, folder: false, trust: false, waitReady: false, kyroCode });
  const page = app.page;
  const from = join(app.home.user, ".kyro");
  const before = digest(from);
  await app.waitForText("Kyro Code is set up on this computer.");
  const what = page.getByRole("group", { name: "What to import from Kyro Code" });
  await expect(what).toContainText("Servers and keys");
  await expect(what).toContainText("(lab)");
  // The e2e homes set KYRO_HOME, so memory is shared with Kyro Code: the offer is your instructions alone.
  await expect(what).not.toContainText("Your instructions and memory");
  await what.getByText("Your instructions", { exact: true }).click();
  await what.getByText("Skills, commands, agents and guides").click();
  await shot(app, "firstrun-import-offer");
  await page.getByRole("button", { name: "Import" }).click();
  await waitSettings(app, (s) => (s.providers ?? []).some((p: any) => p.name === "lab"));
  await until("the files copied", () => existsSync(join(app.home.dir, "KYRO.md")) && existsSync(join(app.home.dir, "skills", "kd-old", "SKILL.md")) && existsSync(join(app.home.dir, "commands", "kd-old.md")));
  expect(readFileSync(join(app.home.dir, "KYRO.md"), "utf8")).toContain("Prefer small commits.");
  await expect(page.getByText("Server lab")).toBeVisible();
  await expect(page.getByText(/the servers you imported are ready/)).toBeVisible();
  // the card says it is done, no longer asks; one file is "1 file"
  await expect(page.getByRole("heading", { name: "Imported from Kyro Code" })).toBeVisible();
  await expect(page.getByText("Import its servers and your settings?")).toHaveCount(0);
  await expect(page.getByText("Skills (1 file).")).toBeVisible();
  await shot(app, "firstrun-import-done");
  expect(digest(from)).toEqual(before);

  // Another app's first run with the same Kyro Code folder: Not now hides the offer and remembers it.
  const second = await launch({ noServer: true, folder: false, trust: false, waitReady: false, kyroCode });
  await second.waitForText("Kyro Code is set up on this computer.");
  await second.page.getByRole("button", { name: "Not now" }).click();
  await expect(second.page.getByText("Kyro Code is set up on this computer.")).toHaveCount(0);
  await waitPrefs(second, (p) => p.importDeclined === true);
});
