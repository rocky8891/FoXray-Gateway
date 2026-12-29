import { useFirstContentPending, useSecondaryRequests } from "./first_content";
import { remember, restoreRoute, tabKeys } from "./navigation";
import { allowLeave, useLeavePrompt } from "./drafts";
import { LogReadFeedback } from "./read_state";
import { DNSDiagnostic } from "./dns_diagnostic";
import { ProxyPage } from "./proxy_page";
import { ManagementGate, ManagementUserMenu } from "./management_security";
import { preventCheckboxLabelActivation } from "./checkbox_activation";
import { applyPageBackground } from "./page_background";
import { SettingsIcon } from "./requirement_icons";
import { ThemedSelects } from "./themed_selects";
import { useOverviewRandomTheme } from "./overview_random_theme";
import { HomeTools } from "./home_tools";
import { HomeHeaderContext, HomeHeaderToggleIcon, reduceHomeMotion } from "./home_header";
import { OverviewFooter } from "./overview_footer";
import { labelIcon } from "./ui_icons";
import type { OverviewView } from "./overview_policy";
import { useCompactSelects } from "./compact_selects";
import { Tasks, topOperationDialog, type OperationNotice } from "./task_center";
import { TrafficWindowContext } from "./traffic_window";
import { RangeDefaultsContext } from "./time_range";
import { rangeHours } from "./presentation_settings";
import { UpdatesContext, UpdateBadge, versionLabel } from "./version_panel";
import { WireGuardHub } from "./wg_monitor";
import { MonitoringHub, XrayHub, LogsHub, GlobalSettingsHub } from "./hubs";
import { OverviewPage } from "./host";
import { TrafficPage } from "./traffic";
import { NetworkHub } from "./network_hub";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  Moon,
  Sun,
  LoaderCircle,
} from "lucide-react";
import {
  api,
  errorMessage,
  record,
  type Page,
  type State,
  type Dict,
} from "./api";
import {
  Button,
  Confirm,
  ChartRefreshContext,
  LiveRefreshContext,
  DataFreshness,
  ErrorLine,
  PageHeader,
  Panel,
  useResource,
  refreshHostSnapshot,
  SecondaryNav,
} from "./ui";
import { Nodes, Subscriptions, type Act } from "./nodes";
import { Diagnostics, History, Operations, Switches } from "./views";
import { Komari, WarpPage } from "./warp";
import { NetworkPending } from "./network";
import { FirewallPage } from "./firewall";
import { FirewallDiagnosis } from "./firewall_diagnosis";
import "./style.css";
import "./button_system.css";
import "./toolbar_layout.css";
import "./menu_colors.css";
import "./warp_detection_control.css";
import "./popup_system.css";
import "./preview_refinements.css";
import "./network_interaction.css";
import "./select_menus.css";
import "./release_098.css";
import "./feedback.css";
import "./card_spacing.css";
import "./status_cards.css";
import "./interaction.css";
import "./modal.css";
const navigation: [Page, string][] = [
  ["overview", "主页"],
  ["monitoring", "监控"],
  ["proxy", "代理"],
  ["xray", "Xray"],
  ["wireguard", "WireGuard"],
  ["warp", "WARP"],
  ["network", "网络"],
  ["firewall", "防火墙"],
  ["diagnostics", "诊断"],
  ["logs", "日志"],
  ["monitor", "Komari"],
];
const pageHeadings: Partial<Record<Page, [string, string]>> = {
  overview: ["主页", "当前出口状态、实时流量与延迟一览"],
  monitoring: ["监控", "服务器资源、出口真实流量与节点质量统一查看"],
  xray: ["Xray", "代理模式、核心服务、节点与订阅集中管理"],
  warp: ["WARP", "隧道、候选端点与设置统一管理"],
  wireguard: ["WireGuard", "管理多个 VPN 接口、服务与 Peer"],
  proxy: ["代理", "流量接管、分流、排除、DNS 与出口统一管理"],
  network: ["网络", "接口、静态路由与策略路由管理"],
  firewall: ["防火墙", "主机防火墙、访问规则与端口转发管理"],
  logs: ["日志", "操作、检测与出口切换日志统一查看"],
  diagnostics: ["诊断", "转发路径、防火墙与 DNS 诊断，结果与日志统一查看"],
  monitor: ["Komari", "嵌入式服务器监控与状态查看"],
  settings: ["设置", "应用设置、备份、服务与版本维护"],
};
const navigationCacheKey = "foxray.navigation.v1";
type NavigationSnapshot = { xray: boolean; wireguard: boolean; warp: boolean; komari: boolean; autoHide: boolean };

function readNavigationSnapshot(): NavigationSnapshot | null {
  try {
    const cached = JSON.parse(sessionStorage.getItem(navigationCacheKey) || "null");
    return cached && ["xray", "wireguard", "warp", "komari", "autoHide"].every(key => typeof cached[key] === "boolean") ? cached : null;
  } catch {
    return null;
  }
}

function RouteContent({children}:{children:React.ReactNode}){return <>{children}</>}
function App() {
  useCompactSelects();
  const leavePrompt = useLeavePrompt();
  const pageScroll = useRef<HTMLDivElement>(null);
  const [routeRevision,setRouteRevision]=useState(0);
  const [diagnosticTab, setDiagnosticTab] = useState("path");
  useEffect(() => {
    const handler = async (event: Event) => {
      if (["wireguard", "network", "proxy"].includes((event as CustomEvent).detail)) {
        const target = (event as CustomEvent).detail as Page;
        if (target !== localStorage.getItem("foxray.page") && !(await allowLeave())) return;
        remember(target);
        setPage(target);
        localStorage.setItem("foxray.page", target);
        pageScroll.current?.scrollTo({ top: 0 });
      }
    };
    window.addEventListener("foxray:navigate", handler);
    return () => window.removeEventListener("foxray:navigate", handler);
  }, []);
  const [page, setPage] = useState<Page>(() => {
      if (new URLSearchParams(location.search).has("firewallRule")) return "firewall";
      let saved = localStorage.getItem("foxray.page");
      if (saved === "nodes" || saved === "subscriptions") {
        localStorage.setItem("foxray.xray.tab", saved);
        saved = "xray";
      }
      if (saved === "history" || saved === "traffic") {
        localStorage.setItem(
          "foxray.monitor.tab",
          saved === "history" ? "quality" : "traffic",
        );
        saved = "monitoring";
      }
      if (saved === "switches" || saved === "events") {
        localStorage.setItem("foxray.logs.tab", saved);
        saved = "logs";
      }
      if (["routes", "rules"].includes(saved || "")) {
        localStorage.setItem("foxray.network.tab", saved!);
        saved = "network";
      }
      if (saved === "network" && ["proxy", "dns"].includes(localStorage.getItem("foxray.network.tab") || "")) {
 if (localStorage.getItem("foxray.network.tab") === "dns") localStorage.setItem("foxray.proxy.tab", "dns");
 localStorage.setItem("foxray.network.tab", "interfaces");saved="proxy";
 }
      if (saved) localStorage.setItem("foxray.page", saved);
      return saved === "settings" || navigation.some(([id]) => id === saved)
        ? (saved as Page)
        : "overview";
    }),
    [homeKey, setHomeKey] = useState(0),
    [overviewEditor, setOverviewEditor] = useState<OverviewView | undefined>(),
    [theme, setTheme] = useState(() =>
      localStorage.getItem("vpm.theme") === "light" ? "light" : "dark",
    ),
    [notice, setNotice] = useState<OperationNotice | null>(null),
    [statusRefresh, setStatusRefresh] = useState(5000),
    [taskWarning, setTaskWarning] = useState("");
  const [syncWarning, setSyncWarning] = useState("");
  useEffect(() => {
    const sync = (event: Event) => setSyncWarning(String((event as CustomEvent).detail || ""));
    window.addEventListener("foxray:config-sync", sync);
    return () => window.removeEventListener("foxray:config-sync", sync);
  }, []);
  const {
    data: state,
    error,
    refresh,
  } = useResource<State>("/api/state", statusRefresh);
  useFirstContentPending(!state && !error);
  const secondary = useSecondaryRequests();
  useEffect(() => {
    sessionStorage.setItem("foxray.home-monitor-page", page === "overview" ? "yes" : "no");
    if (page !== "overview") return;
    const controller = new AbortController();
    const renew = () => {
      if (document.hidden) return;
      void fetch("/api/management/home-monitor", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
        signal: controller.signal,
      }).catch(() => {});
    };
    renew();
    const timer = window.setInterval(renew, 5 * 60 * 1000);
    document.addEventListener("visibilitychange", renew);
    return () => {
      controller.abort();
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", renew);
    };
  }, [page]);
  useEffect(() => {
    setStatusRefresh(
      Math.max(1, Number(state?.manager_settings.status_refresh_seconds || 5)) *
        1000,
    );
  }, [state?.manager_settings.status_refresh_seconds]);
  const [monitorHeaderHidden, setMonitorHeaderHidden] = useState(() => sessionStorage.getItem("foxray.monitor.header-hidden") === "true");
  const [cachedNavigation, setCachedNavigation] = useState(readNavigationSnapshot);
  const components = state?.components;
  const headerAutoHide = state
    ? record(state.manager_settings.presentation).home_header_auto_hide === true
    : cachedNavigation?.autoHide === true;
  useEffect(() => {
    if (!components) return;
    const snapshot = {
      xray: !!components.xray, wireguard: !!components.wireguard,
      warp: !!components.warp, komari: !!components.komari, autoHide: headerAutoHide,
    };
    setCachedNavigation(snapshot);
    try { sessionStorage.setItem(navigationCacheKey, JSON.stringify(snapshot)); } catch { /* Navigation can still use live state. */ }
  }, [components?.xray, components?.wireguard, components?.warp, components?.komari, headerAutoHide, !!components]);
  const hideHomeHeader = headerAutoHide && (page === "overview" || page === "monitoring" && monitorHeaderHidden);
  const [headerExpanded, setHeaderExpanded] = useState(false);
  const [headerOrigin, setHeaderOrigin] = useState("calc(100vw - 30px) 150px");
  const headerCollapsed = hideHomeHeader && !headerExpanded;
  const [headerClosing, setHeaderClosing] = useState(false);
  const showNavFox = headerAutoHide;
  const presentation = record(state?.manager_settings.presentation);
  const widthSetting = page === "overview" ? "content_width_percent" : "module_width_percent";
  const contentWidth = Math.min(100, Math.max(80, Number(presentation[widthSetting] ?? 95)));
  const collapseInNav = hideHomeHeader && headerExpanded && page === "overview";
  useLayoutEffect(() => {
    if (!headerClosing) return;
    let cancelled = false;
    const transitions = header.current?.getAnimations() ?? [];
    void Promise.allSettled(transitions.map(transition => transition.finished)).then(() => {
      if (!cancelled) setHeaderClosing(false);
    });
    return () => { cancelled = true; };
  }, [headerClosing]);
  const moveHeaderFocus = useRef(false);
  const animateHeaderNavigation = useRef(false);
  useLayoutEffect(() => {
    if (headerClosing || !moveHeaderFocus.current) return;
    moveHeaderFocus.current = false;
    const selector = collapseInNav
      ? ".nav-home-collapse"
      : ".home-tools-dock .home-tools-handle, .home-tools-dock .home-header-toggle";
    document.querySelector<HTMLElement>(selector)?.focus({ preventScroll: true });
  }, [collapseInNav, headerClosing]);
  useLayoutEffect(() => {
    if (!animateHeaderNavigation.current) return;
    animateHeaderNavigation.current = false;
    if (reduceHomeMotion()) return;
    const animation = document.querySelector("#root main")?.animate(
      [{ opacity: 0.5, translate: "0 4px" }, { opacity: 1, translate: "0 0" }],
      { duration: 230, easing: "cubic-bezier(.2,.8,.2,1)" },
    );
    return () => animation?.cancel();
  }, [page]);
  const closeOverviewHeader = (restoreFocus: boolean) => {
    const dock = document.querySelector<HTMLElement>(".home-tools-dock > .overview-side-tools");
    const shell = header.current?.parentElement;
    if (dock && shell) {
      const rail = dock.parentElement!.getBoundingClientRect();
      const tools = dock.getBoundingClientRect();
      const frame = shell.getBoundingClientRect();
      setHeaderOrigin(`${rail.left + tools.width / 2 - frame.left}px ${rail.top - frame.bottom + tools.width / 2}px`);
    }
    moveHeaderFocus.current = restoreFocus;
    setHeaderClosing(!reduceHomeMotion());
    setHeaderExpanded(false);
  };
  const previousHeaderPage = useRef(page);
  const homeIdleSeconds = Number(presentation.home_header_idle_seconds ?? 5);
  useLayoutEffect(() => {
    const returningHome = previousHeaderPage.current !== page && page === "overview";
    previousHeaderPage.current = page;
    setHeaderClosing(false);
    setHeaderExpanded(false);
    if (!headerAutoHide || !returningHome) return;
    if (reduceHomeMotion()) {
      setHeaderExpanded(true);
      return;
    }
    // Let the browser paint the collapsed state before starting the transition.
    let openFrame = 0;
    const prepareFrame = window.requestAnimationFrame(() => {
      openFrame = window.requestAnimationFrame(() => setHeaderExpanded(true));
    });
    return () => {
      window.cancelAnimationFrame(prepareFrame);
      window.cancelAnimationFrame(openFrame);
    };
  }, [headerAutoHide, page]);
  useEffect(() => {
    if (!headerAutoHide || page !== "overview" || !headerExpanded) return;
    let timer: number;
    const reset = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => {
        if (document.querySelector("dialog[open]")) {
          reset();
          return;
        }
        closeOverviewHeader(!!header.current?.contains(document.activeElement));
      }, homeIdleSeconds * 1000);
    };
    const activity = ["pointermove", "pointerdown", "keydown", "touchstart", "wheel", "scroll"];
    activity.forEach(event => window.addEventListener(event, reset, { capture: true, passive: true }));
    reset();
    return () => {
      window.clearTimeout(timer);
      activity.forEach(event => window.removeEventListener(event, reset, true));
    };
  }, [headerAutoHide, page, headerExpanded, homeIdleSeconds]);
  const updates = useResource<Dict>("/api/updates", 60000, secondary || page === "settings");
  const [updateData, setUpdateData] = useState<Dict>({});
  useEffect(() => {
    if (updates.data) setUpdateData(updates.data);
  }, [updates.data]);
  const header = useRef<HTMLElement>(null),
    noticeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem("vpm.theme", theme);
  }, [theme]);
  useEffect(() => {
    const element = header.current;
    if (!element) return;
    const update = () => {
      document.documentElement.style.setProperty(
        "--layout-width",
        document.body.clientWidth + "px",
      );
      document.documentElement.style.setProperty(
        "--header-edge",
        (headerCollapsed ? 8 : element.offsetHeight) + "px",
      );
      document.documentElement.style.setProperty(
        "--header-height",
        (headerCollapsed ? 0 : element.offsetHeight) + "px",
      );
    };
    const observer = new ResizeObserver(update);
    observer.observe(element);
    update();
    window.addEventListener("resize", update);
    return () => {
      observer.disconnect();
      window.removeEventListener("resize", update);
    };
  }, [headerCollapsed]);
  const [moreModules,setMoreModules]=useState(false);
  useLayoutEffect(()=>{
    const nav=document.querySelector('nav[aria-label="功能模块"]');
    const reveal=()=>{
      if(!nav)return;
      setMoreModules(nav.scrollWidth>nav.clientWidth+1);
      nav.querySelector('[aria-current="page"]')?.scrollIntoView({block:"nearest",inline:"nearest"});
    };
    reveal();
    window.addEventListener("resize",reveal);
    return ()=>window.removeEventListener("resize",reveal);
  },[page,state?.components.xray,headerCollapsed]);
  useEffect(()=>{
    const back=(event:PopStateEvent)=>restoreRoute(event,page,route=>{
      if(!navigation.some(([id])=>id===route.page)&&route.page!=="settings")return;
      setPage(route.page as Page);
      localStorage.setItem("foxray.page",route.page);
      if(route.page==="diagnostics")setDiagnosticTab(route.tab||"path");
      setRouteRevision(v=>v+1);
      setOverviewEditor(undefined);
    });
    window.addEventListener("popstate",back);
    document.addEventListener("keydown",tabKeys);
    return ()=>{window.removeEventListener("popstate",back);document.removeEventListener("keydown",tabKeys)};
  },[page]);
  useLayoutEffect(()=>{
    if(history.state?.foxrayRoute?.page!==page)remember(page);
    if(page==="diagnostics")remember(page,diagnosticTab);
  },[page,diagnosticTab]);
  const navigate = async (next: Page, keepHeaderHidden = false, tab?: "global" | "events") => {
    const tabKey = next === "settings" ? "foxray.global-settings.tab" : "foxray.logs.tab.v301";
    const changeTab = tab && localStorage.getItem(tabKey) !== tab;
    if ((next !== page || changeTab) && !(await allowLeave())) return;
    if (tab) {
      localStorage.setItem(tabKey, tab);
      if (next === page && changeTab) setRouteRevision(v => v + 1);
    }
    if (collapseInNav && next !== page) animateHeaderNavigation.current = true;
    const url = new URL(location.href);
    if (next !== "firewall" && url.searchParams.has("firewallRule")) {
      for (const key of ["firewallRule", "ruleCategory", "ruleDriver", "ruleZone"]) url.searchParams.delete(key);
      history.replaceState(null, "", url);
    }
    setMonitorHeaderHidden(keepHeaderHidden);
    sessionStorage.setItem("foxray.monitor.header-hidden", String(keepHeaderHidden));
    setOverviewEditor(undefined);
    if (next !== page || tab) remember(next, tab);
    setPage(next);
    localStorage.setItem("foxray.page", next);
    pageScroll.current?.scrollTo({ top: 0 });
  };
  useEffect(()=>{
    const openMonitor=(event:Event)=>{
      const module=String((event as CustomEvent).detail?.module || "");
      if(!["host","xray","warp","wireguard"].includes(module))return;
      localStorage.setItem("foxray.monitor.module.v322",module);
      navigate("monitoring",hideHomeHeader);
    };
    window.addEventListener("foxray:open-monitor",openMonitor);
    return ()=>window.removeEventListener("foxray:open-monitor",openMonitor);
  },[hideHomeHeader,page]);
  const randomRequest = useRef<unknown>(null),
    cancelRandom = useRef<() => Promise<void>>(() => Promise.resolve());
  const act: Act = useCallback(
    async (path, data, receive, feedback) => {
      const dialog = topOperationDialog();
      const modalOrder = dialog ? dialog.dataset.foxrayModalOrder || "" : undefined;
      const publishNotice = (value: OperationNotice) => {
        feedback?.(value);
        setNotice({ ...value, inline: !!feedback, modalOrder });
      };
      const route = path.split("?")[0];
      const operation = route === "/api/backups/create"
        ? "创建节点与订阅备份"
        : route === "/api/backups/delete"
        ? "删除节点与订阅备份"
        : route === "/api/warp/candidate-feeds"
          ? record(data).operation === "refresh" ? "更新 WARP 候选清单" : "保存 WARP 候选清单"
        : route.includes("diagnostic")
        ? "诊断任务"
        : route.includes("probe") && !route.includes("interval")
          ? "节点检测"
          : /policy|settings|config|monitoring/.test(route)
            ? "保存设置"
            : route.includes("subscription")
              ? "订阅操作"
              : route.includes("updates")
                ? "版本检查或更新"
                : "本次操作";
      if (noticeTimer.current) clearTimeout(noticeTimer.current);
      publishNotice({ kind: "info", title: "正在执行", operation, message: "" });
      try {
        if (
          route === "/api/monitoring/presentation" &&
          data !== randomRequest.current &&
          Object.keys(record(data)).some(
            (key) =>
              key.startsWith("services_") ||
              [
                "overview_text",
                "overview_surfaces",
                "overview_color_schemes",
              ].includes(key),
          )
        )
          await cancelRandom.current();
        const result = await api<Dict>(path, data);
        if (result.ok === false || result.error)
          throw new Error(String(result.error || "操作未完成"));
        if (route === "/api/system/policy") refreshHostSnapshot();
        receive?.(result);
        const messages: Record<string, string> = {
          "/api/monitoring/probe-intervals":
            "检测参数已保存，检测开关保持原状态。",
          "/api/monitoring/modules":
            "监控总开关已保存并生效，已保留各项设置。",
          "/api/monitoring/display": "显示设置已保存并生效。",
          "/api/monitoring/presentation": "页面时间范围与卡片布局已保存。",
          "/api/traffic/history-policy":
            "流量历史记录间隔已保存，将用于后续记录。",
          "/api/config": feedback ? "规则集已保存并应用。" : "Xray 配置已保存，评分与检测设置已生效。",
          "/api/settings": "应用设置已保存并生效。",
          "/api/traffic/policy": "流量采集设置已保存并生效。",
          "/api/network/confirm": "网络变更已确认并保存。",
        };
        publishNotice(
          result.id
            ? {
                kind: "info",
                operation,
                title: "任务已提交",
                message: "执行结果将在任务卡片中更新。",
                taskId: String(result.id),
              }
            : {
                kind: "success",
                operation,
                title: "操作成功",
                message:
                  typeof result.message === "string"
                    ? result.message
                    : messages[path.split("?")[0]] || "操作已完成。",
              },
        );
        if (noticeTimer.current) clearTimeout(noticeTimer.current);
        noticeTimer.current = setTimeout(() => setNotice(null), 10000);
        // Configuration writes already await the shared authoritative refresh.
        return true;
      } catch (e) {
        publishNotice({
          kind: "error",
          operation,
          title: "操作失败",
          message: errorMessage(e),
        });
        if (noticeTimer.current) clearTimeout(noticeTimer.current);
        noticeTimer.current = setTimeout(() => setNotice(null), 10000);
        return false;
      }
    },
    [],
  );
  const randomTheme = useOverviewRandomTheme(
    state?.manager_settings.presentation,
    async (patch) => {
      randomRequest.current = patch;
      try {
        return await act("/api/monitoring/presentation", patch);
      } finally {
        if (randomRequest.current === patch) randomRequest.current = null;
      }
    },
    state?.read_only === true,
  );
  cancelRandom.current = randomTheme.cancel;
  const navComponents = components ?? cachedNavigation;
  const available = navigation.filter(
    ([id]) =>
      (id !== "xray" || navComponents?.xray || navComponents?.warp) &&
      (id !== "wireguard" || navComponents?.wireguard) &&
      (id !== "warp" || navComponents?.warp) &&
      (id !== "monitor" || navComponents?.komari),
  );
  useEffect(() => {
    if (state && !available.some(([id]) => id === page) && page !== "settings")
      setPage("overview");
  }, [state?.components, page]);
  let content: React.ReactNode = null;
  if (state) {
    switch (page) {
      case "monitoring":
        content = (
          <MonitoringHub
            state={state}
            act={act}
            initialOverviewView={overviewEditor}
          />
        );
        break;
      case "logs":
        content = <LogsHub state={state} act={act} />;
        break;
      case "overview":
        content = (
          <OverviewPage
            key={homeKey}
            randomTheme={randomTheme}
            state={state}
            act={act}
            onLayout={(view) => {
              navigate("monitoring");
              setOverviewEditor(view);
            }}
          />
        );
        break;
      case "nodes":
        content = <Nodes state={state} act={act} refresh={refresh} />;
        break;
      case "subscriptions":
        content = <Subscriptions state={state} act={act} refresh={refresh} />;
        break;
      case "history":
        content = <History state={state} />;
        break;
      case "switches":
        content = <Switches />;
        break;
      case "events":
        content = <Operations />;
        break;
      case "xray":
        content = <XrayHub state={state} act={act} refresh={refresh} />;
        break;
      case "warp":
        content = state.components.warp ? (
          <WarpPage act={act} />
        ) : (
          <Panel>WARP 组件未部署。</Panel>
        );
        break;
      case "wireguard":
        content = <WireGuardHub act={act} />;
        break;
      case "proxy":
        content = <ProxyPage state={state} act={act} />;
        break;
      case "network":
      case "routes":
      case "rules":
        content = <NetworkHub act={act} />;
        break;
      case "traffic":
        content = <TrafficPage state={state} />;
        break;
      case "firewall":
        content = <FirewallPage act={act} />;
        break;
      case "diagnostics":
        content = <>
          <SecondaryNav label="诊断分类">
            <div className="module-tabs" role="tablist" aria-label="诊断分类">
              {[["dns", "DNS诊断"], ["path", "转发路径诊断"], ["firewall", "防火墙规则诊断"]].map(([id, title]) => (
                <button key={id} role="tab" aria-selected={diagnosticTab === id} onClick={() => setDiagnosticTab(id)}>
                  {labelIcon(id === "path" ? "路径探测" : id === "dns" ? "DNS诊断" : "规则诊断", 14)}{title}
                </button>
              ))}
            </div>
          </SecondaryNav>
          {diagnosticTab === "firewall" ? <FirewallDiagnosis act={act} /> : diagnosticTab === "dns" ? <DNSDiagnostic state={state} act={act} /> : <Diagnostics act={act} />}
        </>;
        break;
      case "monitor":
        content = state.components.komari ? (
          <Komari url={state.components.komari_url || ""} hasQuery={!!state.components.komari_url_has_query} />
        ) : null;
        break;
      case "settings":
        content = <GlobalSettingsHub state={state} act={act} />;
        break;
    }
  }
  const managerWarning = [
    state?.state.recovery_issue,
    taskWarning,
    notice?.kind === "error" ? notice.message || notice.title : "",
  ]
    .filter(Boolean)
    .join("；");
  const managerStatus = error
    ? "offline"
    : !state
      ? "connecting"
      : managerWarning
        ? "warning"
        : "normal";
  const managerStatusText = error
    ? "管理服务失联，正在重试"
    : !state
      ? "正在连接管理服务"
      : managerWarning
        ? `管理服务在线，有告警：${managerWarning}`
        : "管理服务正常";
  return (
    <HomeHeaderContext.Provider value={{hidden: hideHomeHeader, expanded: headerExpanded, collapseInNav: collapseInNav || headerClosing, closing: headerClosing, toggle: (button, keyboard) => {
      moveHeaderFocus.current = page === "overview" && keyboard;
      const box = button.getBoundingClientRect();
      setHeaderOrigin(`${box.x + box.width / 2}px ${box.y + box.height / 2}px`);
      setHeaderClosing(false);
      setHeaderExpanded(value => !value);
    }}}>
    {leavePrompt && <Confirm title="放弃未保存的修改？" danger confirmLabel="放弃并离开"
      message={leavePrompt.message} onClose={()=>leavePrompt.finish(false)} onConfirm={()=>leavePrompt.finish(true)} />}
    <UpdatesContext.Provider
      value={{ data: updateData, receive: setUpdateData }}
    >
      {import.meta.env.VITE_PREVIEW_LABEL && (
        <div className="preview-banner" role="status">
          预览版 · {import.meta.env.VITE_PREVIEW_LABEL} ·
          独立预览环境，未发布到正式服务
        </div>
      )}
      <div
        className="home-header-shell"
        data-auto-hide={hideHomeHeader || undefined}
        data-awaiting-home-policy={page === "overview" && !state && !cachedNavigation && !error || undefined}
        data-expanded={headerExpanded || undefined}
        data-nav-fox={headerAutoHide && (headerExpanded || headerClosing) || undefined}
        style={{"--home-header-origin": headerOrigin} as React.CSSProperties}
      >
        <header ref={header} inert={headerCollapsed}>
          <a
            className="brand"
            href="#"
            title={managerStatusText}
            aria-label={`返回主页；${managerStatusText}`}
            onClick={(e) => {
              e.preventDefault();
              localStorage.setItem("foxray.overview.tab", "dashboard");
              setHomeKey((value) => value + 1);
              navigate("overview");
            }}
          >
            <HomeHeaderToggleIcon className="brand-logo" />
            <div>
              <div className="brand-title-row">
                <h1 aria-label="FoXray Gateway">Fo<span className="brand-name-x">X</span>ray Gateway</h1>
                <span
                  className="manager-status-dot"
                  data-status={managerStatus}
                  role="img"
                  aria-label={managerStatusText}
                />
              </div>
            </div>
          </a>
          <nav aria-label="功能模块" aria-busy={!navComponents && !error} style={!navComponents && !error ? { visibility: "hidden" } : undefined}>
            {available.map(([id, label]) => {
              const collapse = id === "overview" && collapseInNav;
              const foxIcon = id === "overview" && showNavFox;
              return (
                <button
                  type="button"
                  key={id}
                  className={`nav-tab${id === "monitor" ? " integrated" : ""}${id === "overview" ? " nav-home-icon-button" : ""}${foxIcon ? " nav-home-fox" : ""}${collapse ? " nav-home-collapse" : ""}${foxIcon && headerClosing ? " nav-home-closing" : ""}`}
                  aria-current={!collapse && page === id ? "page" : undefined}
                  aria-label={collapse ? "收起首页标题栏" : id === "overview" ? label : undefined}
                  title={collapse ? "收起首页标题栏" : id === "overview" ? label : undefined}
                  onClick={event => {
                    if (collapse) {
                      closeOverviewHeader(event.detail === 0);
                    } else {
                      navigate(id);
                    }
                  }}
                >
                  {foxIcon ? <span className="nav-home-fox-icon"><HomeHeaderToggleIcon /></span> : (
                    <span className="nav-icon" aria-hidden="true">{labelIcon(label, 18)}</span>
                  )}
                  {id !== "overview" && <span>{label}</span>}
                </button>
              );
            })}
          </nav>
          <div className="header-status">
            <div className="header-tools">
              {moreModules && <select className="module-more" aria-label="更多功能模块" value="" onChange={e=>navigate(e.target.value as Page)}>
                <option value="" disabled>更多</option>
                {available.map(([id,label])=><option key={id} value={id}>{label}</option>)}
              </select>}
              <Tasks
                ready={secondary}
                notice={notice}
                onClear={() => setNotice(null)}
                onWarningChange={setTaskWarning}
              />
              <Button
                variant="ghost"
                title={theme === "dark" ? "切换浅色主题" : "切换深色主题"}
                onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
              >
                {theme === "dark" ? <Moon size={20} /> : <Sun size={20} />}
              </Button>
              <Button
                variant="ghost"
                title="设置"
                onClick={() => {
                  navigate("settings");
                }}
              >
                <SettingsIcon size={20} />
                <UpdateBadge />
              </Button>
              <ManagementUserMenu go={target => navigate(target, false, target === "settings" ? "global" : "events")} />
            </div>
          </div>
        </header>
      </div>
      {state && <NetworkPending act={act} readOnly={state.read_only} />}
      <TrafficWindowContext.Provider
        value={{
          global: Number(state?.manager_settings.traffic_chart_window_seconds || 60),
          overrides: record(state?.manager_settings.traffic_chart_window_overrides),
        }}
      >
        <RangeDefaultsContext.Provider
          value={rangeHours(state?.manager_settings.presentation)}
        >
          <LiveRefreshContext.Provider
            value={
              Math.max(
                1,
                Number(state?.manager_settings.live_refresh_seconds || 5),
              ) * 1000
            }
          >
            <ChartRefreshContext.Provider
              value={
                Math.max(
                  1,
                  Number(state?.manager_settings.chart_refresh_seconds || 15),
                ) * 1000
              }
            >
              <div ref={pageScroll} className="page-scroll" data-scroll-page={page !== "overview" || undefined}>
                <main
                  data-home-fullwidth={page === "overview" && contentWidth === 100 || undefined}
                  className={page === "monitoring" && hideHomeHeader ? "monitoring-shortcut-page" : undefined}
                  data-module-page={page === "overview" ? undefined : page}
                  style={
                    {
                      "--overview-label-size": `${Number(record(record(state?.manager_settings.presentation).overview_text).label_size || 14)}px`,
                      "--overview-value-size": `${Number(record(record(state?.manager_settings.presentation).overview_text).value_size || 24)}px`,
                      "--content-width": `${contentWidth}%`,
                    } as React.CSSProperties
                  }
                >
                  {page !== "overview" && (
                    <section className="module-heading main-page-heading">
                      <PageHeader
                        title={pageHeadings[page]?.[0] || "FoXray Gateway"}
                        description={pageHeadings[page]?.[1]}
                      />
                      <div id="secondary-navigation">
                        {page === "monitoring" && hideHomeHeader && <HomeTools view="monitoring" />}
                      </div>
                    </section>
                  )}
                  {state?.read_only && (
                    <div className="read-only-banner">
                      只读验证实例 ·
                      可预览配置和临时密钥，不会修改接口、路由或服务
                    </div>
                  )}
                  {!state ? (
                    <Panel>
                      <div className="loading">
                        <LoaderCircle className="spin" />
                        正在连接管理服务…
                      </div>
                      <ErrorLine error={error} />
                    </Panel>
                  ) : (
                    <><ErrorLine error={syncWarning} />{secondary && <LogReadFeedback />}<RouteContent key={routeRevision}>{content}</RouteContent></>
                  )}
                  {state && page === "overview" && (
                    <OverviewFooter
                      presentation={state.manager_settings.presentation}
                      statusRefresh={statusRefresh}
                    />
                  )}
                  {page === "monitoring" && (
                    <DataFreshness statusRefresh={statusRefresh} />
                  )}
                  <footer>
                    {versionLabel(state?.version)} · Go / React ·
                    网络变更采用预览、确认与回退
                  </footer>
                </main>
              </div>
            </ChartRefreshContext.Provider>
          </LiveRefreshContext.Provider>
        </RangeDefaultsContext.Provider>
      </TrafficWindowContext.Provider>
      <ThemedSelects />
    </UpdatesContext.Provider>
    </HomeHeaderContext.Provider>
  );
}
applyPageBackground();
document.addEventListener("click", preventCheckboxLabelActivation, { capture: true });
createRoot(document.getElementById("root")!).render(<ManagementGate><App /></ManagementGate>);
