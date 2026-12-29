// The live suite's apps get the live server's key variable: the e2e library
// leaves every variable that may hold a key out of an app's environment
// (appEnv drops *_KEY, tokens, passwords), and the live specs save their
// server with key_env naming KC_LIVE_KEY, so without it each request went
// out with no key and L1's wizard stayed on its API key page. Checked here
// with no window, no server and no real key (a made-up value), in the mock
// project and the live one.

import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { test, expect } from "../../lib/fixtures.ts";
import { appEnv, type Home } from "../../lib/home.ts";
import { live, liveKeyEnv, onLive, type LiveProxy } from "./live-lib.ts";

test("a live launch passes the live server's key variable on to the app, which appEnv otherwise leaves out", () => {
  const name = live.keyEnv;
  const old = process.env[name];
  process.env[name] = ["not", "a", "real", "value"].join("-");
  try {
    const h = { dir: "home", user: "user", root: "root" } as unknown as Home;
    expect(appEnv(h)[name], "appEnv leaves the key out by itself").toBeUndefined();
    const o = onLive({ url: "http://127.0.0.1:9/v1" } as unknown as LiveProxy, { env: { PATH: "fakebin" } });
    expect(appEnv(h, o.env)[name], "onLive passes it on").toBe(process.env[name]);
    expect(o.env?.PATH, "a spec's own env is kept").toBe("fakebin");
    delete process.env[name];
    expect(liveKeyEnv(), "nothing when the variable is not set").toEqual({});
  } finally {
    if (old === undefined) delete process.env[name];
    else process.env[name] = old;
  }
  // Every live launch that does not go through onLive passes it itself.
  const src = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "live-suite.spec.ts"), "utf8");
  const direct = [...src.matchAll(/launch\(\{[^\n]*/g)].map((m) => m[0]);
  expect(direct.length, "L1 launches the app itself").toBeGreaterThan(0);
  for (const line of direct) expect(line).toContain("liveKeyEnv()");
});
