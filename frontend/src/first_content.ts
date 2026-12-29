import { useEffect, useLayoutEffect, useState } from "react";

// One barrier per document. During a React commit the login gate hands off
// to state, then to the visible topology. Never wait for a hidden tab/lane.
let pending = 0;
let painted = false;
let frame = 0;
let finish: () => void;
export const firstContent = new Promise<void>(resolve => { finish = resolve; });

function afterPaint() {
  cancelAnimationFrame(frame);
  frame = requestAnimationFrame(() => {
    frame = requestAnimationFrame(() => {
      if (pending || painted) return;
      painted = true;
      finish();
    });
  });
}

export function useFirstContentPending(waiting: boolean) {
  useLayoutEffect(() => {
    if (painted || !waiting) return;
    pending++;
    cancelAnimationFrame(frame);
    return () => { if (--pending === 0) afterPaint(); };
  }, [waiting]);
}

// Global indicators should not get stuck behind a slow page or a suspended RAF.
export function useSecondaryRequests() {
  const [ready, setReady] = useState(painted);
  useEffect(() => {
    if (ready) return;
    let disposed = false;
    const enable = () => { if (!disposed) setReady(true); };
    const timer = window.setTimeout(enable, 2000);
    void firstContent.then(enable);
    return () => { disposed = true; clearTimeout(timer); };
  }, [ready]);
  return ready;
}
