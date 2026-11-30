import React, { useEffect, useState } from "react";
import { api } from "./api";
import { useTranslation } from "./interface-language.mjs";
import { localizeBackendMessage } from "./backend-message.mjs";
import "./about-settings.css";

export function AboutSettings() {
  const tr = useTranslation();
  const [build, setBuild] = useState(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    const controller = new AbortController();
    api("/client/about", undefined, undefined, {}, { signal: controller.signal })
      .then(setBuild).catch(e => { if (!controller.signal.aborted) setError(e.message); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, []);
  return <section className="about-settings" aria-label={tr("关于 Cage")}>
    <div className="section-title"><h3>{tr("关于")}</h3><p>{tr("Cage 的版本与更新信息")}</p></div>
    <dl className="about-build">
      <div><dt>{tr("软件版本")}</dt><dd>{loading ? tr("正在读取…") : build?.version || tr("未知")}</dd></div>
      <div><dt>{tr("构建提交")}</dt><dd>{build?.commit ? <code title={build.commit}>{build.commit.slice(0, 12)}</code> : loading ? tr("正在读取…") : tr("未记录")}</dd></div>
    </dl>
    {build?.modified && <p className="footnote">{tr("此构建包含未提交的修改，提交核对仅反映已记录的提交。")}</p>}
    <p className="footnote">{tr("此构建已关闭宿主应用更新")}</p>
    {error && <p className="error-message" role="alert">{localizeBackendMessage(error, tr)}</p>}
  </section>;
}
