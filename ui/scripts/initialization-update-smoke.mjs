import assert from "node:assert/strict";
import fs from "node:fs/promises";
import { createWorkbench } from "./workbench-fixture.mjs";

const calls = [];
let update = { phase: "idle", currentVersion: "0.2.2" };
let stops = 0;
const f = await createWorkbench({
  initialization: { required: true, tracked: true, started: true },
  clientContext: { mode: "local", connection_id: "local", client_platform: "windows", server_platform: "windows" },
  waitForReady: false,
  nativeRequest: async body => {
    if (body.action !== "appUpdate") return body.action === "workbenchReady" ? true : null;
    calls.push(body.operation);
    if (body.operation === "check") update = { ...update, phase: "current" };
    if (body.operation === "install") update = { ...update, phase: "downloading", receivedBytes: 50, totalBytes: 100 };
    if (body.operation === "complete") update = { ...update, phase: "installing" };
    return update;
  },
  beforeNavigate: async (page, state) => {
    state.account.guest_system = "debian-13";
    Object.assign(state.status, { ready: false, vm_running: false,
      job: { id: "failed-start", kind: "start", running: false, error: "缺少获准的出口定位服务，无法确认出口国家或地区，外网保持关闭" } });
    await page.route("**/api/stop", route => {
      assert.equal(route.request().headers()["x-cage-initiator"], "setup", "the setup update must keep its authorized initiator");
      stops++;
      state.status.job = { id: `update-stop-${stops}`, kind: "stop", running: true };
      return route.fulfill({ json: state.status.job });
    });
  },
});
const { page, state } = f;
const count = operation => calls.filter(value => value === operation).length;
const publish = async value => {
  update = value;
  await page.evaluate(detail => window.dispatchEvent(new CustomEvent("cage-app-update", { detail })), value);
};
try {
  page.setDefaultTimeout(8000);
  await page.getByRole("heading", { name: "继续完成环境安装", exact: true }).waitFor();
  await page.waitForFunction(() => Boolean(window.cageWorkbenchAction));
  assert.equal(await page.getByRole("complementary", { name: "项目与终端" }).count(), 0);
  await page.exposeFunction("initialUpdateCheckCount", () => count("check"));
  await page.waitForFunction(async () => await window.initialUpdateCheckCount() >= 1);
  await publish({ phase: "available", currentVersion: "0.2.2", latestVersion: "0.2.3" });
  await page.getByRole("button", { name: "下载更新", exact: true }).click();
  await page.getByRole("button", { name: "正在下载更新 50%", exact: true }).waitFor();
  assert.equal(count("install"), 1);
  assert.equal(stops, 0, "downloading must not stop initialization");

  await publish({ ...update, phase: "ready" });
  const dialog = page.getByRole("dialog", { name: "停止环境并安装更新？" });
  await dialog.waitFor();
  await dialog.getByRole("button", { name: "取消", exact: true }).click();
  assert.equal(count("complete"), 0);
  await page.getByRole("button", { name: "安装已下载的更新", exact: true }).click();
  await dialog.getByRole("button", { name: "保存并停止环境后安装", exact: true }).click();
  await dialog.getByText("正在等待环境停止，完成后继续安装…", { exact: true }).waitFor();
  assert.equal(stops, 1);
  assert.equal(count("complete"), 0, "accepted stop must not be treated as finished");
  state.status.job = { ...state.status.job, running: false, error: "测试：停止失败" };
  await dialog.getByText("测试：停止失败", { exact: true }).waitFor();
  assert.equal(count("complete"), 0, "failed stop must block installation");
  await dialog.getByRole("button", { name: "重试停止并安装", exact: true }).click();
  await dialog.getByText("正在等待环境停止，完成后继续安装…", { exact: true }).waitFor();
  assert.equal(stops, 2);
  state.status.job = { ...state.status.job, running: false };
  state.status.vm_running = false;
  await page.getByRole("button", { name: "正在安装更新，完成后自动重启", exact: true }).waitFor();
  assert.equal(count("complete"), 1);
  assert.equal(count("install"), 1, "a prepared update must not be downloaded again");
  assert.deepEqual(f.errors, []);
  if (process.env.CAGE_INITIALIZATION_EVIDENCE) {
    await fs.mkdir(process.env.CAGE_INITIALIZATION_EVIDENCE, { recursive: true });
    await page.screenshot({ path: `${process.env.CAGE_INITIALIZATION_EVIDENCE}/initialization-update.png`, fullPage: true });
  }
  console.log("PASS initialization update: tray event, download, confirmation, setup-authorized stop, failure rejection and verified handoff");
} finally {
  await f.browser.close();
}
