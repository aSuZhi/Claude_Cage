let messages = {};
const catalogs = new Map();

// Catalogs are immutable same-origin build assets, loaded only when selected.
export function fetchCatalog(url) {
  const key = String(url);
  if (!catalogs.has(key)) {
    const pending = fetch(url, { mode: "same-origin", redirect: "error" }).then(response => {
      if (!response.ok) throw new Error(translate("未能加载界面语言，请重试。"));
      return response.json();
    });
    catalogs.set(key, pending);
    pending.catch(() => catalogs.delete(key));
  }
  return catalogs.get(key);
}

export function setMessages(catalog) {
  messages = catalog;
}

export function formatMessage(message, ...values) {
  return values.length ? message.replace(/\{(\d+)\}/g, (match, index) =>
    Number(index) < values.length ? String(values[index]) : match,
  ) : message;
}

export function translate(source, ...values) {
  return formatMessage(Object.hasOwn(messages, source) ? messages[source] : source, ...values);
}
