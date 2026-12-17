import { useId, useLayoutEffect, useState, useSyncExternalStore } from "react";

export type Draft = { title: string; separate: boolean; node?: HTMLElement | null };
const drafts = new Map<string, Draft>();
const listeners = new Set<() => void>();
let snapshot: Draft[] = [];
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
};
const update = () => {
  snapshot = [...drafts.values()];
  listeners.forEach(listener => listener());
};
export function useDrafts() {
  return useSyncExternalStore(subscribe, () => snapshot);
}
// Keep labels and anchors only. Draft values stay in their owning components.
export function useDraftGuard(title: string, dirty: boolean, separate = false, ref?: {current: HTMLElement | null}) {
  const id = useId();
  useLayoutEffect(() => {
    if (!dirty) return;
    drafts.set(id, {title, separate, node: ref?.current});
    update();
    return () => { drafts.delete(id); update(); };
  }, [id, title, dirty, separate, ref]);
}
type LeavePrompt = { message: string; finish: (leave: boolean) => void };
let askLeave: ((message: string) => Promise<boolean>) | undefined;

// Navigation and history share one prompt. Never discard drafts on unmount.
export function useLeavePrompt() {
  const [prompt, setPrompt] = useState<LeavePrompt>();
  useLayoutEffect(() => {
    let pending: LeavePrompt | undefined;
    askLeave = message => new Promise(resolve => {
      if (pending) { resolve(false); return; }
      const request: LeavePrompt = {message, finish(leave) {
        if (pending !== request) return;
        pending = undefined;
        setPrompt(undefined);
        resolve(leave);
      }};
      pending = request;
      setPrompt(request);
    });
    return () => { askLeave = undefined; pending?.finish(false); };
  }, []);
  return prompt;
}
export function allowLeave() {
  if (!snapshot.length) return true;
  const titles = [...new Set(snapshot.map(item => item.title))].join("、");
  return askLeave?.(titles+" 尚未保存。离开将放弃这些修改。") ?? false;
}
window.addEventListener("beforeunload", event => {
  if (snapshot.length) { event.preventDefault(); event.returnValue = true; }
});
export function locate(node?: HTMLElement | null) {
  const target = node?.closest<HTMLElement>(".panel, .settings-section") || node;
  if (!target) return;
  target.scrollIntoView({behavior:"smooth",block:"center"});
  target.querySelector<HTMLElement>('[aria-invalid=true], input:not(:disabled), select:not(:disabled), button:not(:disabled)')?.focus({preventScroll:true});
}
