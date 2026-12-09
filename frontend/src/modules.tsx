import { SettingInfo } from "./ui";
import { ProductIcon } from "./product_icons";
import { SaveCard, SettingsSaveProvider } from "./settings_save";
import { useState } from "react";
import { Boxes, Eye, EyeOff, Monitor } from "lucide-react";
import { api, record, text, type Dict, type State, type Task } from "./api";
import { Button, Field, Panel, PageHeader, ErrorLine, useResource } from "./ui";
import type { Act } from "./nodes";

export function ModuleSettings({ state }: { state: State; act: Act }) {
  const resource = useResource<Dict>("/api/modules", 5000);
  const savedURL = state.components.komari_url || "";
  const hasQuery = !!state.components.komari_url_has_query;
  const [draftURL, setURL] = useState<string>(),
    [revealedURL, setRevealedURL] = useState(""),
    [visible, setVisible] = useState(false),
    [revealing, setRevealing] = useState(false),
    [terms, setTerms] = useState(false),
    [check, setCheck] = useState(""),
    [error, setError] = useState("");
  const url = draftURL ?? (hasQuery ? revealedURL : savedURL);
  const urlChanged = draftURL !== undefined && !!draftURL.trim() && (hasQuery || draftURL.trim() !== savedURL);
  const resetURL = () => { setURL(undefined); setVisible(false); setRevealedURL(""); setCheck(""); };
  const toggleURL = async () => {
    if (visible) { setVisible(false); setRevealedURL(""); return; }
    if (draftURL !== undefined || !hasQuery) { setVisible(true); return; }
    setRevealing(true);
    setError("");
    try {
      const result = await api<Dict>("/api/management/komari-address", {});
      setRevealedURL(text(result.url));
      setVisible(true);
    } catch (e) { setError(e instanceof Error ? e.message : "无法读取 Komari 地址"); }
    finally { setRevealing(false); }
  };
  const [desired, setDesired] = useState<Record<string, boolean>>({});
  const definitions = [
    {
      id: "xray",
      title: "Xray",
      icon: <ProductIcon product="xray" size={20} />,
    },
    {
      id: "warp",
      title: "WARP",
      icon: <ProductIcon product="warp" size={20} />,
    },
    {
      id: "wireguard",
      title: "WireGuard",
      icon: <ProductIcon product="wireguard" size={20} />,
    },
    { id: "komari", title: "Komari", icon: <Monitor size={20} /> },
  ];
  return (
    <SettingsSaveProvider expected={4} inline>
      {(footer) => (
      <Panel className="module-settings">
        <PageHeader
          title="功能模块"
          icon={<Boxes size={20} />}
          description={<ul><li><strong>启用模块：</strong>先检测已有服务，保留现有配置；缺失的组件按需安装。</li><li><strong>停用模块：</strong>隐藏该模块入口并暂停其自动任务。</li><li><strong>运行服务：</strong>模块开关不等于服务启停；已有服务和 VPN 连接保留。</li></ul>}
        />
        <ErrorLine error={error || resource.error} />
        <div className="module-settings-grid">
          {definitions.map((item) => {
            const info = record(record(resource.data?.modules)[item.id]);
            const enabled = !!state.components[item.id as "xray"];
            return (
              <article className="module-setting-card" key={item.id}>
                <h3 className="metric-heading">
                  {item.icon}
                  {item.title}
                  <small className={enabled ? "accent" : "muted"}>
                    {enabled ? "已启用" : "已停用"}
                  </small>
                  <SettingInfo
                    label="组件接管方式"
                    text={
                      <>
                        {item.id === "komari"
                          ? "仅连接独立部署的 Komari，不自动安装"
                          : info.installed
                            ? "检测到已安装服务，将保留现有文件和配置"
                            : "启用时自动检查并部署；不自动启动隧道或已有 VPN 接口"}
                      </>
                    }
                  />
                </h3>
                <label className="check module-enable">
                  <input
                    type="checkbox"
                    checked={desired[item.id] ?? enabled}
                    onChange={(e) =>
                      setDesired((v) => ({ ...v, [item.id]: e.target.checked }))
                    }
                  />
                  启用模块
                </label>
                {item.id === "komari" && (
                  <details className="module-connection-options">
                    <summary>连接地址与检测</summary>
                    <Field
                      label="Komari URL" checkboxGroup
                      titleExtra={<small className="module-current-url">当前 URL：{savedURL || "未配置"}{hasQuery ? "（已隐藏查询参数）" : ""}</small>}
                      hint="支持 temp_key 等查询参数；留空保留已保存地址，首次配置时检测 25774 端口。建议使用 HTTPS。"
                    >
                      <div className="inline-visibility-control">
                      <input aria-label="Komari URL" type={visible ? "text" : "password"} autoComplete="new-password"
                        disabled={revealing} value={url}
                        onChange={(e) => {
                          setURL(e.target.value);
                          setCheck("");
                        }}
                        placeholder={hasQuery ? "••••••••••••" : "https://监控服务器:25774/"}
                      />
                      <Button type="button" variant="ghost" size="compact" iconOnly disabled={revealing}
                        title={visible ? "隐藏 Komari URL" : "显示 Komari URL"} onClick={() => void toggleURL()}>
                        {visible ? <EyeOff size={16} /> : <Eye size={16} />}
                      </Button>
                      </div>
                    </Field>
                    <Button
                      onClick={() => {
                        setError("");
                        void api<Dict>("/api/modules/komari-check", { url: draftURL?.trim() || "" })
                          .then((r) => {
                            if (!hasQuery && !r.url_has_query && !draftURL?.trim() && !savedURL) setURL(text(r.url));
                            setCheck(
                              r.recognized
                                ? "已识别 Komari，可连接"
                                : "地址可访问，但未识别为 Komari",
                            );
                          })
                          .catch((e) => setError(String(e.message || e)));
                      }}
                    >
                      自动检测 / 验证 URL
                    </Button>
                    {check && <p className="module-connection-feedback" role="status" data-tone={check === "已识别 Komari，可连接" ? "success" : "warning"}>{check}</p>}
                  </details>
                )}
                {item.id === "warp" && (
                  <label className="check">
                    <input
                      type="checkbox"
                      checked={terms}
                      onChange={(e) => setTerms(e.target.checked)}
                    />
                    接受 Cloudflare WARP 服务条款（首次安装或注册时需要）
                  </label>
                )}
                <SaveCard
                  showActions={false}
 dirty={(desired[item.id] ?? enabled) !== enabled || (item.id === "komari" && urlChanged)}
                  title={item.title + " 功能"}
                  defaults={() => {
                    setDesired((v) => ({
                      ...v,
                      [item.id]: item.id === "xray",
                    }));
                    if (item.id === "komari") resetURL();
                    if (item.id === "warp") setTerms(false);
                  }}
                  discard={() => {
                    setDesired((v) => ({ ...v, [item.id]: enabled }));
                    if (item.id === "komari")
                      resetURL();
                    if (item.id === "warp") setTerms(false);
                  }}
                  disabled={state.read_only}
                  save={() => {
                    setError("");
                    const next = desired[item.id] ?? enabled;
                    if (
                      next === enabled &&
                      (item.id !== "komari" ||
                        !urlChanged) &&
                      (item.id !== "warp" || !terms)
                    )
                      return Promise.resolve(true);
                    return (async () => {
                      try {
                        const submitted = await api<Dict>("/api/modules", {
                          module: item.id,
                          enabled: next,
                          ...(item.id === "komari" && urlChanged ? { url: draftURL?.trim() } : {}),
                          accept_terms: terms,
                        });
                        if (!submitted.id) return !!submitted.ok;
                        for (let round = 0; round < 600; round++) {
                          const data = await api<{ tasks: Task[] }>(
                            "/api/tasks",
                          );
                          const task = data.tasks.find(
                            (t) => t.id === submitted.id,
                          );
                          if (task?.status === "success") {
                            if (item.id === "komari") resetURL();
                            void resource.refresh();
                            return true;
                          }
                          if (task?.status === "error")
                            throw new Error(task.message);
                          await new Promise((r) => setTimeout(r, 1000));
                        }
                        throw new Error("模块任务仍未完成，请查看任务日志");
                      } catch (e) {
                        setError(
                          e instanceof Error ? e.message : "模块设置失败",
                        );
                        return false;
                      }
                    })();
                  }}
                />
              </article>
            );
          })}
        </div>
        {footer}
      </Panel>
      )}
    </SettingsSaveProvider>
  );
}
