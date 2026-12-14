// Successful writes invalidate mounted server resources, including reads already in flight.
type Reader = { path: string; refresh: () => Promise<boolean | void> };
const readers = new Set<Reader>();
if (typeof window !== "undefined") window.addEventListener?.("storage", event => {
  if (event.key !== "foxray.topology.changed") return;
  for (const reader of readers) {
    if (["/api/state", "/api/monitoring/topology", "/api/monitoring/modules"].includes(reader.path)) void reader.refresh();
  }
});
export function registerConfigReader(path: string, refresh: () => Promise<boolean | void>) {
  const reader = { path, refresh };
  readers.add(reader);
  return () => { readers.delete(reader); };
}
export function isConfigurationWrite(path: string) {
  const route = path.split("?")[0];
  return route.startsWith("/api/") && !/(?:^|[/-])(?:preview|test|diagnostics?|targets|check|view|address|keys|export|home-monitor|login|logout|cancel)(?:[/-]|$)/.test(route) && !["/api/probe", "/api/speed", "/api/network/plan", "/api/logs/read-state"].includes(route);
}
let revision = 0;
let batchDepth = 0, needsRefresh = false;
export async function batchConfiguration(work: () => Promise<void>) {
  batchDepth++;
  try { await work(); }
  finally {
    if (--batchDepth === 0 && needsRefresh) {
      needsRefresh = false;
      await refreshConfiguration();
    }
  }
}
export async function refreshConfiguration() {
  if (batchDepth) { needsRefresh = true; return; }
  const current = ++revision;
  const jobs = [...readers].filter(({ path }) =>
    !/^\/api\/(?:tasks|diagnostics|connections|latency-history|traffic\/history|system\/history)(?:[/?]|$)/.test(path));
  const results = await Promise.allSettled(jobs.map(reader => reader.refresh()));
  if (current !== revision) return;
  const failed = results.some(result => result.status === "rejected" || result.value === false);
  window.dispatchEvent(new CustomEvent("foxray:config-sync", { detail: failed
    ? "配置变更已提交，但最新状态读取失败；请重试刷新，当前显示可能尚未同步。" : "" }));
}
const tasks = new Set<string>();
export function watchConfigurationTask(id: unknown) {
  if (typeof id === "string" && id) {
    tasks.add(id);
    if (tasks.size > 512) tasks.delete(tasks.values().next().value!);
  }
}
export function completeConfigurationTasks(rows: { id: string; status: string }[]) {
  let changed = false;
  for (const task of rows) {
    if (tasks.has(task.id) && !["queued", "running"].includes(task.status)) {
      tasks.delete(task.id);
      changed = true;
    }
  }
  if (changed) void refreshConfiguration();
}
const plans = new Map<string, string>();
export function observeConfigurationPlans(rows: { id: string; status: string }[]) {
  let changed = false;
  for (const plan of rows) {
    const previous = plans.get(plan.id);
    if (previous && previous !== plan.status && !["preview", "armed", "awaiting_confirmation"].includes(plan.status)) changed = true;
    plans.set(plan.id, plan.status);
  }
  if (plans.size > 512) for (const id of plans.keys()) if (!rows.some(row => row.id === id)) plans.delete(id);
  if (changed) void refreshConfiguration();
}
