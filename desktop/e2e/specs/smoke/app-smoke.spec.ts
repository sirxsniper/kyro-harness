// The smoke test: the app starts with a throwaway home on the fake model
// server, opens the project, a message typed in the window is sent to the
// model, and the streamed reply is on screen.

import { test, expect } from "../../lib/fixtures.ts";

test("starts, connects to the fake model, sends a message and shows the streamed reply", async ({ launch }) => {
  const app = await launch({
    script: {
      models: [{ id: "fake-model", context: 131072, reasoning: true }],
      turns: [
        {
          name: "greet",
          match: { user: "^hello from the e2e test" },
          tps: 120,
          reply: [{ reasoning: "A greeting from the test." }, { text: "Hello! The fake model streamed this reply to: {{user}}" }],
        },
      ],
    },
  });
  // The window is Kyro Desktop's, and the session runs on the fake model.
  expect(await app.page.title()).toMatch(/Kyro Desktop/);
  const sessions = await app.sessions();
  expect(sessions).toHaveLength(1);
  await app.screenshot("01-ready");

  await app.sendMessage("hello from the e2e test");
  await app.waitForText("Hello! The fake model streamed this reply to: hello from the e2e test");
  await app.screenshot("02-reply");

  // The model got the message, with Kyro's tools and instructions.
  const chats = await app.fake!.chats();
  const greet = chats.find((c) => c.turn === "greet");
  expect(greet, JSON.stringify(chats, null, 1)).toBeTruthy();
  expect(greet!.user).toBe("hello from the e2e test");
  // Today's date came as Kyro's note after the words, not in them.
  expect(greet!.notes ?? "").toMatch(/^<system-reminder>\n\[Kyro\] Today is /);
  expect(greet!.tools?.length ?? 0).toBeGreaterThan(5);
  expect(greet!.outcome).toBe("done");

  // The reply came streamed, in several frames.
  const appends = (await app.protocolEvents()).filter((e) => e.type === "item_append" && e.field === "text");
  expect(appends.length).toBeGreaterThan(1);
});
