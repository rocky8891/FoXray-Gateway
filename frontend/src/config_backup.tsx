import { useRef, useState } from "react";
import { Download } from "lucide-react";
import { BackupIcon as ConfigBackupIcon } from "./proxy_settings_icons";
import { Button, ErrorLine, Field, PageHeader, Panel, SettingInfo, useResource } from "./ui";

export function ConfigBackupSettings() {
  const status = useResource<{ ready: boolean }>("/api/config-backup", 15000);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [encrypted, setEncrypted] = useState(true);
  const [directory, setDirectory] = useState("");
  const [savedPath, setSavedPath] = useState("");
  const password = useRef<HTMLInputElement>(null);
  async function download() {
    if (busy || !status.data?.ready) return;
    const value = encrypted ? password.current?.value ?? "" : "";
    if (encrypted && !value) { setError("请输入备份密码"); return; }
    setBusy(true);
    setError("");
    setSavedPath("");
    try {
      const response = await fetch("/api/config-backup/export", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ password: value, directory: directory.trim() }),
      });
      if (!response.ok) {
        const failure = await response.json().catch(() => ({}));
        throw new Error(failure.error || "无法导出配置备份");
      }
      if (directory.trim()) {
        const result = await response.json();
        setSavedPath(String(result.path || ""));
        return;
      }
      const name = response.headers.get("Content-Disposition")?.match(/filename="(foxray-config-[\d.-]+\.(?:foxbackup|zip))"/)?.[1] ?? (encrypted ? "foxray-config.foxbackup" : "foxray-config.zip");
      const url = URL.createObjectURL(await response.blob());
      const link = document.createElement("a");
      link.href = url;
      link.download = name;
      document.body.append(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 60_000);
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "无法导出配置备份");
    } finally {
      if (password.current) password.current.value = "";
      setBusy(false);
    }
  }
  return (
    <Panel className="presentation-settings config-backup-settings">
      <PageHeader title="配置备份" icon={<ConfigBackupIcon />} />
      <div className="settings-section">
        <p className="config-backup-export-description">导出 FoXray 管理服务配置、Xray 配置（含节点和订阅）、WireGuard 隧道配置，以及 WARP、网络连接、防火墙和 Komari 配置。</p>
        {status.data?.ready ? (
          <>
            <div className="monitor-item-option">
              <label className="check"><input type="checkbox" checked={encrypted} disabled={busy} onChange={event => setEncrypted(event.target.checked)} />使用密码加密</label>
              <SettingInfo label="使用密码加密" text="勾选后导出加密备份；取消勾选后导出 ZIP，其中的服务配置和密钥可直接读取。" />
            </div>
            {encrypted && <Field label="备份密码"><input ref={password} type="password" autoComplete="new-password" maxLength={256} disabled={busy} onKeyDown={event => { if (event.key === "Enter") void download(); }} /></Field>}
            <Field label="服务器目录（可选）" hint="填写已存在的绝对路径。留空时由浏览器下载。"><input value={directory} onChange={event => setDirectory(event.target.value)} placeholder="例如 /var/backups/foxray" disabled={busy} /></Field>
            {location.protocol !== "https:" && <p className="hint">当前使用 HTTP，备份及加密密码会经过未加密连接。请在可信网络中操作。</p>}
            {savedPath && <p role="status" className="feedback-message" data-tone="success">已保存到 <code>{savedPath}</code>。请从该目录通过 SSH/SFTP 安全下载。</p>}
          </>
        ) : status.data && <p className="muted">当前实例无法导出备份。</p>}
        <ErrorLine error={error || status.error} />
      </div>
      <div className="save-card-footer">
        <Button variant="primary" disabled={busy || !status.data?.ready} onClick={() => void download()}>
          <Download size={16} />{busy ? "正在生成备份…" : "导出备份"}
        </Button>
      </div>
    </Panel>
  );
}
