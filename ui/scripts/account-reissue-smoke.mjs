// Exercise the compiled entries and their local catalogs with a disposable
// account view. The HTTP authorization and rotation tests run in Go.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createServer } from "node:http";
import { extname } from "node:path";
import { createWorkbench } from "./workbench-fixture.mjs";

const root = new URL("../../internal/workbench/web/", import.meta.url);
const { files } = JSON.parse(await readFile(new URL("build-integrity.json", root)));
const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".json": "application/json", ".png": "image/png" };
const server = createServer(async (req, res) => {
  const path = new URL(req.url, "http://localhost").pathname.slice(1);
  const file = path || (req.headers["user-agent"]?.endsWith(" CageMobile/1 CageLocale/ru") ? "mobile.html" : "index.html");
  if (!Object.hasOwn(files, file)) { res.writeHead(404).end(); return; }
  try {
    const data = await readFile(new URL(file, root));
    res.writeHead(200, { "Content-Type": types[extname(file)] || "application/octet-stream" }).end(data);
  } catch { res.writeHead(500).end(); }
});
await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
const origin = `http://127.0.0.1:${server.address().port}`;
const outside = [];
const localOnly = async route => {
  if (new URL(route.request().url()).origin === origin) return route.fallback();
  outside.push(route.request().url()); return route.abort();
};
let browser;
try {
  const fixture = await createWorkbench({
    url: origin, waitForReady: false,
    launchOptions: { args: ["--disable-background-networking", "--disable-component-update", "--no-first-run"] },
    beforeNavigate: async (page, state) => {
      browser = page.context().browser();
      await page.route("**/*", localOnly);
      state.account.recovery_reissue_required = true;
      delete state.account.recovery_confirm;
    },
  });
  const { page, state, errors } = fixture;
  const menu = page.getByRole("button", { name: /^账户菜单，/ });
  await menu.getByText("重新生成恢复密钥", { exact: true }).waitFor();
  await menu.click();
  await page.getByRole("menuitem", { name: "设置", exact: true }).click();
  const reminder = page.getByRole("region", { name: "账户恢复" }).getByRole("status");
  await reminder.waitFor();
  assert.match(await reminder.innerText(), /旧恢复密钥已失效/);
  // Bind the existing save checkbox to the delivered generation. A failed
  // confirmation must keep the only on-screen copy available for a retry.
  const generation = "42".repeat(32);
  const fixtureCode = Array(8).fill("0000ABCD").join("-");
  let issueCount = 0;
  let includeGeneration = false;
  await page.route("**/api/account/recovery-generate", route => {
    issueCount++;
    state.account.recovery_delivery_pending = true;
    return route.fulfill({ json: { ...state.account, recovery_key: fixtureCode, ...(includeGeneration ? { recovery_generation: generation } : {}) } });
  });
  let confirms = 0;
  await page.route("**/api/account/recovery-confirm", route => {
    assert.deepEqual(route.request().postDataJSON(), { recovery_generation: generation });
    if (++confirms === 1) return route.fulfill({ status: 409, body: "Please retry" });
    Object.assign(state.account, { recovery_ready: true, recovery_reissue_required: false, recovery_delivery_pending: false });
    return route.fulfill({ json: state.account });
  });
  const generate = async () => {
    await page.getByLabel("生成密钥前验证账户密码").fill("fixture-password");
    await page.getByRole("button", { name: "生成恢复密钥", exact: true }).click();
  };
  // A legacy /account response is enough to block issuance before any mutation.
  await generate();
  await page.getByText(/停止旧版后台服务/).waitFor();
  assert.equal(issueCount, 0);
  state.account.recovery_confirm = true;
  const nextStatus = page.waitForResponse(r => new URL(r.url()).pathname === "/api/account");
  await nextStatus;
  await generate();
  const screen = page.getByRole("region", {name: "保存恢复密钥"});
  await screen.getByRole("alert").filter({hasText:/停止旧版后台服务/}).waitFor();
  assert.equal(await screen.getByRole("button",{name:"继续使用 Cage"}).isDisabled(),true);
  assert.equal(confirms,0);
  assert.equal(issueCount,1);
  includeGeneration = true;
  await page.reload();
  await menu.click();
  await page.getByRole("menuitem", {name:"设置",exact:true}).click();
  await page.getByLabel("生成密钥前验证账户密码").fill("fixture-password");
  await page.getByRole("button", { name: "生成恢复密钥", exact: true }).click();
  const proceed = page.getByRole("button", { name: "继续使用 Cage" });
  assert.equal(await proceed.isDisabled(), true);
  assert.equal(confirms, 0);
  await page.getByRole("checkbox", { name: "我已安全保存完整恢复密钥" }).check();
  await proceed.click();
  await page.getByRole("region", {name: "保存恢复密钥"}).getByRole("status").waitFor();
  assert.equal(confirms, 1);
  assert.equal(await page.getByLabel("恢复密钥", { exact: true }).inputValue(), fixtureCode);
  await proceed.click();
  await proceed.waitFor({state: "detached"});
  assert.equal(confirms, 2);
  assert.equal(state.account.recovery_reissue_required, false);
  state.account.recovery_reissue_required = true;
  state.account.recovery_ready = false;

  state.account.unlocked = false;
  await page.reload();
  await page.getByRole("region", { name: "解锁 Cage" }).getByText(/旧恢复密钥已失效/).waitFor();

  await page.route("**/api/client/language", route => route.fulfill({ json: { language: "fr", active: "fr" } }));
  await page.reload();
  await page.waitForFunction(() => document.documentElement.lang === "fr");
  await page.getByText(/ancienne clé de récupération a expiré/).waitFor();

  const phone = await browser.newContext({ userAgent: "Mozilla/5.0 CageMobile/1 CageLocale/ru" });
  await phone.route("**/*", localOnly);
  await phone.route("**/api/**", route => route.fulfill({ json: { projects: [], sessions: [] } }));
  const mobile = await phone.newPage();
  mobile.on("pageerror", error => errors.push(error.message));
  await mobile.goto(origin);
  await mobile.waitForFunction(() => document.documentElement.lang === "ru" && document.querySelector("#root")?.childElementCount > 0);
  assert.deepEqual(errors, []);
  assert.deepEqual(outside, []);
  console.log("Passed legacy pre-issuance refusal, missing-generation handling, confirmed-generation retry, French catalog and Russian mobile entry. External page requests: 0.");
} finally {
  await browser?.close();
  server.closeAllConnections();
  await new Promise(resolve => server.close(resolve));
}
