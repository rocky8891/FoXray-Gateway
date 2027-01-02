import { DnatIcon } from "./dnat_icon";
import { AllFirewallRulesIcon } from "./all_firewall_rules_icon";
import { CrossZoneIcon } from "./cross_zone_icon";
import { AdoptIcon } from "./action_icons";
import { FirewallIcon, UnknownRulesIcon } from "./firewall_icons";
import { DoneIcon, LoadMoreIcon, PreviewIcon } from "./action_icons";
import {
  DetailsIcon,
  SpeedTestIcon,
  ProbeIcon,
  UpdateIcon,
  SelectAllIcon,
} from "./action_icons";
import { SortIcon } from "./resource_controls";
import { AppearanceIcon } from "./appearance_icon";
import {
  AllNodesIcon,
  OperationIcon,
  DiagnosticLogIcon,
  DetectionLogIcon,
  SwitchLogIcon,
} from "./log_icons";
import {
  HelpCenterIcon,
  InterfaceProtectionIcon,
  PathProbeIcon,
  TrueLatencyIcon,
  AdvancedRulesIcon,
  ServiceManagementIcon,
  NodeManagementIcon,
  NetworkGlobeIcon,
  IPRulesIcon,
  ServerIcon,
  GlobalSettingsIcon,
  SettingsIcon,
  ManagementToolsIcon,
  ProxyModeIcon,
  ProxyLinkIcon,
  ProxyStatusIcon,
  ProxySplitIcon,
  ProxyDirectIcon,
  NodeDetectionIcon,
  AutoSwitchIcon,
} from "./requirement_icons";
import { KomariIcon } from "./komari_icon";
import {
  MonitoringIcon,
  CandidateEndpointIcon,
  DnsIcon,
  RoutingIcon,
  PolicyRoutingIcon,
} from "./note_icons";
import { FirewallDiagnosisIcon } from "./firewall_feature_icons";
import { ZonePolicyIcon } from "./workspace_icons";
import { DiagnosticIcon } from "./diagnostic_icon";
import { NetworkInterfaceIcon } from "./network_interface_icon";
import { HomeIcon } from "./home_icon";
import { ConnectionIcon, GatewayIcon } from "./monitor_icons";
import { SnatIcon } from "./snat_icon";
import {
  ProxyAdvancedIcon,
  SystemDNSIcon,
  ExtraDNSRulesIcon,
  DomainProtocolIcon,
  DNSConfigIcon,
  BackupIcon,
} from "./proxy_settings_icons";
import { ProductIcon, type Product } from "./product_icons";
import {
  ArrowUp,
  ArrowDown,
  ListOrdered,
  ArrowLeft,
  X,
  CircleCheck,
  CircleMinus,
  CirclePause,
  Cpu,
  MemoryStick,
  Activity,
  Repeat2,
  Waypoints,
  Timer,
  SlidersHorizontal,
  ChartNoAxesCombined,
  ArrowLeftRight,
  Cable,
  CirclePlay,
  LayoutGrid,
  List,
  Route,
  EthernetPort,
  ShieldCheck,
  LockKeyhole,
  Undo2,
  Unplug,
  Archive,
  ArrowDownToLine,
  ArrowUpDown,
  BookOpen,
  Boxes,
  Check,
  Clock3,
  History,
  Copy,
  Database,
  Download,
  FileText,
  FolderOpen,
  Gauge,
  Globe,
  HardDrive,
  Info,
  Layers,
  ListFilter,
  Network,
  Pencil,
  Play,
  Plus,
  Power,
  Radio,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  Server,
  Shield,
  Square,
  Trash2,
  Upload,
  type LucideIcon,
} from "lucide-react";
const definitions: [RegExp, LucideIcon][] = [
  [/^高级设置$/, ProxyAdvancedIcon as LucideIcon],
  [/^系统\s?DNS$/, SystemDNSIcon as LucideIcon],
  [/^额外\s?DNS\s?转发规则$/, ExtraDNSRulesIcon as LucideIcon],
  [/^域名识别与协议$/, DomainProtocolIcon as LucideIcon],
  [/^DNS\s?配置$|^DNS\s?改写/, DNSConfigIcon as LucideIcon],
  [/^分流配置$/, SettingsIcon as LucideIcon],
  [/^代理分流$|^代理实时/, ProxyModeIcon as LucideIcon],
  [/^连接记录$/, ConnectionIcon as LucideIcon],
  [/^历史连接明细$/, History],
  [/^流量$/, ChartNoAxesCombined],
  [/管理归属|管理来源|管理\s*Peer/, ManagementToolsIcon as LucideIcon],
  [/纳管/, AdoptIcon as LucideIcon],
  [/^完成$/, DoneIcon as LucideIcon],
  [/加载更多|加载更早|显示更多/, LoadMoreIcon as LucideIcon],
  [/编辑/, Pencil],
  [/^开启/, CircleCheck],
  [/^关闭/, CircleMinus],
  [/预览/, PreviewIcon as LucideIcon],
  [/^全选$|^取消全选$/, SelectAllIcon as LucideIcon],
  [/详情/, DetailsIcon as LucideIcon],
  [/测速|检测速度/, SpeedTestIcon as LucideIcon],
  [/^检测$|检测延迟/, ProbeIcon as LucideIcon],
  [/^更新$|一键更新|升级|应用更新/, UpdateIcon as LucideIcon],
  [/全部节点/, AllNodesIcon as LucideIcon],
  [/^全局$|^全局设置$/, GlobalSettingsIcon as LucideIcon],
  [/^服务管理$|FoXray 服务管理/, ServiceManagementIcon as LucideIcon],
  [/节点管理/, NodeManagementIcon as LucideIcon],
  [/^网络$|^网络管理$/, NetworkGlobeIcon as LucideIcon],
  [/^IP(?:\s?规则|地址|\s|$)/, IPRulesIcon as LucideIcon],
  [/未知规则/, UnknownRulesIcon as LucideIcon],
  [/防火墙/, FirewallIcon as LucideIcon],
  [/高级规则/, AdvancedRulesIcon as LucideIcon],
  [/^服务器/, ServerIcon as LucideIcon],
  [/^分流$|接管与分流/, ProxySplitIcon as LucideIcon],
  [/^直连$|接管排除/, ProxyDirectIcon as LucideIcon],
  [/^前往代理$/, ProxyLinkIcon as LucideIcon],
  [/^代理状态$/, ProxyStatusIcon as LucideIcon],
  [/^代理$|代理模式|出口选择/, ProxyModeIcon as LucideIcon],
  [/节点检测/, NodeDetectionIcon as LucideIcon],
  [/自动切换/, AutoSwitchIcon as LucideIcon],
  [/真连接|^延迟$/, TrueLatencyIcon as LucideIcon],

  [/^Komari/i, KomariIcon as LucideIcon],
  [/主页/, HomeIcon as LucideIcon],
  [/^接口$|网络接口/, NetworkInterfaceIcon as LucideIcon],
  [/^当前出口$/, GatewayIcon as LucideIcon],
  [/优先级/, ListOrdered],
  [/返回/, ArrowLeft],
  [/取消/, X],
  [/^全部$|^全局$/, Layers],
  [/^CPU/, Cpu],
  [/内存/, MemoryStick],
  [/平均负载/, Activity],
  [/重新执行|重试/, Repeat2],
  [/连接详情|连接监控/, ConnectionIcon as LucideIcon],
  [/IP & 域名/, Globe],
  [/^上一页$|^下一页$/, ArrowLeftRight],
  [/^上移$/, ArrowUp],
  [/^下移$/, ArrowDown],
  [/配置已同步/, CircleCheck],
  [/有未保存修改/, Pencil],
  [/^DNS/, DnsIcon as LucideIcon],
  [/活动连接|网络连接|连接数/, ConnectionIcon as LucideIcon],
  [/纳入管理|批量纳管/, ShieldCheck],
  [/^详情$|查看规则详情/, Info],
  [/^端口规则$/, EthernetPort],
  [/^IP 规则$/, Globe],
  [/^端口转发$/, ArrowLeftRight],
  [/^服务放行$/, ShieldCheck],
  [/^高级规则/, LockKeyhole],
  [/^策略路由/, PolicyRoutingIcon as LucideIcon],
  [/^路由/, RoutingIcon as LucideIcon],
  [/^候选端点$/, CandidateEndpointIcon as LucideIcon],
  [/^端点列表$/, List],
  [/^操作$|操作日志/, OperationIcon as LucideIcon],
  [/检测日志/, DetectionLogIcon as LucideIcon],
  [/切换日志/, SwitchLogIcon as LucideIcon],
  [/最近检测/, Timer],
  [/真连接|^延迟$/, Waypoints],
  [/配置与同步/, SlidersHorizontal],
  [/流量监控/, SlidersHorizontal],
  [/流量趋势/, ChartNoAxesCombined],

  [/放弃保存|放弃修改/, Undo2],
  [/断开/, Unplug],
  [/代理模式|分流模式/, Route],
  [/自动切换|切换模式|^切换$/, ArrowLeftRight],
  [/入口直连/, Cable],
  [/诊断/, DiagnosticIcon as LucideIcon],

  [/^激活$/, CirclePlay],
  [/^配置$/, SettingsIcon as LucideIcon],
  [/^宫格$/, LayoutGrid],
  [/布局/, LayoutGrid],
  [/^列表$/, List],
  [/^更新$|更新订阅/, RefreshCw],
  [/检查.*更新|检查更新|刷新|重新发现/, RefreshCw],
  [/一键更新|升级|应用更新/, ArrowDownToLine],
  [/更新日志|使用手册|说明/, BookOpen],
  [/启用/, CircleCheck],
  [/停用/, CircleMinus],
  [/停止更新/, CirclePause],
  [/自启|代理状态|代理模式|启用|停用|关闭代理/, Power],
  [/^启动|连接隧道/, Play],
  [/^停止|断开/, Square],
  [/^重启/, RotateCcw],
  [/删除|清理/, Trash2],
  [/新增|添加/, Plus],
  [/编辑|配置规则集/, Pencil],
  [/保存|应用$/, Save],
  [/放弃|恢复|回退|重置/, RotateCcw],
  [/导出|下载/, Download],
  [/导入|上传/, Upload],
  [/复制/, Copy],
  [/查看|选择文件/, FolderOpen],
  [/升序|降序|排序/, ArrowUpDown],
  [/测速|带宽/, Gauge],
  [/真连接|延迟|最近检测|检测地址/, Activity],
  [/ICMP|WireGuard|防火墙|规则/, Shield],
  [/WARP|隧道/, Radio],
  [/服务|服务器/, Server],
  [/流量|节点|Xray|出口|接口/, Network],
  [/采集|刷新周期|刷新间隔/, Clock3],
  [/监控|运行概况/, MonitoringIcon as LucideIcon],
  [/日志/, FileText],
  [/备份/, BackupIcon as LucideIcon],
  [/归档/, Archive],
  [/磁盘|分区/, HardDrive],
  [/数据|存储/, Database],
  [/分组|订阅/, Layers],
  [/查询|搜索/, Search],
  [/筛选|协议|状态/, ListFilter],
  [/设置/, SettingsIcon as LucideIcon],
  [/功能模块/, Boxes],
  [/地址|域名|网络/, Globe],
  [/确认|完成/, Check],
  [/版本/, Info],
];
export function labelIcon(label: string, size = 16) {
  if (label === "帮助中心") return <HelpCenterIcon size={Math.max(size,18)}/>;
  if (label === "接口保护") return <InterfaceProtectionIcon size={size}/>;
  if (label === "域内规则") return <ZonePolicyIcon size={size}/>;
  if (/^(防火墙)?规则诊断$/.test(label)) return <FirewallDiagnosisIcon size={size}/>;
  if (/^(查看)?全部规则$/.test(label)) return <AllFirewallRulesIcon size={size}/>;
  if (label === "跨区域规则" || label === "域间规则") return <CrossZoneIcon size={size}/>;
  if (/升序|降序|排序/.test(label)) return <SortIcon size={size} />;
  if (label === "卡片外观") return <AppearanceIcon size={size} />;
  if (/路径探测|转发路径诊断/.test(label)) return <PathProbeIcon size={size} />;
  if (/服务管理/.test(label)) return <ServiceManagementIcon size={size} />;
  if (/活动连接|网络连接|连接数/.test(label))
    return <ConnectionIcon size={size} />;
  if (label === "DNAT") return <DnatIcon size={size} />;
  if (/^地址伪装$|^SNAT$/i.test(label)) return <SnatIcon size={size} />;
  if (/诊断日志/.test(label)) return <DiagnosticLogIcon size={size} />;
  const product: Product | undefined = /^FoXray/i.test(label)
    ? "foxray"
    : /^Xray/i.test(label)
      ? "xray"
      : /^WARP/i.test(label)
        ? "warp"
        : /^WireGuard/i.test(label)
          ? "wireguard"
          : undefined;
  if (product) return <ProductIcon product={product} size={size} />;
  const Icon = definitions.find(([pattern]) => pattern.test(label))?.[1];
  return Icon ? <Icon size={size} aria-hidden="true" /> : undefined;
}
