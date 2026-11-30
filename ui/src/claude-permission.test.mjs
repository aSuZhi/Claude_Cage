import test from "node:test";
import assert from "node:assert/strict";
import { readFile, readdir } from "node:fs/promises";
import { claudePermissionModes } from "./claude-permission.mjs";

test("the five user-selectable modes and bypass warning exist in every UI catalog", async () => {
  assert.deepEqual(claudePermissionModes.map(([value]) => value), ["default","acceptEdits","plan","auto","bypassPermissions"]);
  const directory = new URL("./locales/",import.meta.url);
  for (const file of await readdir(directory)) {
    if (!file.endsWith(".json")) continue;
    const strings = JSON.parse(await readFile(new URL(file,directory),"utf8"));
    for (const key of [...claudePermissionModes.map(([,label]) => label), "跳过审批会允许工具直接执行，仅用于可信项目。"]) {
      assert.ok(strings[key]?.trim(), file + ": " + key);
    }
  }
});
