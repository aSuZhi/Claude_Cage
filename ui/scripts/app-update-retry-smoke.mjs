import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";

const epoch = new Date("2026-11-07T14:00:00Z");
for (const platform of ["darwin", "windows", "linux"]) {
  const calls = [];
  let update = platform === "linux" ? { phase: "manual", message: "使用系统包更新" } : {
    phase: "failed", message: "更新源请求受限，请稍后重试", currentVersion: "0.1.0", latestVersion: "0.2.0",
    retryable: true, retryAt: new Date(+epoch + 60*60*1000).toISOString(),
  };
  const fixture = await createWorkbench({
    clientContext: { mode: "local", connection_id: "local", client_platform: platform, server_platform: platform, connection: { state: "disconnected" } },
    beforeNavigate: page => page.clock.install({ time: epoch }),
    nativeRequest: async body => {
      if (body.action !== "appUpdate") return null;
      calls.push(body.operation);
      if (body.operation === "check") update = platform === "linux"
        ? { phase: "manual", currentVersion: "0.1.0", message: "使用系统包更新" }
        : { phase: "current", currentVersion: "0.1.0", retryAt: "" };
      return update;
    },
  });
  const { page, browser, errors } = fixture;
  try {
    await page.reload();
    await page.getByRole("heading",{name:"Claude Cage"}).waitFor();
    await page.clock.fastForward(7*60*60*1000);
    assert.deepEqual(calls,[]);
    assert.equal(await page.locator(".app-update-button").count(),0);
  } finally { await browser.close(); }
}
