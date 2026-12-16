import { useEffect, useRef } from "react";
import { ChevronDown } from "lucide-react";
import { locate, useDrafts, type Draft } from "./drafts";

export function ToolbarDrafts({
  onLocateFallback,
}: {
  onLocateFallback?: (item: Draft) => void;
}) {
  const drafts = useDrafts();
  const draftsRef = useRef<HTMLDetailsElement | null>(null);

  useEffect(() => {
    const onPointer = (event: MouseEvent) => {
      if (
        draftsRef.current?.open &&
        event.target instanceof globalThis.Node &&
        !draftsRef.current.contains(event.target)
      ) {
        draftsRef.current.open = false;
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && draftsRef.current?.open) {
        draftsRef.current.open = false;
      }
    };
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, []);

  if (!drafts.length) return null;

  return (
    <details ref={draftsRef} className="section-shortcuts-drafts">
      <summary>
        <i aria-hidden="true" />
        <span>已改 {drafts.length} 处</span>
        <ChevronDown size={14} aria-hidden="true" />
      </summary>
      <div className="section-shortcuts-draft-menu">
        {drafts.map((item, i) => (
          <button
            className="link-button"
            type="button"
            key={`${item.title}-${i}`}
            onClick={() => {
              if (draftsRef.current) draftsRef.current.open = false;
              if (item.node?.isConnected) locate(item.node);
              else onLocateFallback?.(item);
            }}
          >
            {item.title}
            {item.separate ? " · 独立保存" : ""}
          </button>
        ))}
      </div>
    </details>
  );
}
