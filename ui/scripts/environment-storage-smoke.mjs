import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";

const platform = process.env.CAGE_STORAGE_PLATFORM || "windows";
const { browser, page, state, errors } = await createWorkbench({
  viewport: { width: Number(process.env.CAGE_STORAGE_WIDTH || 1280), height: 850 },
  clientContext: { mode: "local", connection_id: "local", client_platform: platform, server_platform: platform, connection: { state: "disconnected" } },
  beforeNavigate: async (page, state) => {
    state.status.local_vm_storage = true;
    await page.route("**/api/host-tools", route => route.fulfill({ json: { plugins: [], catalog: [] } }));
  },
  waitForReady: false,
});
try {
  const windows = platform === "windows";
  let location = { directory: windows ? "C:\\Users\\demo\\.claude-cage\\state" : "/home/demo/.claude-cage/state", has_environment: false };
  const writes = [];
  const deletions = [];
  const destination = windows ? "D:\\开发工具\\Cage 环境" : "/Volumes/开发工具/Cage 环境";
  const occupied = windows ? "E:\\occupied" : "/mnt/occupied";
  const migrated = windows ? "E:\\Cage 环境" : "/mnt/Cage 环境";
  await page.route("**/api/environment/storage", (route) => {
    if (route.request().method() === "GET") return route.fulfill({ json: location });
    const input = route.request().postDataJSON();
    writes.push(input);
    const rejected = input.directory.endsWith("occupied");
    const job = { kind: "storage", id: String(writes.length), running: !rejected && input.migrate, error: rejected ? "目录必须为空" : "", message: "正在复制并校验虚拟磁盘，请保持 Cage 开启。" };
    state.status.job = job;
    if (!rejected && !job.running) location = { ...location, directory: input.directory, backup: location.has_environment ? location.directory : "" };
    return route.fulfill({ json: job });
  });
  const openStorageSettings = async () => {
    await page.getByRole("button", { name: /^账户菜单，/ }).click();
    await page.getByRole("menuitem", { name: "设置", exact: true }).click();
    await page.getByRole("button", { name: "环境与恢复", exact: true }).click();
  };
  await openStorageSettings();
  const panel = page.getByRole("region", { name: "本机环境存储" });
  const picker = panel.getByRole("button", { name: "选择文件夹" });
  const target = panel.getByLabel("新存储位置");
  state.chosenFolder = "";
  await picker.click();
  assert.equal(await target.inputValue(), "");
  state.chosenFolder = destination;
  await picker.click();
  await page.waitForFunction((path) => [...document.querySelectorAll("input")].some((input) => input.value === path), destination);
  await panel.getByRole("button", { name: "使用此位置" }).click();
  await panel.getByText(destination, { exact: true }).waitFor();
  assert.equal(writes[0].migrate, false);
  location.has_environment = true;
  await page.reload();
  await openStorageSettings();
  await panel.getByText(destination, { exact: true }).waitFor();
  await target.fill(occupied);
  await panel.getByRole("button", { name: "迁移到此位置" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "取消" }).click();
  assert.equal(writes.length, 1);
  await panel.getByRole("button", { name: "迁移到此位置" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "迁移环境" }).click();
  await panel.getByText("目录必须为空", { exact: true }).waitFor();
  await target.fill(migrated);
  await panel.getByRole("button", { name: "迁移到此位置" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "迁移环境" }).click();
  const progress = panel.getByRole("status");
  await progress.waitFor();
  const actions = panel.locator(".storage-actions");
  await actions.scrollIntoViewIfNeeded();
  const geometry = await panel.evaluate((element) => {
    const buttons = element.querySelector(".storage-actions").getBoundingClientRect();
    const status = element.querySelector('[role="status"]').getBoundingClientRect();
    return { buttonsBottom: buttons.bottom, statusTop: status.top };
  });
  if (process.env.CAGE_STORAGE_SCREENSHOT) {
    await panel.getByRole("heading", { name: "本机环境存储" }).scrollIntoViewIfNeeded();
    await page.screenshot({ path: process.env.CAGE_STORAGE_SCREENSHOT });
  }
  assert.ok(geometry.statusTop >= geometry.buttonsBottom + 8, `Migration status overlaps actions: ${JSON.stringify(geometry)}`);
  for (const button of await actions.getByRole("button").all()) {
    assert.equal(await button.isDisabled(), true);
    assert.equal(await button.evaluate((element) => getComputedStyle(element).opacity), "1");
  }
  assert.equal(await target.isDisabled(), true);
  assert.equal(writes.length, 3);
  const key = (n) => String(n).repeat(64);
  location = { ...location, directory: writes.at(-1).directory, backup: location.directory,
    backup_copies: [{ key: key(1), directory: location.directory, state: "present", can_delete: true }] };
  state.status.job = { ...state.status.job, running: false };
  await panel.getByText(migrated, { exact: true }).waitFor();
  await page.waitForFunction(() => !document.querySelector('.environment-storage input').disabled);
  assert.equal(await progress.count(), 0);
  assert.equal(writes.at(-1).migrate, true);
  assert.equal(writes.at(-1).previous, destination);
  assert.equal(await panel.locator("code").textContent(), destination);
  await page.route("**/api/environment/storage/delete-backups", (route) => {
    const action = route.request().postDataJSON();
    deletions.push(action);
    location = { ...location, backup: "", backup_manual: false, backup_unregister: false,
      backup_copies: location.backup_copies.filter(copy => copy.key !== action.key) };
    state.status.job = { kind: "storage", id: "cleanup-" + deletions.length, running: false };
    return route.fulfill({ json: state.status.job });
  });
  const removeBackup = panel.getByRole("button", { name: "删除存储备份", exact: true });
  await removeBackup.click();
  const confirm = page.getByRole("dialog", { name: "删除存储备份？" });
  assert.ok((await confirm.innerText()).includes(destination));
  await confirm.getByRole("button", { name: "取消" }).click();
  assert.equal(deletions.length, 0);
  await removeBackup.click();
  await page.getByRole("dialog", { name: "删除存储备份？" }).getByRole("button", { name: "确认删除" }).click();
  await removeBackup.waitFor({ state: "hidden" });
  assert.deepEqual(deletions, [{ backup: destination, key: key(1) }]);
  location = { ...location, backup: destination, backup_manual: true,
    backup_copies: [{ key: key(2), directory: destination, manual: true, state: "present" }] };
  await page.reload();
  await openStorageSettings();
  await panel.getByText("旧备份未登记目录身份，请核对路径后手动清理。").waitFor();
  assert.equal(await removeBackup.count(), 0);
  location.backup_copies[0] = { ...location.backup_copies[0], state: "missing", can_unregister: true };
  await page.reload();
  await openStorageSettings();
  const unregister = panel.getByRole("button", { name: "注销备份记录", exact: true });
  await unregister.click();
  const prompt = page.getByRole("dialog", { name: "注销备份记录" });
  assert.ok((await prompt.innerText()).includes(destination));
  await prompt.getByRole("button", { name: "取消" }).click();
  assert.equal(deletions.length, 1);
  await unregister.click();
  await prompt.getByRole("button", { name: "确认移除" }).click();
  await unregister.waitFor({ state: "hidden" });
  assert.deepEqual(deletions[1], { backup: destination, key: key(2), missing_only: true });
  const existing = destination + "-copy";
  const offline = destination + "-offline";
  location.backup_copies = [
    { directory: existing, key: key(3), detached: true, state: "present", can_delete: true },
    { directory: existing, key: key(4), detached: true, state: "unavailable", diagnostic: "请连接原磁盘" },
    { directory: offline, key: key(5), detached: true, state: "missing", diagnostic: "备份仍存在，已在同一父目录改名为 moved-copy" },
  ];
  await page.reload();
  await openStorageSettings();
  await panel.getByText(`${existing} [${key(3).slice(0, 12)}]`, { exact: true }).waitFor();
  await panel.getByText(`${existing} [${key(4).slice(0, 12)}]`, { exact: true }).waitFor();
  await panel.getByText("未找到目录", { exact: false }).first().waitFor();
  assert.equal(await removeBackup.count(), 1);
  assert.equal(await unregister.count(), 0);
  await removeBackup.click();
  assert.ok((await confirm.innerText()).includes(`${existing} [${key(3).slice(0, 12)}]`));
  await confirm.getByRole("button", { name: "确认删除", exact: true }).click();
  await panel.getByText(existing, { exact: true }).waitFor();
  assert.equal(await removeBackup.count(), 0);
  const secondCopy = location.backup_copies.find(copy => copy.key === key(4));
  assert.ok(secondCopy, "deleting the first disk removed the second registration");
  Object.assign(secondCopy, { state: "missing", can_unregister: true, diagnostic: "" });
  await page.reload();
  await openStorageSettings();
  await unregister.click();
  assert.ok((await prompt.innerText()).includes(existing));
  await prompt.getByRole("button", { name: "确认移除", exact: true }).click();
  await panel.getByText(existing, { exact: true }).waitFor({ state: "hidden" });
  await panel.getByText(offline, { exact: true }).waitFor();
  await panel.getByText(/已在同一父目录改名为 moved-copy/).waitFor();
  assert.equal(await removeBackup.count(), 0);
  assert.equal(await unregister.count(), 0);
  assert.deepEqual(deletions.slice(2), [
    { backup: existing, key: key(3) }, { backup: existing, key: key(4), missing_only: true },
  ]);
  location = { directory: migrated, backup: destination, backup_unregister: true };
  await page.reload();
  await openStorageSettings();
  await panel.getByText(destination, { exact: true }).waitFor();
  assert.equal(await removeBackup.count(), 0);
  assert.equal(await unregister.count(), 0);
  assert.deepEqual(errors, []);
  console.log(`Storage migration, confirmed deletion, explicit unregistration and independent detached copies passed (${platform}, ${process.env.CAGE_TEST_BROWSER || "chromium"}, ${page.viewportSize().width}px)`);
} catch (error) {
  console.error(errors, state.requests.filter(request => request.path === "/diagnostics/events").map(request => request.body?.message));
  throw error;
} finally { await browser.close(); }
