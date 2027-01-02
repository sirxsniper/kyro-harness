// Settings › Models and servers and Behaviour's engine rows, in the real
// window: each row opens the engine's own box (its picker or field),
// answered in the Settings dialog as a user would; the change lands in the
// engine's settings.json (keys in keys.json in a throwaway home) and the
// next request to the model carries it. A server is added, tested and
// removed; the Kyro console's switches (Filters, Ultracode) reach the
// console's requests.

import { readFileSync } from "node:fs";
import { test, expect } from "../lib/fixtures.ts";
import { FakeModel, type Script } from "../lib/fake.ts";
import { until } from "../lib/env.ts";
import { drive, FakeConsole, idle, keysFile, openSettings, readJSON, row, said, settled, shot, waitSettings } from "./settings-lib.ts";

const script: Script = {
  models: [
    { id: "fake-model", context: 131072, reasoning: true, efforts: ["low", "medium", "high"], loaded: true },
    { id: "fake-other", context: 65536, vision: true, loaded: true },
  ],
  default: { reply: [{ text: "Fake reply to: {{user}}" }] },
};

test("models and roles: main, vision and subagent models, subagents at once, effort, context window, a silent server, the Exa key, the SearXNG address", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const id = (await app.sessions())[0].id;
  const sec = await openSettings(app, "models", "Models and servers");

  // The servers list: the fake one, its address; Check the servers pings it.
  await expect(sec.locator(".item").filter({ hasText: "fake" }).first()).toContainText(new URL(app.fake!.url).host);
  await sec.getByRole("button", { name: /Check the servers/ }).click();
  await expect(sec.locator(".item").filter({ hasText: "fake" }).first()).toContainText(/answers/, { timeout: 30_000 });
  await shot(app, "models-servers");

  // Reasoning effort: saved, and sent with the next request.
  await sec.getByRole("button", { name: /^Reasoning effort:/ }).click();
  const eff = await drive(page, [{ title: /effort|reasoning|thinking/i, pick: /^high/ }]);
  expect(eff.length).toBeGreaterThan(0);
  await waitSettings(app, (s) => s.effort === "high");
  // The next request carries it.
  await page.keyboard.press("Escape");
  await app.sendMessage("how hard do you think");
  await app.waitForText("Fake reply to: how hard do you think");
  await idle(app, id);
  expect(((await app.fake!.chats()).find((c) => c.user === "how hard do you think") as any)?.effort).toBe("high");
  await openSettings(app, "models");

  // Main model.
  await sec.getByRole("button", { name: /^Main model:/ }).click();
  const main = await drive(page, [{ title: /^Choose a model/, pick: /fake-other/ }]);
  expect(main[0].options.join(" ")).toMatch(/fake-model/);
  const s1 = await waitSettings(app, (s) => s.model?.model === "fake-other");
  expect(s1.model.provider).toBe("fake");
  await expect(sec.getByRole("button", { name: /^Main model:/ })).toContainText("fake-other · fake");

  // The vision model.
  await sec.getByRole("button", { name: /^Vision model:/ }).click();
  await drive(page, [{ title: /^Choose the vision model/, pick: /fake-other/ }]);
  await waitSettings(app, (s) => s.vision_model?.model === "fake-other");

  // The subagent model.
  await sec.getByRole("button", { name: /^Subagent model:/ }).click();
  await drive(page, [{ title: /subagent|helper/i, pick: /fake-model/ }]);
  await waitSettings(app, (s) => s.subagent_model?.model === "fake-model");

  // Subagents at once: the design's segmented control (Automatic · 0 · 1 · 2 · 3 · 4 · 8).
  const agents = sec.getByRole("radiogroup", { name: "Subagents at once" });
  await agents.getByRole("radio", { name: "2", exact: true }).click();
  await waitSettings(app, (s) => s.max_subagents === 2);
  await settled(agents);
  await expect(agents.getByRole("radio", { name: "2", exact: true })).toHaveAttribute("aria-checked", "true");

  // The context window.
  await sec.getByRole("button", { name: /^Context window:/ }).click();
  const ctx = await drive(page, [{ title: /context/i, pick: /32k|32,768|32 768|32K/ }]);
  expect(ctx[0].options.length).toBeGreaterThan(1);
  await waitSettings(app, (s) => s.context_limit > 0 && s.context_limit <= 32768);

  // Wait for a silent server.
  const wait = sec.getByRole("radiogroup", { name: "Wait for a silent server" });
  await wait.getByRole("radio", { name: "5 min" }).click();
  await waitSettings(app, (s) => s.idle_timeout_sec === 300);
  await settled(wait);
  await expect(wait.getByRole("radio", { name: "5 min" })).toHaveAttribute("aria-checked", "true");

  // The Exa key: kept in the key store (keys.json in a throwaway home), never in settings.json.
  await sec.getByLabel("Web search key (Exa)").fill("exa-e2e-key-0123456789");
  await row(sec, "Web search key (Exa)").getByRole("button", { name: "Save" }).click();
  await said(sec, "Web search key (Exa)");
  await until("the Exa key kept", () => JSON.stringify(readJSON(keysFile(app)) ?? {}).includes("exa-e2e-key-0123456789"));
  expect(readFileSync(`${app.home.dir}/settings.json`, "utf8")).not.toContain("exa-e2e-key");
  await expect(sec.getByLabel("Web search key (Exa)")).toHaveAttribute("placeholder", /key/);

  // The SearXNG address beside it: optional, an http(s) address alone in
  // settings.json's searxng_url; one that is not is refused and stays.
  await sec.getByLabel("SearXNG address (optional)").fill("ftp://192.0.2.10");
  await row(sec, "SearXNG address (optional)").getByRole("button", { name: "Save" }).click();
  await said(sec, "SearXNG address (optional)", /Not a SearXNG address/);
  await expect(sec.getByLabel("SearXNG address (optional)")).toHaveValue("ftp://192.0.2.10");
  await sec.getByLabel("SearXNG address (optional)").fill("http://192.0.2.10:8888/");
  await row(sec, "SearXNG address (optional)").getByRole("button", { name: "Save" }).click();
  await said(sec, "SearXNG address (optional)");
  await waitSettings(app, (s) => s.searxng_url === "http://192.0.2.10:8888");
  await expect(sec.getByLabel("SearXNG address (optional)")).toHaveAttribute("placeholder", "http://192.0.2.10:8888");
  await row(sec, "SearXNG address (optional)").getByRole("button", { name: "Use none" }).click();
  await waitSettings(app, (s) => !s.searxng_url);
  await shot(app, "models-roles");

  // The next turn runs on fake-other with the effort set.
  await page.keyboard.press("Escape");
  const before = (await app.fake!.chats()).length;
  await app.sendMessage("which model answers");
  await app.waitForText("Fake reply to: which model answers");
  await idle(app, id);
  const req = (await app.fake!.chats()).slice(before).find((c) => c.user === "which model answers") as any;
  expect(req?.model).toBe("fake-other");
  await expect(page.getByRole("log", { name: "Conversation" })).not.toContainText("Model:");
});

test("servers: one added by address with a key, tested, its key changed, removed", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const second = await FakeModel.start({ models: [{ id: "second-model", context: 32768, loaded: true }], default: { reply: [{ text: "Second server." }] } });
  try {
    const sec = await openSettings(app, "models");
    await expect(sec.locator(".item")).toHaveCount(1);
    await sec.getByRole("button", { name: "Add a server" }).click();
    const seen = await drive(page, [
      { title: /Name this server/i, text: "second" },
      { title: /^API key/i, text: "sk-e2e-second-key" },
      { title: /^Server address/i, text: second.url },
      { title: /^Choose a model/i, pick: /second-model/ },
      { title: /^Use .*for|Use it/i, pick: /./ },
      { title: /./, pick: /address/i },
    ]);
    expect(seen.map((b) => b.title).join(" / ")).toMatch(/Name this server/);
    await shot(app, "models-server-added");
    const s = await waitSettings(app, (s) => s.providers?.length === 2, "the second server saved");
    const added = s.providers.find((p: any) => p.base_url.includes(new URL(second.url).host));
    expect(added, JSON.stringify({ s, seen })).toBeTruthy();
    expect(JSON.stringify(s)).not.toContain("sk-e2e-second-key");
    await until("its key kept", () => JSON.stringify(readJSON(keysFile(app)) ?? {}).includes("sk-e2e-second-key"));
    await expect(sec.locator(".item").filter({ hasText: added.name })).toBeVisible();

    // Test the connection: the server is asked for its models, with the key.
    const n = (await second.requests()).length;
    await sec.locator(".item").filter({ hasText: added.name }).getByRole("button", { name: "Test" }).click();
    await until("the server tested", async () => (await second.requests(n)).some((r) => r.path.endsWith("/models") && r.has_key));
    await drive(page, [{ title: /./, pick: /./ }], 1500).catch(() => []);

    // A new key from the server's menu.
    await sec.getByRole("button", { name: `More for ${added.name}` }).click();
    await page.getByRole("menuitem", { name: /Set or change the key/ }).click();
    await drive(page, [{ title: /key/i, text: "sk-e2e-second-new" }]);
    await until("the new key kept", () => JSON.stringify(readJSON(keysFile(app)) ?? {}).includes("sk-e2e-second-new"));

    // The new server's model became the one in use: back to the first one before removing it.
    await expect(sec.getByRole("button", { name: /^Main model:/ })).toContainText("second-model");
    await sec.getByRole("button", { name: /^Main model:/ }).click();
    await drive(page, [{ title: /^Choose a model/, pick: /fake-model/ }]);
    await waitSettings(app, (s) => s.model?.provider === "fake");

    // Remove it, from its menu: the engine asks first.
    await sec.getByRole("button", { name: `More for ${added.name}` }).click();
    await page.getByRole("menuitem", { name: /Remove this server/ }).click();
    // The window asks first (its key goes too); Keep it leaves it.
    const ask = sec.getByRole("group", { name: `Remove ${added.name}?` });
    await expect(ask).toBeVisible();
    await shot(app, "models-server-remove-ask");
    await ask.getByRole("button", { name: "Keep it" }).click();
    await expect(ask).toHaveCount(0);
    expect(readJSON(`${app.home.dir}/settings.json`).providers).toHaveLength(2);
    await sec.getByRole("button", { name: `More for ${added.name}` }).click();
    await page.getByRole("menuitem", { name: /Remove this server/ }).click();
    await sec.getByRole("group", { name: `Remove ${added.name}?` }).getByRole("button", { name: "Remove it" }).click();
    await waitSettings(app, (s) => s.providers?.length === 1, "the server removed");
    await expect(sec.locator(".item").filter({ hasText: added.name })).toHaveCount(0);
    await shot(app, "models-server-removed");
  } finally {
    await second.stop();
  }
});

test("Kyro console switches: Filters and Ultracode, kept for the server, reach the console's requests", async ({ launch }) => {
  const fake = await FakeModel.start({ models: [{ id: "velo", context: 131072, reasoning: true }], default: { reply: [{ text: "Console reply to: {{user}}" }] } });
  const kyro = await FakeConsole.start(fake.url, [{ id: "velo", filters: true, ultracode: true }]);
  try {
    const app = await launch({
      noServer: true,
      settings: { providers: [{ name: "kyro", kind: "openai", base_url: kyro.base, preset: "kyro", key_name: "kyro" }], model: { provider: "kyro", model: "velo" } },
    });
    // the console's key, where a throwaway home keeps keys
    const { writeFileSync } = await import("node:fs");
    writeFileSync(keysFile(app), JSON.stringify({ kyro: "kyro-e2e-key" }));
    const page = app.page;
    const id = (await app.sessions())[0].id;
    const sec = await openSettings(app, "models");
    await expect(sec.getByRole("heading", { name: "Kyro console switches" })).toBeVisible({ timeout: 20_000 });
    const filters = sec.getByRole("switch", { name: "Filters" });
    const ultra = sec.getByRole("switch", { name: "Ultracode" });
    await expect(filters).toHaveAttribute("aria-checked", "true");
    await expect(ultra).toHaveAttribute("aria-checked", "false");
    await filters.click();
    await expect(filters).toHaveAttribute("aria-checked", "false", { timeout: 20_000 });
    await settled(filters);
    await ultra.click();
    await expect(ultra).toHaveAttribute("aria-checked", "true", { timeout: 20_000 });
    await settled(ultra);
    const s = await waitSettings(app, (s) => s.providers?.[0]?.options?.filters === false && s.providers?.[0]?.options?.ultracode === true);
    expect(s.providers[0].options).toEqual({ filters: false, ultracode: true });
    await shot(app, "models-console-switches");

    await page.keyboard.press("Escape");
    await app.sendMessage("hello console");
    await app.waitForText("Console reply to: hello console");
    await idle(app, id);
    const chat = kyro.chats.findLast((c) => JSON.stringify(c.messages ?? []).includes("hello console"));
    expect(chat?.filters).toBe(false);
    expect(chat?.ultracode).toBe(true);
    // The header says the replies are uncensored.
    await expect(page.getByText(/uncensored/i).first()).toBeVisible();
  } finally {
    await kyro.stop();
    await fake.stop();
  }
});

test("behaviour: compact when idle, format after edits, review plans, bench results in the browser", async ({ launch }) => {
  const app = await launch({ script });
  const page = app.page;
  const sec = await openSettings(app, "behaviour", "Behaviour");
  for (const [label, field] of [
    ["Format after edits", "format_after_edit"],
    ["Review plans before approval", "plan_review"],
  ] as const) {
    const sw = sec.getByRole("switch", { name: label });
    await expect(sw).toHaveAttribute("aria-checked", "false");
    await sw.click();
    await waitSettings(app, (s) => s[field] === true, `${label} saved`);
    await expect(sw).toHaveAttribute("aria-checked", "true", { timeout: 20_000 });
    await settled(sw);
    await said(sec, label);
  }
  const bench = sec.getByRole("switch", { name: "Open bench results in the browser" });
  const was = (await bench.getAttribute("aria-checked")) === "true";
  await bench.click();
  await waitSettings(app, (s) => s.bench_open_browser === !was);
  await settled(bench);

  // Compact when idle: the design's two selects (after N min, from N% full); the engine's two boxes answered by the window.
  await expect(sec.getByRole("button", { name: "Compact when idle: After 10 min" })).toBeVisible();
  await sec.getByRole("button", { name: /^Only from: from 15% full/ }).click();
  await page.getByRole("menuitemradio", { name: "from 25% full" }).click();
  await waitSettings(app, (s) => s.idle_compact_minutes === 10 && s.idle_compact_percent === 25);
  await expect(sec.getByRole("button", { name: /^Only from: from 25% full/ })).toBeVisible({ timeout: 20_000 });
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await shot(app, "behaviour-engine-rows");
  // Nothing of these changes in the conversation.
  await page.keyboard.press("Escape");
  await expect(page.getByRole("log", { name: "Conversation" })).not.toContainText(/Format after edits|Plan review|Compact/);
});
