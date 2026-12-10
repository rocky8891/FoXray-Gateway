import type { Dict } from "./api";
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
// Rebase untouched and successfully submitted fields; preserve unrelated/new edits.
export function reconcileConfigDraft<T extends Dict>(draft: T, previous: T, saved: T, submitted: Dict = {}): T {
  const next = { ...saved };
  for (const key of Object.keys(draft)) {
    if (!same(draft[key], previous[key]) &&
        !(Object.hasOwn(submitted, key) && same(draft[key], submitted[key]))) {
      (next as Dict)[key] = draft[key];
    }
  }
  return same(next, draft) ? draft : next;
}
