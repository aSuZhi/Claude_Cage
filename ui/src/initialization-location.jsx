import React, { useEffect, useRef, useState } from "react";
import { LoaderCircle, ShieldCheck } from "lucide-react";
import { api } from "./api";
import { SafetyMessage } from "./safety-message";
import { useTranslation } from "./interface-language.mjs";
import "./initialization-location.css";

const setupApi = (path, body, method, headers = {}, options) =>
  api(path, body, method, { "X-Cage-Initiator": "setup", ...headers }, options);

export function InitializationLocation({ busy = false, onDirty, onBusy, onSaved, focusNonce = 0, apiClient = setupApi }) {
  const tr = useTranslation();
  const [saved, setSaved] = useState(null);
  const [draft, setDraft] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [attempt, retry] = useState(0);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const alive = useRef(true);
  const container = useRef(null);
  const dirty = saved !== null && draft !== saved;

  useEffect(() => {
    onDirty?.(dirty);
    return () => onDirty?.(false);
  }, [dirty, onDirty]);
  useEffect(() => {
    onBusy?.(loading || saving || saved === null);
    return () => onBusy?.(false);
  }, [loading, saving, saved, onBusy]);
  useEffect(() => {
    if (focusNonce > 0) container.current?.scrollIntoView?.({ behavior: "smooth", block: "nearest" });
  }, [focusNonce]);
  useEffect(() => {
    alive.current = true;
    return () => { alive.current = false; };
  }, []);
  useEffect(() => {
    let active = true;
    setLoading(true); setError("");
    apiClient("/settings").then(settings => {
      if (!active || !alive.current) return;
      const enabled = Boolean(settings.location_ipinfo_fallback);
      setSaved(enabled); setDraft(enabled);
    }).catch(error => { if (active && alive.current) setError(error.message); })
      .finally(() => { if (active && alive.current) setLoading(false); });
    return () => { active = false; };
  }, [apiClient, attempt]);

  async function save() {
    if (busy || loading || saving || !dirty) return;
    const enabled = draft;
    setSaving(true); setError(""); setNotice("");
    try {
      // Send only this protected preference; unrelated settings may have changed.
      const accepted = await apiClient("/settings", { location_ipinfo_fallback: enabled });
      if (!accepted?.id) throw new Error(tr("设置请求未返回任务编号，请核对状态后重试。"));
      while (alive.current) {
        const status = await apiClient("/status");
        if (!alive.current) return;
        const job = status.job;
        if (job?.id !== accepted.id || job.kind !== "settings") throw new Error(tr("设置任务状态已变化，请重新读取设置后重试。"));
        if (job.error || job.canceled) throw new Error(job.error || tr("操作已取消，请核对状态后重试。"));
        if (!job.running) break;
        await new Promise(resolve => setTimeout(resolve, 300));
      }
      if (!alive.current) return;
      const settings = await apiClient("/settings");
      if (!alive.current) return;
      const persisted = Boolean(settings.location_ipinfo_fallback);
      setSaved(persisted);
      if (persisted !== enabled) throw new Error(tr("出口国家查询设置尚未保存，请重试。"));
      setDraft(persisted);
      setNotice(tr(persisted ? "已保存出口国家查询授权，可以继续安装。" : "已关闭出口国家查询；缺少国家证据时外网保持关闭。"));
      onSaved?.(settings);
    } catch (error) {
      if (alive.current) setError(error.message);
    } finally {
      if (alive.current) setSaving(false);
    }
  }

  return <section ref={container} className="initialization-location" aria-labelledby="initialization-location-title">
    <h2 id="initialization-location-title"><ShieldCheck size={17} />{tr("出口国家查询")}</h2>
    <p className="field-help">{tr("默认仅在本机检查大陆网段。开启后允许经所选代理向 ipinfo.io 查询出口国家；缺少国家证据时外网保持关闭。")}</p>
    <label className="initialization-location-switch">
      <span>{tr("允许通过 ipinfo.io 查询出口国家")}</span>
      <input role="switch" type="checkbox" checked={draft} disabled={busy || loading || saving || saved === null}
        onChange={event => {
          const enabled = event.target.checked;
          setDraft(enabled); onDirty?.(saved !== null && enabled !== saved);
          setError(""); setNotice("");
        }} />
    </label>
    <p className="field-help">{tr("仅发送测得的代理出口 IP，用于核验国家和建议时区。请保存你的选择后继续安装。")}</p>
    {loading && <p role="status">{tr("正在读取设置…")}</p>}
    {(dirty || saving) && <button type="button" className="primary" disabled={busy || loading || saving || !dirty} onClick={save}>
      {saving && <LoaderCircle size={14} className="spin" />}{tr(saving ? "正在保存设置…" : "保存设置")}
    </button>}
    {notice && <p className="initialization-dns-notice" role="status">{notice}</p>}
    {error && <div role="alert"><SafetyMessage message={error} /></div>}
    {error && !saving && <button type="button" disabled={busy || loading} onClick={() => retry(value => value + 1)}>{tr("重新读取设置")}</button>}
  </section>;
}
