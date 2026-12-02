import assert from "node:assert/strict";
import fs from "node:fs/promises";
import { createWorkbench } from "./workbench-fixture.mjs";

const evidence = process.env.CAGE_INITIALIZATION_LOCATION_EVIDENCE;
if (evidence) await fs.mkdir(evidence, { recursive: true });
let mode = "hold", failRead = false, pending;
const submissions = [];
const f = await createWorkbench({
  initialization: { required: true, tracked: true, started: true },
  clientContext: { mode: "local", connection_id: "local", client_platform: "windows", server_platform: "windows", connection: { state: "disconnected" } },
  waitForReady: false,
  beforeNavigate: async (page, state) => {
    state.account.guest_system = "debian-13";
    state.status.job = { id: "blocked-start", kind: "start", running: false,
      error: "启动环境失败：启动前的代理出口检查未通过。缺少获准的出口定位服务，无法确认出口国家或地区，外网保持关闭" };
    await page.route("**/api/settings", route => {
      const request = route.request();
      if (request.method() === "GET") {
        if (failRead) return route.fulfill({ status: 503, contentType: "text/plain; charset=utf-8", body: "测试：读取授权设置失败" });
        const settings = { ...state.settings };
        if (!settings.location_ipinfo_fallback) delete settings.location_ipinfo_fallback;
        return route.fulfill({ json: settings });
      }
      assert.equal(request.headers()["x-cage-initiator"], "setup");
      const body = request.postDataJSON();
      submissions.push(body);
      if (Object.hasOwn(body, "location_ipinfo_fallback")) {
        assert.deepEqual(Object.keys(body), ["location_ipinfo_fallback"], "authorization must not replay unrelated settings");
        if (mode === "reject") return route.fulfill({ status: 403, contentType: "text/plain; charset=utf-8", body: "测试：原生授权保存被拒绝" });
      } else {
        assert.deepEqual(Object.keys(body).sort(), ["dns_fallback_urls", "dns_public_fallback", "dns_url"], "DNS save must not replay an old authorization snapshot");
      }
      const id = `settings-${submissions.length}`;
      state.status.job = { id, kind: "settings", running: mode === "hold" };
      pending = body;
      if (mode === "job-error") state.status.job.error = "测试：设置任务失败";
      else if (mode === "job-replaced") state.status.job.id = "another-job";
      else if (mode === "ok") Object.assign(state.settings, body);
      return route.fulfill({ json: { id } });
    });
  },
});

try {
  const { page, state } = f;
  const card = page.locator(".initialization-location");
  const toggle = () => card.getByRole("switch", { name: "允许通过 ipinfo.io 查询出口国家" });
  const save = () => card.getByRole("button", { name: "保存设置", exact: true });
  const install = () => page.getByRole("button", { name: "开始安装", exact: true });
  const waitBlocked = () => page.waitForFunction(() =>
    document.querySelector(".initialization-proxy-cta button.primary")?.disabled === true,
  undefined, { timeout: 5000 });
  const waitToggle = expected => page.waitForFunction(enabled => {
    const input = document.querySelector(".initialization-location input");
    return input && !input.disabled && input.checked === enabled;
  }, expected, { timeout: 5000 });
  const enterProxy = async () => {
    await page.getByRole("button", { name: "检查 Cage 代理配置" }).click();
    await card.getByRole("heading", { name: "出口国家查询" }).waitFor();
  };
  await enterProxy();
  await waitToggle(false);
  assert.equal(await toggle().isChecked(), false, "missing preference must remain opted out");
  assert.equal(submissions.length, 0, "opening the wizard must not authorize disclosure");
  const original = structuredClone(state.settings);

  await toggle().check();
  await waitBlocked();
  assert.equal(await install().isDisabled(), true, "unsaved consent must not allow installation");
  await save().click();
  await card.getByRole("button", { name: "正在保存设置…" }).waitFor();
  await waitBlocked();
  assert.equal(await install().isDisabled(), true, "accepted pending settings are not yet saved");
  assert.equal(await card.getByText("已保存出口国家查询授权，可以继续安装。", { exact: true }).count(), 0);
  Object.assign(state.settings, pending);
  state.status.job.running = false;
  await card.getByText("已保存出口国家查询授权，可以继续安装。", { exact: true }).waitFor();
  assert.deepEqual(state.settings, { ...original, location_ipinfo_fallback: true });

  // DNS mounted with the old opt-out snapshot; its later save must preserve consent.
  mode = "ok";
  const dns = page.locator("#initialization-dns");
  if (await dns.getAttribute("open") === null) await dns.locator("summary").click();
  await dns.getByRole("textbox", { name: "加密 DNS", exact: true }).fill("https://1.1.1.1/dns-query");
  await dns.getByRole("button", { name: "保存设置", exact: true }).click();
  await dns.getByText("已保存加密 DNS，可以继续安装。", { exact: true }).waitFor();
  assert.equal(state.settings.location_ipinfo_fallback, true);
  assert.equal(state.settings.workspace, original.workspace);
  assert.equal(state.settings.timezone, original.timezone);
  assert.deepEqual(state.settings.exit_policy, original.exit_policy);

  await toggle().uncheck();
  await save().click();
  await card.getByText("已关闭出口国家查询；缺少国家证据时外网保持关闭。", { exact: true }).waitFor();
  assert.equal(state.settings.location_ipinfo_fallback, false, "explicit false must persist even when GET omits it");

  for (const [failure, message] of [
    ["reject", "测试：原生授权保存被拒绝"],
    ["job-error", "测试：设置任务失败"],
    ["job-replaced", "设置任务状态已变化，请重新读取设置后重试。"],
    ["readback", "出口国家查询设置尚未保存，请重试。"],
  ]) {
    mode = failure;
    await toggle().check();
    await save().click();
    await card.getByRole("alert").filter({ hasText: message }).waitFor();
    assert.equal(state.settings.location_ipinfo_fallback, false);
    assert.equal(await card.getByText("已保存出口国家查询授权，可以继续安装。", { exact: true }).count(), 0);
    await waitBlocked();
    assert.equal(await install().isDisabled(), true);
    await card.getByRole("button", { name: "重新读取设置" }).click();
    await waitToggle(false);
    assert.equal(await toggle().isChecked(), false);
  }

  mode = "ok";
  await toggle().check(); await save().click();
  await card.getByText("已保存出口国家查询授权，可以继续安装。", { exact: true }).waitFor();
  const posts = submissions.length;
  await page.reload();
  await enterProxy();
  await waitToggle(true);
  assert.equal(await toggle().isChecked(), true, "reopening the wizard must use the saved choice");
  assert.equal(submissions.length, posts, "reopening must not mutate settings");

  failRead = true;
  await page.reload(); await enterProxy();
  await card.getByRole("alert").filter({ hasText: "读取授权设置失败" }).waitFor();
  await waitBlocked();
  assert.equal(await install().isDisabled(), true, "failed settings read must not silently become an opt-out default");
  failRead = false;
  await card.getByRole("button", { name: "重新读取设置" }).click();
  await waitToggle(true);
  assert.equal(await toggle().isChecked(), true);
  if (evidence) await page.screenshot({ path: `${evidence}/location-consent.png`, fullPage: true });
  assert.deepEqual(f.errors, []);
  console.log("Initialization country authorization: explicit opt-in/out, tracked persistence, failures, reload and DNS isolation passed.");
} finally {
  await f.browser.close();
}
