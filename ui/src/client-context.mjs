let current = Object.freeze({ mode: "none", connection_id: "" });

export function setClientContext(value) {
  current = Object.freeze({ ...value });
}

export const getClientContext = () => current;
export const isRemoteClient = () => current.mode === "remote";

export function recoveryUpgradeMessage(context = current) {
  return context.mode === "remote"
    ? "远程服务不支持恢复密钥保存确认。请升级远程主机上的 Cage 服务后重新连接。"
    : "当前后台不支持恢复密钥保存确认。请停止旧版后台服务并重新打开新版 Cage 应用。";
}

export function supportsRecoveryConfirmation(account, context = current) {
  const manifest = context.connection?.manifest;
  return (manifest == null || manifest.capabilities?.recovery_confirm === true)
    && (account == null ? manifest?.capabilities?.recovery_confirm === true : account.recovery_confirm === true);
}

export const validRecoveryGeneration = (value) =>
  typeof value === "string" && value.length === 64 && !/[^0-9a-f]/.test(value);

export function assertConnection(connectionID) {
  if (current.connection_id !== connectionID) {
    const error = new Error("工作环境已切换，请在当前环境重新操作。");
    error.code = "connection_changed";
    throw error;
  }
}

export function connectionHeaders(path, context = current) {
  if (path === "/session" || (path.startsWith("/client/") && !isClientSessionPath(path))) return {};
  return { "X-Cage-Connection": context.connection_id || "disconnected" };
}

export const isProjectSharesPath = (path) => path === "/client/project-shares" || path.startsWith("/client/project-shares/");
export const isClientSessionPath = (path) =>
  isProjectSharesPath(path) || path === "/client/plugins/sync" || path === "/client/plugins/bridge";

export function runtimeURL(path, context = current) {
  const url = new URL("/api" + path, globalThis.location?.origin || "http://localhost");
  url.searchParams.set("connection", context.connection_id || "disconnected");
  return url.pathname + url.search;
}

export function runtimeSocketURL(path, context = current) {
  return `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}${runtimeURL(path, context)}`;
}

export function clientStorageKey(key, context = current) {
  return context.mode === "remote"
    ? `${key}:remote:${context.instance_id || context.host_id || "disconnected"}`
    : key;
}

export function clientKeyboard(serverKeyboard, context = current) {
  if (context.mode !== "remote") return serverKeyboard;
  try {
    const saved = localStorage.getItem(clientStorageKey("cage-keyboard", context));
    if (["mac", "native"].includes(saved)) return saved;
  } catch { /* The client platform remains a usable default without storage. */ }
  return context.client_platform === "darwin" ? "mac" : "native";
}

export function saveClientKeyboard(value) {
  if (!["mac", "native"].includes(value)) throw new Error("键盘习惯无效");
  localStorage.setItem(clientStorageKey("cage-keyboard"), value);
  window.dispatchEvent(new Event("cage-client-preferences"));
}
