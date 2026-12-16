import { useId, useLayoutEffect, useSyncExternalStore } from "react";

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
export function allowLeave() {
  return !snapshot.length || window.confirm("以下区域尚未保存："+snapshot.map(item => item.title).join("、")+"。确定放弃修改并离开？取消可继续编辑。");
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
