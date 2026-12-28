// The live Kyro Cloud spec (specs/live/live-cloud.spec.ts, run only by hand
// against production) signs the device the owner approved out whatever
// fails before: its sign-out runs in a finally around every step that may
// fail, never only as a last step that a failure skips (which left the
// device signed in on kyro.skynest.uk, and with KD_KEEP=1 its refresh token
// in the kept home). Read from the spec's source here, in the mock project:
// no window, no console, no browser page.

import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { test, expect } from "../../lib/fixtures.ts";

test("the live Kyro Cloud spec signs out in a finally around its steps", () => {
  const src = readFileSync(join(dirname(fileURLToPath(import.meta.url)), "..", "live", "live-cloud.spec.ts"), "utf8");
  const signIn = src.indexOf('test.step("sign in');
  const tryAt = src.lastIndexOf("try {", signIn);
  const fin = src.indexOf("} finally {", signIn);
  expect(signIn, "the spec signs in").toBeGreaterThan(0);
  expect(tryAt, "a try opens before the sign-in").toBeGreaterThan(0);
  expect(fin, "a finally closes it").toBeGreaterThan(signIn);
  const steps = [...src.slice(tryAt, fin).matchAll(/test\.step\("([^"]+)"/g)].map((m) => m[1]);
  expect(steps).toEqual(expect.arrayContaining(["sign in: one device code for the owner to approve", "a real picture", "a real song: plays and seeks"]));
  expect(src.slice(fin), "the finally signs out").toMatch(/^\} finally \{[\s\S]*?signOut\(app\)/);
  expect(src.slice(fin).match(/test\.step\(/g)?.length ?? 0, "no step after the sign-out that a failure skips").toBeLessThanOrEqual(1);
});
