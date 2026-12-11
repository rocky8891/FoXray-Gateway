import { DnsIcon } from "./note_icons";
import { useId, useState } from "react";
import { ChevronDown, ChevronUp, RefreshCw } from "lucide-react";
import { api, record, errorMessage, type Dict, type Plan } from "./api";
import {
  Button,
  Field,
  Panel,
  PageHeader,
  ErrorLine,
  Modal,
  useResource,
} from "./ui";
import type { Act } from "./nodes";
export function DNSPage({
  act,
  initialScope = "host",
  readOnly = false,
  warpEnabled = true,
  onApplied,
  collapsible = false,
  fixedScope = false,
}: {
  act: Act;
  initialScope?: string;
  readOnly?: boolean;
  warpEnabled?: boolean;
  onApplied?: () => void;
  collapsible?: boolean;
  fixedScope?: boolean;
}) {
  const [expanded, setExpanded] = useState(!collapsible);
  const contentId = useId();
  const [automatic, setAutomatic] = useState(false);
  const [scope, setScope] = useState(initialScope),
    [iface, setIface] = useState(""),
    [servers, setServers] = useState(""),
    [plan, setPlan] = useState<Plan | null>(null),
    [error, setError] = useState(""),
    [ack, setAck] = useState(false);
  const r = useResource<Dict>(
    "/api/network/dns?scope=" +
      scope +
      "&interface=" +
      encodeURIComponent(iface),
    15000,
  );
  const profile = record(r.data?.profile);
  const effective =
    ((scope === "host" && iface
      ? profile.runtime_servers || r.data?.servers
      : r.data?.servers) as string[]) || [];
  return (
    <Panel className={"dns-panel dns-resolver-panel" + (!expanded ? " panel-action-bar" : "")}>
      <PageHeader
        title={scope === "warp" ? "WARP 专用 DNS" : "系统 DNS"}
        icon={<DnsIcon size={20} />}
        description={
          <>
            {
              "查看系统与WARP隔离解析配置，预览后应用，120秒内确认；不启停网络连接。"
            }
            <p>
              {String(r.data?.note || "WARP仅更改独立解析文件，不改主机DNS。")}
            </p>
          </>
        }
        actions={
          <>{expanded && <Button onClick={() => void r.refresh()}>
            <RefreshCw size={14} />
            刷新
          </Button>}{collapsible && <Button ariaExpanded={expanded} ariaControls={contentId} onClick={() => setExpanded(v => !v)}>{expanded ? <ChevronUp size={16} /> : <ChevronDown size={16} />}{expanded ? "收起" : "展开"}</Button>}</>
        }
      />
      <div id={contentId} className="dns-resolver-content" hidden={!expanded}>
      <ErrorLine error={error || r.error || String(r.data?.error || "")} />
      <div className="form-grid">
        {!fixedScope && <Field label="DNS 范围">
          <select
            value={scope}
            onChange={(e) => {
              setScope(e.target.value);
              setServers("");
              setError("");
            }}
          >
            <option value="host">宿主机系统解析器</option>
            {warpEnabled && <option value="warp">WARP 隔离解析器</option>}
          </select>
        </Field>}
        {scope === "host" && (
          <Field label="接口">
            <select
              value={iface}
              onChange={(e) => {
                setIface(e.target.value);
                setServers("");
              }}
            >
              <option value="">选择要管理的接口</option>
              {((r.data?.interfaces as string[]) || []).map((name) => (
                <option key={name}>{name}</option>
              ))}
            </select>
          </Field>
        )}
        {scope === "host" && <Field label="DNS 分配方式"><select aria-label="DNS 分配方式" value={automatic?"auto":"manual"} onChange={e=>setAutomatic(e.target.value==="auto")}><option value="manual">手动指定</option><option value="auto">自动获取（DHCP / RA）</option></select></Field>}
      </div>
      <div className="dns-server-grid">
        <Field label="当前生效 DNS">
          <textarea rows={3} aria-label="当前生效 DNS" readOnly value={effective.join("\n")} />
        </Field>
        <Field label="新 DNS 服务器" info="每行一个 IP，1～6 个。系统 DNS 建议保留本地 dnsmasq 入口；WARP 设置仅修改隔离解析器。">
          <textarea
            rows={3}
            aria-label="新 DNS 服务器"
            disabled={readOnly || scope === "host" && automatic}
            value={servers}
            onChange={(e) => setServers(e.target.value)}
            placeholder="1.1.1.1&#10;223.5.5.5"
          />
        </Field>
      </div>

      <div className="dns-resolver-actions"><label className="check">
        <input
          type="checkbox"
          checked={ack}
          onChange={(e) => setAck(e.target.checked)}
        />
        我已确认DNS变更范围；未确认变更自动回退。
      </label>
      <div className="actions">
        <Button
          disabled={readOnly || !ack || !r.data?.editable}
          onClick={async () => {
            try {
              setPlan(
                await api<Plan>("/api/network/plan", {
                  kind: "dns",
                  operation: "replace",
                  allow_protected: ack,
                  item: {
                    scope,
                    auto: scope === "host" && automatic,
                    interface: iface,
                    servers: servers.split(/[\s,]+/).filter(Boolean),
                  },
                }),
              );
              setError("");
            } catch (e) {
              setError(errorMessage(e));
            }
          }}
        >
          生成变更预览
        </Button>
      </div></div>
      </div>
      {plan && (
        <Modal title="DNS变更预览" onClose={() => setPlan(null)} wide>
          <h3>{plan.summary}</h3>
          {plan.warnings.map((v, i) => (
            <p className="hint" key={i}>
              {v}
            </p>
          ))}
          <pre className="command-preview">{plan.preview.join("\n")}</pre>
          <Button
            onClick={async () => {
              if (await act("/api/network/apply", { id: plan.id })) {
                setPlan(null);
                void r.refresh();
                onApplied?.();
              }
            }}
          >
            应用并等待网络确认
          </Button>
        </Modal>
      )}
    </Panel>
  );
}
