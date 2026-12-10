export function openProxyRouting() {
  localStorage.setItem("foxray.network.tab", "proxy");
  window.dispatchEvent(new CustomEvent("foxray:navigate", { detail: "network" }));
}
