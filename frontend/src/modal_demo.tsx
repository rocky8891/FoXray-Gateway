import { useState } from "react";
import { createRoot } from "react-dom/client";
import { Button, Field, Modal } from "./ui";
import "./style.css";
import "./button_system.css";
import "./feedback.css";

function Demo() {
  const [dialog, setDialog] = useState<"form" | "warning" | null>("form");
  const [theme, setTheme] = useState("dark");
  const [name, setName] = useState("");
  const [notes, setNotes] = useState("");
  const [type, setType] = useState("group");
  const [result, setResult] = useState("");
  const close = () => setDialog(null);
  const toggleTheme = () => {
    const next = theme === "dark" ? "light" : "dark";
    document.documentElement.dataset.theme = next;
    setTheme(next);
  };
  return <main style={{ maxWidth: 820, margin: "48px auto", padding: "0 16px" }}>
    <section className="panel">
      <h1>FoXray 弹窗演示</h1>
      <p className="small muted">使用模拟数据，可试用表单、警告提示和深浅主题。</p>
      <div className="actions">
        <Button onClick={() => setDialog("form")}>打开表单</Button>
        <Button onClick={() => setDialog("warning")}>打开警告确认</Button>
        <Button onClick={toggleTheme}>{theme === "dark" ? "切换浅色" : "切换深色"}</Button>
      </div>
      {result && <p role="status" className="feedback-message" data-tone="success">{result}</p>}
    </section>
    {dialog === "form" && <Modal title="创建节点与订阅备份" onClose={close}
      notice={{ content: "备份可用于恢复节点与订阅设置。此演示使用模拟数据，提交后只显示演示结果。" }}
      footer={<><Button onClick={close}>取消</Button><Button variant="primary" highlighted type="submit" form="modal-demo-form">确定</Button></>}>
      <form id="modal-demo-form" className="modal-horizontal-form" onSubmit={event => {
        event.preventDefault();
        if (!name.trim()) { event.currentTarget.querySelector("input")?.focus(); return; }
        setResult(`模拟备份已创建：${name.trim()}`);
        close();
      }}>
        <Field label="名称 *"><input required value={name} onChange={e => setName(e.target.value)} placeholder="例如：更新前备份" /></Field>
        <Field label="简介"><div><textarea rows={4} maxLength={256} value={notes} onChange={e => setNotes(e.target.value)} /><div className="small muted" style={{ textAlign: "right" }}>{notes.length}/256</div></div></Field>
        <Field label="备份范围" info="选择只备份节点，或同时备份订阅。"><select value={type} onChange={e => setType(e.target.value)}><option value="nodes">仅节点</option><option value="group">节点与订阅</option></select></Field>
      </form>
    </Modal>}
    {dialog === "warning" && <Modal title="删除节点与订阅备份" onClose={close}
      notice={{ tone: "warning", content: "删除后无法从该备份恢复。请先核对名称。" }}
      footer={<><Button onClick={close}>取消</Button><Button variant="danger" onClick={() => { setResult("模拟删除已完成"); close(); }}>确认删除</Button></>}>
      <p style={{ margin: 0 }}>确认删除「更新前备份」？</p>
    </Modal>}
  </main>;
}

createRoot(document.getElementById("root")!).render(<Demo />);
