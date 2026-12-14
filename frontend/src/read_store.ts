export type LogReadScope = "operations" | "probes" | "switches" | "diagnostics-firewall" | "diagnostics-path" | "diagnostics-dns";
const cutoffKey = "foxray.logs.read-through.v1";
let cutoffs: Partial<Record<LogReadScope, number>> = {};
const scopes: LogReadScope[] = ["operations", "probes", "switches", "diagnostics-firewall", "diagnostics-path", "diagnostics-dns"];

function mergeReadCutoffs(groups: Partial<Record<LogReadScope, number>>) {
  for (const scope of scopes) {
    const value = groups[scope];
    if (typeof value === "number" && Number.isFinite(value) && value > (cutoffs[scope] || 0)) cutoffs[scope] = value;
  }
}

export function acceptReadCutoffs(groups: Partial<Record<LogReadScope, number>>) {
  mergeReadCutoffs(groups);
  window.dispatchEvent(new Event(readEventName));
}

export function loadReadCutoffs() {
  try {
    const saved = JSON.parse(localStorage.getItem(cutoffKey) || "{}");
    if (saved && typeof saved === "object") mergeReadCutoffs(saved);
  } catch { /* Keep the in-memory state when storage is unavailable. */ }
  return { ...cutoffs };
}

export function markLogsRead(groups: Partial<Record<LogReadScope, number>>, keys: string[]) {
  const next = loadReadCutoffs();
  for (const [key, value] of Object.entries(groups)) {
    const scope = key as LogReadScope;
    if (Number.isFinite(value) && value > (next[scope] || 0)) next[scope] = value;
  }
  cutoffs = next;
  try { localStorage.setItem(cutoffKey, JSON.stringify(next)); } catch { /* Session-only fallback. */ }
  markResultsRead(keys);
}

const storageKey = "foxray.results.read.v1";
export const readEventName = "foxray:results-read";
let memory = new Set<string>();

export function loadReadState() {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) || "[]");
    if (Array.isArray(saved)) memory = new Set(saved.filter(v => typeof v === "string"));
  } catch { /* Keep the in-memory state when storage is unavailable. */ }
  return new Set(memory);
}

export function markResultsRead(keys: string[]) {
  if (!keys.length) return;
  const next = loadReadState();
  keys.forEach(key => next.add(key));
  memory = new Set([...next].slice(-10000));
  try { localStorage.setItem(storageKey, JSON.stringify([...memory])); } catch { /* Session-only fallback. */ }
  window.dispatchEvent(new Event(readEventName));
}
