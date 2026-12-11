// FoXray v0.9.237; see check_config_sync_v0.9.237_README.md.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import ts from "typescript-ast";
const events = [];
function load(name) {
  const code = ts.transpileModule(readFileSync(new URL(`../src/${name}.ts`, import.meta.url), "utf8"),
    { compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 } }).outputText;
  const module = { exports: {} };
  new Function("module", "exports", "window", "CustomEvent", code)(module, module.exports,
    { dispatchEvent: event => events.push(event) }, class { constructor(type, options) { this.type = type; this.detail = options.detail; } });
  return module.exports;
}
const sync = load("config_sync"), { reconcileConfigDraft: merge } = load("config_draft");
for (const path of ["/api/config", "/api/settings", "/api/probe/policy", "/api/logs/retention",
  "/api/traffic/history-policy", "/api/monitoring/probe-intervals", "/api/network/confirm", "/api/warp/monitor-policy"])
  assert.equal(sync.isConfigurationWrite(path), true, path);
for (const path of ["/api/probe", "/api/speed", "/api/network/plan", "/api/rulesets/update-preview",
  "/api/diagnostics/dns", "/api/network/wireguard/test-peer-probe", "/api/updates/check", "/api/management/subscription-address"])
  assert.equal(sync.isConfigurationWrite(path), false, path);
const previous = { active: "one", dns: ["1.1.1.1"], interval: 10 };
assert.deepEqual(merge({ ...previous, active: "two", dns: ["8.8.4.4"] }, previous,
  { active: "two", dns: ["1.1.1.1"], interval: 20 }, { active: "two" }),
  { active: "two", dns: ["8.8.4.4"], interval: 20 });
assert.deepEqual(merge({ ...previous, dns: ["8.8.8.8"] }, previous,
  { ...previous, dns: ["9.9.9.9"] }, { dns: ["8.8.8.8"] }).dns, ["9.9.9.9"]);
assert.deepEqual(merge({ ...previous, dns: ["4.4.4.4"] }, previous,
  { ...previous, dns: ["9.9.9.9"] }, { dns: ["8.8.8.8"] }).dns, ["4.4.4.4"]);
let reads = 0, historyReads = 0;
const unregister = sync.registerConfigReader("/api/state", async () => { reads++; return true; });
const removeHistory = sync.registerConfigReader("/api/traffic/history?start=1", async () => { historyReads++; });
await sync.refreshConfiguration();
assert.equal(reads, 1); assert.equal(historyReads, 0); assert.equal(events.at(-1).detail, "");
const removeFailure = sync.registerConfigReader("/api/settings", async () => false);
await sync.refreshConfiguration(); assert.match(events.at(-1).detail, /最新状态读取失败/); removeFailure();
const flush = async () => { for (let i = 0; i < 8; i++) await Promise.resolve(); };
sync.watchConfigurationTask("task-one");
const beforeTask = reads;
sync.completeConfigurationTasks([{ id: "task-one", status: "running" }]);
assert.equal(reads, beforeTask);
sync.completeConfigurationTasks([{ id: "task-one", status: "success" }]); await flush();
assert.equal(reads, beforeTask + 1);
sync.completeConfigurationTasks([{ id: "task-one", status: "success" }]); await flush();
assert.equal(reads, beforeTask + 1);
sync.observeConfigurationPlans([{ id: "plan-one", status: "awaiting_confirmation" }]);
const beforePlan = reads;
sync.observeConfigurationPlans([{ id: "plan-one", status: "rolled_back" }]); await flush();
assert.equal(reads, beforePlan + 1);
sync.observeConfigurationPlans([{ id: "plan-one", status: "rolled_back" }]); await flush();
assert.equal(reads, beforePlan + 1);
let resolveOld;
const removeOld = sync.registerConfigReader("/api/config", () => new Promise(resolve => { resolveOld = resolve; }));
const older = sync.refreshConfiguration(); removeOld();
await sync.refreshConfiguration(); const newerEvent = events.at(-1);
resolveOld(false); await older; assert.equal(events.at(-1), newerEvent);
unregister(); removeHistory();
console.log("v0.9.237 configuration sync checks passed: writes, partial drafts, normalized values, task completion, rollback, stale warnings");
