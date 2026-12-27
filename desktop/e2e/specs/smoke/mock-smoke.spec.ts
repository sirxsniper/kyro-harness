// The mock project's own check: the frontend with its mock backend loads
// in the installed Edge without an error. Each frontend area adds its own
// mock specs in specs/<area>/mock-*.spec.ts.

import { test, expect } from "../../lib/fixtures.ts";

test("the frontend loads on its mock backend without errors", async ({ page, mockURL }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  await page.goto(mockURL);
  await expect(page).toHaveTitle(/Kyro Desktop/);
  await expect(page.locator("body")).toContainText("Kyro Desktop");
  expect(errors).toEqual([]);
});
