export function openProxyRouting() {
  window.dispatchEvent(new CustomEvent("foxray:navigate", { detail: "proxy" }));
}
