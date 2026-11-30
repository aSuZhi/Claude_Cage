import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";

const calls = [];
const { page, browser, errors } = await createWorkbench({ beforeNavigate: page => page.clock.install(), nativeRequest: async body => {
  if (body.action === "appUpdate") calls.push(body.operation);
  return body.action === "workbenchReady" ? true : null;
}});
try {
  await page.reload();
  await page.getByRole("heading", { name: "Claude Cage" }).waitFor();
  await page.evaluate(() => {
    window.dispatchEvent(new Event("focus"));
    window.dispatchEvent(new CustomEvent("cage-app-update", { detail: { phase:"ready" } }));
  });
  await page.clock.fastForward(6 * 60 * 60 * 1000 + 60000);
  assert.deepEqual(calls, []);
  assert.equal(await page.locator(".app-update-button").count(), 0);
  assert.deepEqual(errors, []);
} finally { await browser.close(); }
