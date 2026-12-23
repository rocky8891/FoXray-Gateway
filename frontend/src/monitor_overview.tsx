import { hostMetrics } from "./host_metrics";
import { warpEndpoint } from "./warp_endpoint";
import { metricValueReserve } from "./metric_text_reserve";
import "./interface_refinements.css";
import { ConnectedTime } from "./connected_time";
import { ServerIcon, TrueLatencyIcon } from "./requirement_icons";
import { circleLayout } from "./circle_layout";
import {
  serviceStyle,
  splitWireGuardCards,
  wireguardNameStyle,
  wireguardMetricOrder,
  SERVICE_METRICS,
  SERVICE_CIRCLE_STYLES,
} from "./overview_policy";
import { ConnectionIcon } from "./monitor_icons";
import { useRef, useLayoutEffect, type ReactNode, type MouseEvent, type KeyboardEvent } from "react";
import {
  Activity,
  Cpu,
  MemoryStick,
  HardDrive,
  ArrowUp,
  ArrowDown,
} from "lucide-react";
import { list, record, type Dict, type State } from "./api";
import { formatRate } from "./host";
import { ErrorLine, Panel, useResource } from "./ui";
import { ProductIcon } from "./product_icons";
const delay = (v: unknown) =>
  v == null || Number(v) < 0 ? "未测" : Number(v).toFixed(1) + " ms";
function uptime(v: unknown) {
  if (v == null || !Number.isFinite(Number(v))) return "运行时间待读取";
  const s = Math.max(0, Math.floor(Number(v)));
  return `已运行 ${Math.floor(s / 86400)}天 ${Math.floor(s / 3600) % 24}小时 ${Math.floor(s / 60) % 60}分钟`;
}
function SummaryHeader({
  title,
  icon,
  status,
  tone = "muted",
  identity,
  identityBeforeStatus,
  controls,
}: {
  title: string;
  icon: ReactNode;
  status: string;
  tone?: string;
  identity?: ReactNode;
  identityBeforeStatus?: ReactNode;
  controls?: ReactNode;
}) {
  const heading = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const card = heading.current?.closest<HTMLElement>(
      ".service-overview-card",
    );
    if (!card) return;
    const measure = () => {
      if (card.classList.contains("service-wireguard"))
        card.style.setProperty(
          "--wg-interface-count",
          String(
            Math.max(1, card.querySelectorAll(".service-tunnel-row").length),
          ),
        );
      const scale = Number(
        card.closest<HTMLElement>("[data-preview-scale]")?.dataset
          .previewScale || 1,
      );
      const logical = (r: DOMRect) => ({
        width: r.width / scale,
        height: r.height / scale,
      });
      const box = logical(card.getBoundingClientRect()),
        surfaceElement = card.querySelector(".service-overview-surface"),
        surface = surfaceElement
          ? logical(surfaceElement.getBoundingClientRect())
          : undefined;
      const width = surface?.width || box.width,
        height = surface?.height || box.height;
      const circleStyle = [...card.classList]
        .filter((value) => value.startsWith("service-style-"))
        .map((value) => value.slice("service-style-".length))
        .find((value) => SERVICE_CIRCLE_STYLES.includes(value));
      const requestedLabel =
        parseFloat(
          getComputedStyle(card).getPropertyValue(
            card.classList.contains("service-wireguard")
              ? "--wg-label-size"
              : "--overview-label-size",
          ),
        ) || 14;
      const requestedValue =
        parseFloat(
          getComputedStyle(card).getPropertyValue(
            card.classList.contains("service-wireguard")
              ? "--wg-value-size"
              : "--overview-value-size",
          ),
        ) || 24;
      const context = document.createElement("canvas").getContext("2d");
      const textSize = (text: string, element: HTMLElement, size: number) => {
        if (!context) return text.length * size;
        const font = getComputedStyle(element);
        context.font = `${font.fontWeight} ${size}px ${font.fontFamily}`;
        return context.measureText(text).width;
      };
      const fitText = (
        element: HTMLElement,
        area: number,
        diameter: number,
        fontScale = 1,
      ) => {
        const label = element.querySelector<HTMLElement>(
            ".summary-metric-label",
          ),
          value = element.querySelector<HTMLElement>("strong");
        let labelSize = Math.min(requestedLabel * fontScale, Math.max(7, diameter * 0.12)),
          valueSize = Math.min(requestedValue * fontScale, Math.max(10, diameter * 0.18));
        const icon = Math.min(14 * fontScale, Math.max(9, labelSize + 1)),
          extras =
            icon + 5 + (label?.querySelector(".setting-info") ? icon + 5 : 0);
        if (label)
          labelSize = Math.min(
            labelSize,
            Math.max(
              5,
              (area - extras) /
                Math.max(1, textSize(label.textContent || "", label, 1)),
            ),
          );
        if (value)
          valueSize = Math.min(
            valueSize,
            Math.max(Math.min(requestedValue,12),area / Math.max(1, textSize(metricValueReserve(element.dataset.summaryMetric||""), value, 1))),
          );
        element.style.setProperty("--circle-label-size", `${labelSize}px`);
        element.style.setProperty("--circle-value-size", `${valueSize}px`);
        element.style.setProperty(
          "--circle-icon-size",
          `${Math.min(icon, labelSize + 2)}px`,
        );
      };
      const alignInterfaceNames = () => {
        if (!context) return;
        card
          .querySelectorAll<HTMLElement>(".service-interface-name")
          .forEach((name) => {
            const font = getComputedStyle(name);
            context.font = `${font.fontWeight} ${font.fontSize} ${font.fontFamily}`;
            const ink = context.measureText(name.textContent || "");
            const offset =
              ((ink.fontBoundingBoxAscent || 0) -
                (ink.fontBoundingBoxDescent || 0) +
                ink.actualBoundingBoxDescent -
                ink.actualBoundingBoxAscent) /
              2;
            name.parentElement?.style.setProperty(
              "--status-ink-offset",
              `${Number.isFinite(offset) ? offset : 0}px`,
            );
          });
      };
      if (!circleStyle) {
        delete card.dataset.adaptiveCircles;
        delete card.dataset.circleLayout;
        delete card.dataset.tunnelAxis;
        delete card.dataset.wgNamePosition;
        if (card.classList.contains("service-wireguard")) {
          let inset = 12;
          if (card.classList.contains("service-style-metrics-left")) {
            const ref = card
              .closest(".dashboard-exit-grid")
              ?.querySelector<HTMLElement>(".service-xray");
            const label = ref?.querySelector<HTMLElement>(
              '.summary-metric[data-summary-slot="0"] .summary-metric-label',
            );
            const first = card.querySelector<HTMLElement>(".summary-metric");
            if (ref && label && first) {
              const col = logical(first.getBoundingClientRect()).width;
              inset = Math.max(
                12,
                Math.min(
                  col * 0.45,
                  (label.getBoundingClientRect().left -
                    ref.getBoundingClientRect().left) /
                    scale -
                    (first.getBoundingClientRect().left -
                      card.getBoundingClientRect().left) /
                      scale,
                ),
              );
            }
          }
          card.style.setProperty("--wg-rect-inset", `${inset}px`);
        }
        let valueSize = requestedValue,
          labelSize = requestedLabel;
        card
          .querySelectorAll<HTMLElement>(".summary-metric")
          .forEach((metric) => {
            const padding = getComputedStyle(metric),
              area =
                logical(metric.getBoundingClientRect()).width -
                parseFloat(padding.paddingLeft) -
                parseFloat(padding.paddingRight) -
                4;
            const value = metric.querySelector<HTMLElement>("strong"),
              label = metric.querySelector<HTMLElement>(
                ".summary-metric-label",
              );
            if (value)
              valueSize = Math.min(
                valueSize,
                Math.max(Math.min(requestedValue,12),area / Math.max(1, textSize(metricValueReserve(metric.dataset.summaryMetric||""), value, 1))),
              );
            if (label)
              labelSize = Math.min(
                labelSize,
                Math.max(
                  7,
                  (area - 20) /
                    Math.max(1, textSize(label.textContent || "", label, 1)),
                ),
              );
          });
        card.style.setProperty("--ordinary-value-size", `${valueSize}px`);
        card.style.setProperty("--ordinary-label-size", `${labelSize}px`);
        alignInterfaceNames();
        return;
      }
      card.dataset.adaptiveCircles = "true";
      const grid = card.closest<HTMLElement>(".dashboard-exit-grid");
      const equalSplit = grid?.matches(".overview-layout-equal-rows, .overview-layout-equal-columns") ?? false;
      let circleTypeScale = 1;
      if (!card.classList.contains("service-wireguard")) {
        const fit = circleLayout(width, height, circleStyle, !!card.closest(".overview-layout-top"));
        const waveDiameter = circleLayout(width, height, "radial-wave").diameter;
        const hostTopAnchor = card.classList.contains("service-host") &&
          !!card.closest('.overview-layout-top[data-overview-anchor="service-host"]');
        // Wave and mixed styles interpret user font settings at a 200px circle;
        // mixed large circles use the wave-circle type size for the same surface.
        const responsiveType = fit.layout === "mixed" || fit.layout === "wave-row" || fit.layout === "lightning-row" || fit.layout === "reverse-lightning-row";
        circleTypeScale = responsiveType
          ? Math.max(hostTopAnchor ? 1 : 0.5, fit.diameter / (hostTopAnchor ? 400 : 200))
          : 1;
        card.style.setProperty("--summary-ring-diameter", `${fit.diameter}px`);
        card.style.setProperty(
          "--summary-ring-stroke",
          String(400 / fit.diameter),
        );
        card.style.setProperty("--summary-disk-inset", `${400 / fit.diameter}%`);
        card.dataset.ringColumns = String(fit.columns);
        card.dataset.circleLayout = fit.layout;
        card
          .querySelectorAll<HTMLElement>(".service-metric-grid>.summary-metric")
          .forEach((metric, index) => {
            const slot = Number(metric.dataset.summarySlot ?? index),
              point = fit.centers[slot] || fit.centers[index];
            metric.style.setProperty("--circle-x", `${point[0]}px`);
            metric.style.setProperty("--circle-y", `${point[1]}px`);
            const diameter = fit.diameters[slot] || fit.diameter;
            metric.style.setProperty("--circle-diameter", `${diameter}px`);
            metric.style.setProperty("--summary-ring-radius", String(50 - 200 / diameter));
            metric.style.setProperty(
              "--summary-ring-stroke",
              String(400 / diameter),
            );
            metric.style.setProperty("--summary-disk-inset", `${400 / diameter}%`);
            const typeDiameter = !equalSplit && !hostTopAnchor && fit.layout === "mixed" && diameter === fit.diameter
              ? Math.min(diameter, waveDiameter)
              : diameter;
            const fontScale = equalSplit ? diameter / 200
              : hostTopAnchor ? Math.max(1, diameter / 400)
              : responsiveType ? Math.max(0.5, typeDiameter / 200) : 1;
            fitText(metric, typeDiameter * 0.8, typeDiameter, fontScale);
          });
      } else {
        const rows = [
            ...card.querySelectorAll<HTMLElement>(".service-tunnel-row"),
          ],
          count = Math.max(1, rows.length);
        const reserved = 0,
          gap = 12;
        card.style.setProperty("--wg-name-reserved", `${reserved}px`);
        const horizontal = Math.min(
          (width - gap * (count + 1)) / count,
          height - reserved - 12,
        );
        const vertical = Math.min(
          width - 12,
          (height - gap * (count + 1)) / count - reserved,
        );
        const preferred = getComputedStyle(card)
          .getPropertyValue("--wg-circle-axis")
          .trim();
        const axis =
          preferred === "row" || preferred === "column"
            ? preferred
            : horizontal >= vertical
              ? "row"
              : "column";
        card.dataset.tunnelAxis = axis;
        const available = Math.max(1, axis === "row" ? horizontal : vertical);
        const requested =
          parseFloat(
            getComputedStyle(card).getPropertyValue("--wg-circle-size"),
          ) || 0;
        const leftAnchor =
          grid?.classList.contains("overview-layout-sidebar") &&
          grid.dataset.overviewAnchor === "service-wireguard";
        // Match the large-circle geometry used by the neighboring mixed cards.
        // Keep normal browser scaling and grow with the available card surface.
        const diameter =
          requested > 0
            ? Math.min(requested, available)
            : leftAnchor
              ? Math.min(available, 280)
              : grid?.classList.contains("overview-layout-grid")
                ? Math.min(available, circleLayout(width, height, "radial-mixed").diameter)
                : available;
        card.style.setProperty("--summary-tunnel-diameter", `${Math.max(1, Math.floor(diameter))}px`);
        if (equalSplit) circleTypeScale = Math.max(1, Math.floor(diameter)) / 200;
        const center =
          card.classList.contains("wg-circle-center") && diameter >= 180;
        card.dataset.wgNamePosition = center ? "center" : "top";
        rows.forEach((row) => {
          const name = row.querySelector<HTMLElement>(
            ".service-interface-name",
          );
          if (name) {
            const available = diameter * (center ? 0.27 : 0.82) - 12;
            row.style.setProperty(
              "--circle-name-size",
              `${Math.max(1, Math.min(14 * circleTypeScale, diameter * 0.08, available / Math.max(1, textSize(name.textContent || "", name, 1))))}px`,
            );
          }
          row
            .querySelectorAll<HTMLElement>(".summary-metric")
            .forEach((metric) => {
              const middle = ["latency", "connections"].includes(
                metric.dataset.summaryMetric || "",
              );
              fitText(
                metric,
                diameter * (middle ? (center ? 0.27 : 0.4) : 0.62),
                diameter * (middle ? 0.74 : 0.64),
                circleTypeScale,
              );
            });
        });
      }
      alignInterfaceNames();
      // Mixed circles keep their own geometry-based fit; live values never size type.
      if ((equalSplit && !card.classList.contains("service-wireguard")) || card.dataset.circleLayout === "mixed") return;
      const metrics = [
        ...card.querySelectorAll<HTMLElement>(".summary-metric"),
      ];
      const commonValue = Math.min(
        requestedValue * circleTypeScale,
        ...metrics.map(
          (metric) =>
            parseFloat(metric.style.getPropertyValue("--circle-value-size")) ||
            requestedValue * circleTypeScale,
        ),
      );
      const commonLabel = Math.min(
        requestedLabel * circleTypeScale,
        ...metrics.map(
          (metric) =>
            parseFloat(metric.style.getPropertyValue("--circle-label-size")) ||
            requestedLabel * circleTypeScale,
        ),
      );
      metrics.forEach((metric) => {
        metric.style.setProperty("--circle-value-size", `${commonValue}px`);
        metric.style.setProperty("--circle-label-size", `${commonLabel}px`);
        metric.style.setProperty(
          "--circle-icon-size",
          `${Math.min(14 * circleTypeScale, commonLabel + 1)}px`,
        );
      });
    };
    measure();
    const observer = new ResizeObserver(measure);
    window.addEventListener("resize", measure);
    observer.observe(card);
    const surface = card.querySelector(".service-overview-surface");
    if (surface) observer.observe(surface);
    const classes = new MutationObserver(records => {
      if(records.some(record=>{
        const element=record.target instanceof Element?record.target:record.target.parentElement;
        return !element?.closest(".summary-metric>strong");
      }))measure();
    });
    classes.observe(card, {
      attributes: true,
      attributeFilter: ["class", "data-summary-slot"],
      childList: true,
      subtree: true,
      characterData: true,
    });
    const appearance = new MutationObserver(measure);
    const layoutGrid = card.closest(".dashboard-exit-grid");
    if (layoutGrid) appearance.observe(layoutGrid, { attributes: true, attributeFilter: ["class"] });
    const page = card.closest(".overview-page");
    if (page)
      appearance.observe(page, {
        attributes: true,
        attributeFilter: ["style"],
      });
    return () => {
      observer.disconnect();
      window.removeEventListener("resize", measure);
      classes.disconnect();
      appearance.disconnect();
    };
  }, [identity]);
  return (
    <div className="service-overview-heading" ref={heading}>
      <div className="service-overview-title-row">
        <h2 aria-label={title}>
          {icon}
          {title}
        </h2>
        {identityBeforeStatus}
        {status && (
          <span
            className={
              "service-status-dot " +
              (tone === "accent" ? "accent" : tone === "fair" ? "fair" : "poor")
            }
            role="img"
            aria-label={title + "：" + status}
            title={status}
          />
        )}
      </div>
      {!identityBeforeStatus && <div className="service-overview-identity-row">
        <div className="service-overview-identity">
          {identity || <span className="muted">—</span>}
        </div>
        {controls && (
          <div className="service-overview-pagination">{controls}</div>
        )}
      </div>}
    </div>
  );
}
function SummaryMetric({
  label,
  icon: Icon,
  tone,
  value,
  percent,
  metricKey,
  slot,
}: {
  slot?: number;
  label: string;
  icon: React.ComponentType<{ size?: number; className?: string }>;
  tone: string;
  value: ReactNode;
  percent?: number | null;
  metricKey?: string;
}) {
  return (
    <div
      className={"summary-metric metric-" + tone}
      role="group"
      aria-label={label}
      data-summary-metric={metricKey}
      data-summary-slot={slot}
      style={slot == null ? undefined : { order: slot }}
    >
      {percent !== undefined && <span className="summary-disk-fill" aria-hidden="true" />}
      {percent !== undefined && (
        <svg
          className="summary-percent-ring"
          viewBox="0 0 100 100"
          aria-hidden="true"
        >
          <circle className="summary-ring-track" cx="50" cy="50" r="48" />
          {percent != null && (
            <circle
              cx="50"
              cy="50"
              r="48"
              pathLength="100"
              strokeDasharray={`${Math.min(100, Math.max(0, percent))} 100`}
              transform="rotate(-90 50 50)"
            />
          )}
        </svg>
      )}
      <span className="summary-metric-label">
        <Icon size={16} className={"metric-" + tone} />
        {label}
      </span>
      <strong className={"metric-" + tone} title={typeof value==="string"||typeof value==="number"?String(value):undefined}>{value}</strong>
    </div>
  );
}
function wireGuardOverviewLatency(row: Dict, policy: Dict | null, series: Dict) {
  if (policy?.enabled !== true) return undefined;
  const targets = record(policy.peer_targets);
  const monitored = list(row.peers).flatMap(peer => {
    const key = `${row.name}|${peer.public_key}`;
    const target = record(targets[key]);
    return !peer.disabled && target.enabled === true && target.target
      ? [`wg:${key}|${target.target}|icmp`]
      : [];
  });
  if (monitored.length !== 1) return undefined;
  return list(series[monitored[0]]).at(-1)?.latency;
}

function SummaryMetrics({
  rows,
  count,
  latency,
  paused = false,
  compact = false,
  order = SERVICE_METRICS,
}: {
  order?: string[];
  rows: Dict[];
  count: unknown;
  latency: unknown;
  paused?: boolean;
  compact?: boolean;
}) {
  const valid = rows.filter((r) => r.available && r.rate_valid !== false);
  const sum = (key: string) =>
    valid.length ? valid.reduce((n, r) => n + Number(r[key] || 0), 0) : null;
  return (
    <div className={"service-metric-grid" + (paused ? " summary-muted" : "")}>
      <SummaryMetric
        metricKey="upload"
        slot={order.indexOf("upload")}
        label="上传"
        icon={ArrowUp}
        tone="orange"
        value={formatRate(sum("upload_bps"))}
      />
      <SummaryMetric
        metricKey="download"
        slot={order.indexOf("download")}
        label="下载"
        icon={ArrowDown}
        tone="green"
        value={formatRate(sum("download_bps"))}
      />
      <SummaryMetric
        metricKey="latency"
        slot={order.indexOf("latency")}
        label="延迟"
        icon={TrueLatencyIcon}
        tone="blue"
        value={paused ? "—" : delay(latency)}
      />
      <SummaryMetric
        metricKey="connections"
        slot={order.indexOf("connections")}
        label={compact ? "连接数" : "活动连接数"}
        icon={ConnectionIcon}
        tone="purple"
        value={count == null ? "—" : String(count)}
      />
    </div>
  );
}
export function ServiceOverviewCards({
  state,
  cards,
  wireguard: wg,
  interfaceCount,
}: {
  state: State;
  cards: string[];
  wireguard: ReturnType<typeof useResource<Dict>>;
  interfaceCount: number;
}) {
  const monitorLink = (module: string, label: string) => {
    const enabled = module === "host" || !!state.components[module as keyof typeof state.components];
    const open=()=>{if(enabled)window.dispatchEvent(new CustomEvent("foxray:open-monitor",{detail:{module}}))};
    return {
      role: enabled ? "link" : undefined,
      tabIndex: enabled ? 0 : undefined,
      "aria-label": enabled ? "打开"+label+"监控" : undefined,
      "data-monitor-link": enabled ? module : undefined,
      onClick:(event:MouseEvent<HTMLElement>)=>{
        if(event.defaultPrevented || event.button!==0 || window.getSelection()?.toString())return;
        const target=event.target as Element;
        const control=target.closest('a,button,input,select,textarea,summary,[role="button"],[role="link"],[role="combobox"],[contenteditable="true"]');
        if(control && control!==event.currentTarget)return;
        open();
      },
      onKeyDown:(event:KeyboardEvent<HTMLElement>)=>{
        if(event.target===event.currentTarget && event.key==="Enter"){event.preventDefault();open()}
      },
    };
  };
  const system = useResource<Dict>("/api/system", 2000, cards.includes("service-host")),
    traffic = useResource<Dict>("/api/traffic", 2000),
    warp = useResource<Dict>("/api/warp", 15000),
    services = useResource<Dict>("/api/services", 15000);
  const wgDelay = useResource<Dict>(
      "/api/latency-history?module=wireguard&kind=icmp&hours=1",
      15000,
    );
  const wgICMP = useResource<Dict>("/api/wireguard/monitor-policy", 15000, cards.includes("service-wireguard"));
  const moduleOn = (m: string) =>
    record(record(state.monitoring_items)._modules)[m] !== false;
  const current = record(system.data?.current),
    hostOn = moduleOn("host") && record(system.data?.policy).enabled !== false,
    hostSummary = hostMetrics(system.data || {});
  const hostItems = record(record(state.monitoring_items).host);
  const connections = record(state.connection_monitor),
    warpPeer = warpEndpoint(warp.data),
    rows = list(traffic.data?.items),
    xrayNode = state.nodes.find((n) => n.active),
    warpNode = state.nodes.find((n) => n.id === "warp");
  const allInterfaces = list(wg.data?.items),
    activeInterfaceCount = allInterfaces.filter((row) => row.active).length,
    preferredInterfaces = record(state.manager_settings.presentation)
      .services_wireguard_interfaces as string[] | undefined,
    interfaces = preferredInterfaces?.length
      ? preferredInterfaces
          .concat(
            allInterfaces
              .map((r) => String(r.name))
              .filter((n) => !preferredInterfaces.includes(n)),
          )
          .flatMap((name) => allInterfaces.filter((row) => row.name === name))
          .slice(0, interfaceCount)
      : allInterfaces.slice(0, interfaceCount),
    wgOn = moduleOn("wireguard") && !!state.components.wireguard;
  const hostStatus = !moduleOn("host")
    ? "监控已关闭"
    : !hostOn
      ? "采集已暂停"
      : system.error || current.supported === false
        ? "数据不可用"
        : !system.data
          ? "读取中"
          : "采集中";
  const hostOrder = (record(state.manager_settings.presentation)
    .services_host_order as string[]) || ["cpu", "load", "memory", "root"];
  const presentation = record(state.manager_settings.presentation);
  const cardStyle = (module: string) => {
    const style = serviceStyle(presentation, module);
    return ` service-style-${style}` + (style.startsWith("radial-") && style !== "radial-diamond"
      ? " service-style-radial-diamond" : "");
  };
  const splitWireGuard = splitWireGuardCards(presentation) && interfaces.length > 0;
  return (
    <>
      {cards.includes("service-host") && (
        <Panel
          {...monitorLink("host","服务器")}
          className={
            "overview-summary-card service-host service-overview-card summary-v417" +
            cardStyle("host")
          }
        >
          <SummaryHeader
            title="服务器"
            icon={<ServerIcon size={20} />}
            status={hostStatus}
            tone={hostStatus === "采集中" ? "accent" : "muted"}
            identity={uptime(current.uptime_seconds)}
          />
          <div
            className={
              "service-overview-surface" + (!hostOn ? " summary-muted" : "")
            }
          >
            <div className="service-metric-grid">
              {([
                ["cpu", Cpu, "blue"],
                ["load", Activity, "purple"],
                ["memory", MemoryStick, "green"],
                ["root", HardDrive, "orange"],
              ] as const).map(([key, icon, tone]) => hostItems[key] !== false && (
                <SummaryMetric key={key} metricKey={key} slot={hostOrder.indexOf(key)}
                  icon={icon} tone={tone} label={hostSummary[key].label}
                  percent={hostOn ? hostSummary[key].percent : null}
                  value={hostOn ? hostSummary[key].value : "—"} />
              ))}
            </div>
          </div>
          <ErrorLine error={system.error} />
        </Panel>
      )}
      {(
        [
          ["xray", "Xray"],
          ["warp", "WARP"],
        ] as const
      )
        .filter(([m]) => cards.includes("service-" + m))
        .map(([module, title]) => {
          const service = record(record(services.data?.services)[module]),
            serviceState = String(service.state || ""),
            node = module === "xray" ? xrayNode : warpNode,
            summary = record(connections[module]);
          let status = "",
            name = "",
            suffix = "";
          if (!state.components[module]) status = "未启用";
          else if (!moduleOn(module)) status = "监控已关闭";
          else if (services.error) status = "服务状态不可用";
          else if (!services.data) status = "读取中";
          else if (
            ["inactive", "failed", "deactivating", "dead"].includes(
              serviceState,
            )
          )
            status = "服务已停止";
          else if (serviceState !== "active")
            status = serviceState === "activating" ? "启动中" : "服务状态未知";
          else if (module === "warp" && !warp.data)
            status = warp.error ? "隧道状态不可用" : "读取中";
          else if (module === "warp" && !warp.data?.connected)
            status = "隧道未连接";
          else if (module === "xray" && !state.proxy.enabled)
            status = "代理未启用";
          else {
            status = module === "xray" ? "运行中" : "已连接";
            name =
              module === "xray"
                ? node?.name || "系统直连"
                : warpPeer.configured || !warpPeer.value ? "端点待确认" : warpPeer.value;
            if (name) suffix = module === "xray" ? "当前出口" : "当前端点";
          }
          const paused = !suffix;
          const serviceRows = !paused
            ? rows.filter((r) =>
                module === "warp"
                  ? r.id === "warp"
                  : r.id !== "warp" && !String(r.id).startsWith("wg:"),
              )
            : [];
          return (
            <Panel
              {...monitorLink(module,title)}
              key={module}
              className={
                "overview-summary-card service-overview-card summary-v417 service-" +
                module +
                cardStyle(module)
              }
            >
              <SummaryHeader
                title={title}
                icon={<ProductIcon product={module} size={20} />}
                status={status}
                tone={paused ? "muted" : "accent"}
                identityBeforeStatus={
                  <div className="service-connection-identity">
                    {suffix && (
                      <>
                        <span className={module === "warp" ? "warp-peer-label" : undefined}>{suffix}</span>
                        <span aria-hidden="true">·</span>
                        <span className="service-connection-endpoint" title={module === "warp" && warpPeer.hint ? name + " · " + warpPeer.hint : name}>{name}</span>
                        <span aria-hidden="true">·</span>
                      </>
                    )}
                    <ConnectedTime
                      since={module === "xray" ? state.state.active_since : Number(warp.data?.connected_since || 0)}
                      connected={module === "xray" ? !!suffix : !!warp.data?.connected}
                      observed={module === "warp" && warp.data?.connection_time_source === "observed"}
                      allowCompact={module === "warp"}
                    />
                  </div>
                }
              />
              <div className="service-overview-surface">
                <SummaryMetrics
                  order={
                    (presentation[
                      "services_" + module + "_order"
                    ] as string[]) || SERVICE_METRICS
                  }
                  rows={serviceRows}
                  count={!paused && summary.available ? summary.count : null}
                  latency={!paused && (module !== "warp" || record(record(state.monitoring_items).warp).latency !== false)
                    ? node?.metrics.latency_ms : undefined}
                  paused={paused}
                />
              </div>
              <ErrorLine
                error={module === "warp" ? warp.error : traffic.error}
              />
            </Panel>
          );
        })}
      {cards.includes("service-wireguard") && splitWireGuard && interfaces.map((row, index) => {
        const name = String(row.name);
        const id = "wg:" + name;
        const peer = record(record(record(connections.wireguard).nodes)[id]);
        const ready = wgOn && !!row.active;
        const peers = list(row.peers);
        const enabledPeers = peers.filter(peer => !peer.disabled);
        const latestPeer = row.active ? enabledPeers.reduce<Dict | undefined>((latest, peer) => {
          const handshake = Number(peer.handshake);
          return Number.isFinite(handshake) && handshake > Number(latest?.handshake || 0) ? peer : latest;
        }, undefined) : undefined;
        const endpointPeer = latestPeer ?? (enabledPeers.length === 1 ? enabledPeers[0] : undefined);
        const peerNumber = endpointPeer ? peers.indexOf(endpointPeer) + 1 : 0;
        const endpoint = String(endpointPeer?.endpoint || "");
        const handshake = latestPeer ? new Date(Number(latestPeer.handshake) * 1000) : null;
        return (
          <Panel
            {...monitorLink("wireguard", name)}
            key={id}
            data-interface-name={name}
            data-wg-anchor={index === 0 || undefined}
            className={"overview-summary-card service-overview-card summary-v417 service-wireguard-interface" +
              cardStyle("wireguard")}
          >
            <SummaryHeader
              title={name}
              icon={<ProductIcon product="wireguard" size={20} />}
              status={!wgOn ? "监控已关闭" : ready ? "接口已启动" : "接口已停止"}
              tone={ready ? "accent" : "muted"}
              identityBeforeStatus={
                <div className="service-connection-identity">
                  {peerNumber > 0 && <span>Peer {peerNumber}</span>}
                  {peerNumber > 0 && endpoint && endpoint !== "(none)" && (
                    <>
                      <span aria-hidden="true">·</span>
                      <span className="service-connection-endpoint" title={`Endpoint ${endpoint}`}>{endpoint}</span>
                    </>
                  )}
                  {peerNumber > 0 && <span aria-hidden="true">·</span>}
                  {handshake ? (
                    <time dateTime={handshake.toISOString()} title={`最近握手 ${handshake.toLocaleString()}`}>
                      最近握手 {handshake.toLocaleTimeString()}
                    </time>
                  ) : <span>{row.active ? "尚未握手" : "未连接"}</span>}
                </div>
              }
            />
            <div className="service-overview-surface">
              <SummaryMetrics
                order={wireguardMetricOrder(presentation, name)}
                rows={ready ? rows.filter(row => row.id === id) : []}
                count={ready && record(connections.wireguard).available ? (peer.count ?? 0) : null}
                latency={ready ? wireGuardOverviewLatency(row, wgICMP.data, record(wgDelay.data?.series)) : undefined}
                paused={!ready}
              />
            </div>
            {index === 0 && <ErrorLine error={wg.error || wgDelay.error} />}
          </Panel>
        );
      })}
      {cards.includes("service-wireguard") && !splitWireGuard && (
        <Panel
          {...monitorLink("wireguard","WireGuard")}
          className={
            "overview-summary-card service-overview-card summary-v417 service-wireguard" +
            cardStyle("wireguard") +
            " wg-circle-" +
            wireguardNameStyle(state.manager_settings.presentation)
          }
        >
          <SummaryHeader
            title="WireGuard"
            icon={<ProductIcon product="wireguard" size={20} />}
            status={
              !state.components.wireguard
                ? "未启用"
                : wg.error
                  ? "接口状态不可用"
                  : !wg.data
                    ? "读取中"
                    : !allInterfaces.length
                      ? "暂无接口"
                      : activeInterfaceCount === allInterfaces.length
                        ? "全部正常"
                        : activeInterfaceCount > 0
                          ? "部分正常"
                          : "全部故障"
            }
            tone={
              state.components.wireguard &&
              !wg.error &&
              activeInterfaceCount > 0
                ? activeInterfaceCount === allInterfaces.length
                  ? "accent"
                  : "fair"
                : "muted"
            }
            identity={wg.data ? `总数 / 已连接：${allInterfaces.length} / ${activeInterfaceCount} · 显示 ${interfaces.length}个` : undefined}
          />
          <div className="service-overview-surface service-tunnel-list">
            {interfaces.length ? (
              interfaces.map((row) => {
                const id = "wg:" + row.name,
                  node = record(
                    record(record(connections.wireguard).nodes)[id],
                  ),
                  ready = wgOn && !!row.active;
                return (
                  <div
                    role="group"
                    aria-label={String(row.name) + " 接口指标"}
                    className={
                      "service-tunnel-row" +
                      (!row.active ? " disconnected" : "")
                    }
                    key={id}
                    data-interface-name={String(row.name)}
                    style={
                      {
                        "--tunnel-tone":
                          row.name === "wg-home"
                            ? "var(--accent)"
                            : row.name === "wg-zstack"
                              ? "var(--metric-orange)"
                              : interfaces.some(
                                    (item) => item.name === "wg-home",
                                  )
                                ? "var(--metric-orange)"
                                : interfaces.some(
                                      (item) => item.name === "wg-zstack",
                                    )
                                  ? "var(--accent)"
                                  : interfaces.indexOf(row) === 0
                                    ? "var(--accent)"
                                    : "var(--metric-orange)",
                      } as React.CSSProperties
                    }
                  >
                    <div className="service-tunnel-heading">
                      <button
                        type="button"
                        className="service-interface-link"
                        onClick={() =>
                          window.dispatchEvent(
                            new CustomEvent("foxray:navigate", {
                              detail: "wireguard",
                            }),
                          )
                        }
                        title={String(row.name) + " · 打开 WireGuard 接口管理"}
                      >
                        <span className="service-interface-name">
                          {String(row.name)}
                        </span>
                        <span
                          className={
                            "interface-status-dot " +
                            (row.active ? "connected" : "disconnected")
                          }
                          role="img"
                          aria-label={row.active ? "接口已启动" : "接口已停止"}
                        />
                      </button>
                    </div>
                    <SummaryMetrics
                      order={wireguardMetricOrder(presentation, String(row.name))}
                      rows={ready ? rows.filter((r) => r.id === id) : []}
                      count={
                        ready && record(connections.wireguard).available
                          ? (node.count ?? 0)
                          : null
                      }
                      latency={ready ? wireGuardOverviewLatency(row, wgICMP.data, record(wgDelay.data?.series)) : undefined}
                      paused={!ready}
                      compact
                    />
                  </div>
                );
              })
            ) : (
              <p className="muted service-empty">
                {wg.data ? "暂无接口" : "正在读取接口…"}
              </p>
            )}
          </div>
          <ErrorLine error={wg.error || wgDelay.error} />
        </Panel>
      )}
    </>
  );
}
