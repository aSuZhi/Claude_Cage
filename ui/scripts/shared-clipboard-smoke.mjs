// Production workbench and RFB input with an isolated recording native bridge.
// The user's OS clipboard, profile and Claude conversations are never accessed.
import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";
import { startDisplay } from "./rfb-wire-fixture.mjs";

const display = await startDisplay(process.env.CAGE_UI_URL || "http://127.0.0.1:5198", { sharedClipboard: true });
let revision = 1, clipboard = { text: "initial host text" };
const writes = [];
const { browser, page, state, errors } = await createWorkbench({
  mockWebSockets: false, url: display.url,
  nativeRequest: request => {
    if (request.action === "clipboardWrite") { clipboard = { text: request.text }; revision++; return true; }
    if (request.action === "clipboardRevision") return revision;
    if (request.action === "clipboardSyncRead") return { ...clipboard, revision };
    if (request.action === "clipboardSyncWrite") {
      if (request.revision !== revision) return { revision, superseded: true };
      clipboard = Object.fromEntries(Object.entries(request).filter(([key]) => ["text","png","files"].includes(key)));
      writes.push(clipboard); return { revision: ++revision };
    }
    return true;
  },
});
const waitFor = async predicate => { for (let attempt = 0; attempt < 100; attempt++) { if (predicate()) return; await page.waitForTimeout(30); } assert.ok(predicate(),"clipboard state did not arrive"); };
try {
  await page.route("**/api/claude-desktop", route => route.fulfill({ json: { installed: true, running: true, failed: false, managed: true, version: "fixture" } }));
  state.status.ready = state.status.vm_running = true;
  await page.reload();
  await page.getByRole("button",{ name:"Claude Desktop", exact:true }).click();
  await page.getByText("正在连接画面",{ exact:true }).waitFor({ state:"hidden" });
  await page.waitForTimeout(650);
  assert.equal(display.stats.clipboardConnections, 0);
  assert.equal(display.stats.clipboardUpdates.length, 0);
  assert.deepEqual(writes, []);
  assert.deepEqual(errors, []);
  console.log("PASS: idle desktop neither reads nor writes the shared clipboard");
} finally { await browser.close(); await display.close(); }
