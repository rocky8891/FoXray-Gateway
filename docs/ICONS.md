# FoXray 图标目录

适用于 FoXray Gateway v1.0.6，与 [UI 设计规范](UI_DESIGN.md) 共同使用。预览由当前源码生成，包含全部命名自定义 SVG、四个产品变体和当前导入的 Lucide 图标。

新增需求先按语义、场景和组件名称查本表，优先复用用户指定图标。未包含合适图标时提示用户提供 SVG，收到后同步更新本目录。组件源码是图形唯一来源，不复制到业务页面。普通图标使用 currentColor；品牌标识、主题色盘和已有双色指标保留其特定色彩。

标题图标通常 20 px，按钮图标 16～18 px，图文间距 6 px；纯图标按钮必须提供可访问名称。文案自动匹配统一使用 labelIcon（frontend/src/ui_icons.tsx），专用语义优先于通用规则。

| 图形 | 组件／名称 | 用途与复用场景 | 源码 |
| --- | --- | --- | --- |
| ![AdoptIcon](icons/AdoptIcon.svg) | `AdoptIcon` | 纳管 | [frontend/src/action_icons.tsx:149](../frontend/src/action_icons.tsx#L149) |
| ![AdvancedRulesIcon](icons/AdvancedRulesIcon.svg) | `AdvancedRulesIcon` | 高级规则 | [frontend/src/requirement_icons.tsx:20](../frontend/src/requirement_icons.tsx#L20) |
| ![AllFirewallRulesIcon](icons/AllFirewallRulesIcon.svg) | `AllFirewallRulesIcon` | 全部防火墙规则 | [frontend/src/all_firewall_rules_icon.tsx:2](../frontend/src/all_firewall_rules_icon.tsx#L2) |
| ![AllNodesIcon](icons/AllNodesIcon.svg) | `AllNodesIcon` | 全部节点 | [frontend/src/log_icons.tsx:3](../frontend/src/log_icons.tsx#L3) |
| ![AppearanceIcon](icons/AppearanceIcon.svg) | `AppearanceIcon` | 外观与主题设置 | [frontend/src/appearance_icon.tsx:3](../frontend/src/appearance_icon.tsx#L3) |
| ![AutoSwitchIcon](icons/AutoSwitchIcon.svg) | `AutoSwitchIcon` | 自动切换 | [frontend/src/requirement_icons.tsx:164](../frontend/src/requirement_icons.tsx#L164) |
| ![CandidateEndpointIcon](icons/CandidateEndpointIcon.svg) | `CandidateEndpointIcon` | 候选端点 | [frontend/src/note_icons.tsx:18](../frontend/src/note_icons.tsx#L18) |
| ![BackupIcon](icons/BackupIcon.svg) | `BackupIcon` / `ConfigBackupIcon` | 备份、节点与订阅备份、配置备份，用户提供双层加号卡片 SVG | [frontend/src/proxy_settings_icons.tsx](../frontend/src/proxy_settings_icons.tsx) |
| ![ConnectionIcon](icons/ConnectionIcon.svg) | `ConnectionIcon` | 连接详情／连接监控；活动连接／网络连接／连接数 | [frontend/src/monitor_icons.tsx:3](../frontend/src/monitor_icons.tsx#L3) |
| ![CrossZoneIcon](icons/CrossZoneIcon.svg) | `CrossZoneIcon` | 跨区域转发 | [frontend/src/cross_zone_icon.tsx:2](../frontend/src/cross_zone_icon.tsx#L2) |
| ![DetailsIcon](icons/DetailsIcon.svg) | `DetailsIcon` | 详情 | [frontend/src/action_icons.tsx:19](../frontend/src/action_icons.tsx#L19) |
| ![DetectionLogIcon](icons/DetectionLogIcon.svg) | `DetectionLogIcon` | 检测日志 | [frontend/src/log_icons.tsx:48](../frontend/src/log_icons.tsx#L48) |
| ![DiagnosticIcon](icons/DiagnosticIcon.svg) | `DiagnosticIcon` | 诊断 | [frontend/src/diagnostic_icon.tsx:2](../frontend/src/diagnostic_icon.tsx#L2) |
| ![DiagnosticLogIcon](icons/DiagnosticLogIcon.svg) | `DiagnosticLogIcon` | 诊断日志 | [frontend/src/log_icons.tsx:33](../frontend/src/log_icons.tsx#L33) |
| ![DnatIcon](icons/DnatIcon.svg) | `DnatIcon` | DNAT 目标地址转换、端口转发 | [frontend/src/dnat_icon.tsx:1](../frontend/src/dnat_icon.tsx#L1) |
| ![DnsIcon](icons/DnsIcon.svg) | `DnsIcon` | DNS | [frontend/src/note_icons.tsx:32](../frontend/src/note_icons.tsx#L32) |
| ![DNSConfigIcon](icons/DNSConfigIcon.svg) | `DNSConfigIcon` | DNS配置、DNS 改写（地球与编辑笔单色线条 SVG） | [frontend/src/proxy_settings_icons.tsx](../frontend/src/proxy_settings_icons.tsx) |
| ![ProxyAdvancedIcon](icons/ProxyAdvancedIcon.svg) | `ProxyAdvancedIcon` | 高级设置，用户提供双齿轮 SVG | [frontend/src/proxy_settings_icons.tsx](../frontend/src/proxy_settings_icons.tsx) |
| ![SystemDNSIcon](icons/SystemDNSIcon.svg) | `SystemDNSIcon` | 系统 DNS，用户提供 OS 显示器 SVG | [frontend/src/proxy_settings_icons.tsx](../frontend/src/proxy_settings_icons.tsx) |
| ![ExtraDNSRulesIcon](icons/ExtraDNSRulesIcon.svg) | `ExtraDNSRulesIcon` | 额外 DNS 转发规则，用户提供圆环三点 SVG | [frontend/src/proxy_settings_icons.tsx](../frontend/src/proxy_settings_icons.tsx) |
| ![DomainProtocolIcon](icons/DomainProtocolIcon.svg) | `DomainProtocolIcon` | 域名识别与协议，用户提供 WWW 地球 SVG | [frontend/src/proxy_settings_icons.tsx](../frontend/src/proxy_settings_icons.tsx) |
| ![DoneIcon](icons/DoneIcon.svg) | `DoneIcon` | 完成 | [frontend/src/action_icons.tsx:111](../frontend/src/action_icons.tsx#L111) |
| ![FirewallDiagnosisIcon](icons/FirewallDiagnosisIcon.svg) | `FirewallDiagnosisIcon` | 防火墙诊断 | [frontend/src/firewall_feature_icons.tsx:5](../frontend/src/firewall_feature_icons.tsx#L5) |
| ![FirewallIcon](icons/FirewallIcon.svg) | `FirewallIcon` | 防火墙 | [frontend/src/firewall_icons.tsx:3](../frontend/src/firewall_icons.tsx#L3) |
| ![FirewallManagerIcon](icons/FirewallManagerIcon.svg) | `FirewallManagerIcon` | 防火墙管理工具 | [frontend/src/workspace_icons.tsx:4](../frontend/src/workspace_icons.tsx#L4) |
| ![FirewallOverviewIcon](icons/FirewallOverviewIcon.svg) | `FirewallOverviewIcon` | 防火墙规则概览 | [frontend/src/workspace_icons.tsx:17](../frontend/src/workspace_icons.tsx#L17) |
| ![GatewayIcon](icons/GatewayIcon.svg) | `GatewayIcon` | 当前出口 | [frontend/src/monitor_icons.tsx:48](../frontend/src/monitor_icons.tsx#L48) |
| ![GlobalSettingsIcon](icons/GlobalSettingsIcon.svg) | `GlobalSettingsIcon` | 全局／全局设置 | [frontend/src/requirement_icons.tsx:119](../frontend/src/requirement_icons.tsx#L119) |
| ![HelpCenterIcon](icons/HelpCenterIcon.svg) | `HelpCenterIcon` | 帮助中心 | [frontend/src/requirement_icons.tsx:326](../frontend/src/requirement_icons.tsx#L326) |
| ![HomeClockIcon](icons/HomeClockIcon.svg) | `HomeClockIcon` | 主页时钟 | [frontend/src/requirement_icons.tsx:290](../frontend/src/requirement_icons.tsx#L290) |
| ![HomeHeaderToggleIcon](icons/HomeHeaderToggleIcon.svg) | `HomeHeaderToggleIcon` | 主页工具栏／品牌标识 | [frontend/src/home_header.tsx:37](../frontend/src/home_header.tsx#L37) |
| ![HomeIcon](icons/HomeIcon.svg) | `HomeIcon` | 主页 | [frontend/src/home_icon.tsx:3](../frontend/src/home_icon.tsx#L3) |
| ![InterfaceProtectionIcon](icons/InterfaceProtectionIcon.svg) | `InterfaceProtectionIcon` | 网络接口保护 | [frontend/src/requirement_icons.tsx:322](../frontend/src/requirement_icons.tsx#L322) |
| ![IPRulesIcon](icons/IPRulesIcon.svg) | `IPRulesIcon` | IP 规则、IP 地址 | [frontend/src/requirement_icons.tsx:99](../frontend/src/requirement_icons.tsx#L99) |
| ![KomariIcon](icons/KomariIcon.svg) | `KomariIcon` | Komari | [frontend/src/komari_icon.tsx:3](../frontend/src/komari_icon.tsx#L3) |
| ![LinkReadyIcon](icons/LinkReadyIcon.svg) | `LinkReadyIcon` | 链路连通状态 | [frontend/src/workspace_icons.tsx:34](../frontend/src/workspace_icons.tsx#L34) |
| ![LoadMoreIcon](icons/LoadMoreIcon.svg) | `LoadMoreIcon` | 加载更多／加载更早／显示更多 | [frontend/src/action_icons.tsx:130](../frontend/src/action_icons.tsx#L130) |
| ![Lucide-Activity](icons/Lucide-Activity.svg) | `Lucide-Activity` | 平均负载；真连接／延迟／最近检测／检测地址 | [frontend/src/host.tsx:45](../frontend/src/host.tsx#L45) |
| ![Lucide-AlertCircle](icons/Lucide-AlertCircle.svg) | `Lucide-AlertCircle` | 错误与失败反馈 | [frontend/src/custom_rules.tsx:5](../frontend/src/custom_rules.tsx#L5) |
| ![Lucide-AlertTriangle](icons/Lucide-AlertTriangle.svg) | `Lucide-AlertTriangle` | 风险与警告反馈 | [frontend/src/network.tsx:16](../frontend/src/network.tsx#L16) |
| ![Lucide-Archive](icons/Lucide-Archive.svg) | `Lucide-Archive` | 归档 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-ArrowDown](icons/Lucide-ArrowDown.svg) | `Lucide-ArrowDown` | 下移 | [frontend/src/connections.tsx:9](../frontend/src/connections.tsx#L9) |
| ![Lucide-ArrowDownToLine](icons/Lucide-ArrowDownToLine.svg) | `Lucide-ArrowDownToLine` | 一键更新／升级／应用更新 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-ArrowLeft](icons/Lucide-ArrowLeft.svg) | `Lucide-ArrowLeft` | 返回 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-ArrowLeftRight](icons/Lucide-ArrowLeftRight.svg) | `Lucide-ArrowLeftRight` | 上一页／下一页；端口转发；自动切换／切换模式／切换 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-ArrowRight](icons/Lucide-ArrowRight.svg) | `Lucide-ArrowRight` | 下一步、向右 | [frontend/src/network.tsx:16](../frontend/src/network.tsx#L16) |
| ![Lucide-ArrowUp](icons/Lucide-ArrowUp.svg) | `Lucide-ArrowUp` | 上移 | [frontend/src/connections.tsx:9](../frontend/src/connections.tsx#L9) |
| ![Lucide-ArrowUpDown](icons/Lucide-ArrowUpDown.svg) | `Lucide-ArrowUpDown` | 升序／降序／排序 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Award](icons/Lucide-Award.svg) | `Lucide-Award` | 节点综合评分 | [frontend/src/nodes.tsx:46](../frontend/src/nodes.tsx#L46) |
| ![Lucide-BookOpen](icons/Lucide-BookOpen.svg) | `Lucide-BookOpen` | 更新日志／使用手册／说明 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Boxes](icons/Lucide-Boxes.svg) | `Lucide-Boxes` | 功能模块 | [frontend/src/modules.tsx:5](../frontend/src/modules.tsx#L5) |
| ![Lucide-Cable](icons/Lucide-Cable.svg) | `Lucide-Cable` | 入口直连 | [frontend/src/data_policy.tsx:3](../frontend/src/data_policy.tsx#L3) |
| ![Lucide-ChartNoAxesCombined](icons/Lucide-ChartNoAxesCombined.svg) | `Lucide-ChartNoAxesCombined` | 流量趋势 | [frontend/src/connections.tsx:9](../frontend/src/connections.tsx#L9) |
| ![Lucide-Check](icons/Lucide-Check.svg) | `Lucide-Check` | 确认／完成 | [frontend/src/service_theme_picker.tsx:14](../frontend/src/service_theme_picker.tsx#L14) |
| ![Lucide-CheckCircle2](icons/Lucide-CheckCircle2.svg) | `Lucide-CheckCircle2` | 诊断通过、任务成功 | [frontend/src/custom_rules.tsx:5](../frontend/src/custom_rules.tsx#L5) |
| ![Lucide-ChevronDown](icons/Lucide-ChevronDown.svg) | `Lucide-ChevronDown` | 下拉展开 | [frontend/src/firewall_service_select.tsx:3](../frontend/src/firewall_service_select.tsx#L3) |
| ![Lucide-ChevronLeft](icons/Lucide-ChevronLeft.svg) | `Lucide-ChevronLeft` | 上一页、向左 | [frontend/src/resource_controls.tsx:2](../frontend/src/resource_controls.tsx#L2) |
| ![Lucide-ChevronRight](icons/Lucide-ChevronRight.svg) | `Lucide-ChevronRight` | 下一页、向右展开 | [frontend/src/action_menu.tsx:9](../frontend/src/action_menu.tsx#L9) |
| ![Lucide-ChevronUp](icons/Lucide-ChevronUp.svg) | `Lucide-ChevronUp` | 向上滚动、收起 | [frontend/src/menu_scroll_area.tsx:2](../frontend/src/menu_scroll_area.tsx#L2) |
| ![Lucide-CircleAlert](icons/Lucide-CircleAlert.svg) | `Lucide-CircleAlert` | 诊断警告 | [frontend/src/diagnostic_result.tsx:7](../frontend/src/diagnostic_result.tsx#L7) |
| ![Lucide-CircleCheck](icons/Lucide-CircleCheck.svg) | `Lucide-CircleCheck` | 开启；配置已同步；启用 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-CircleDot](icons/Lucide-CircleDot.svg) | `Lucide-CircleDot` | 单选与当前项目状态 | [frontend/src/action_menu.tsx:9](../frontend/src/action_menu.tsx#L9) |
| ![Lucide-CircleMinus](icons/Lucide-CircleMinus.svg) | `Lucide-CircleMinus` | 关闭；停用 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-CirclePause](icons/Lucide-CirclePause.svg) | `Lucide-CirclePause` | 停止更新 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-CirclePlay](icons/Lucide-CirclePlay.svg) | `Lucide-CirclePlay` | 激活 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Clock](icons/Lucide-Clock.svg) | `Lucide-Clock` | 时间、连接时间范围 | [frontend/src/connections.tsx:9](../frontend/src/connections.tsx#L9) |
| ![Lucide-Clock3](icons/Lucide-Clock3.svg) | `Lucide-Clock3` | 采集／刷新周期／刷新间隔 | [frontend/src/traffic_window.tsx:2](../frontend/src/traffic_window.tsx#L2) |
| ![Lucide-Copy](icons/Lucide-Copy.svg) | `Lucide-Copy` | 复制 | [frontend/src/resource_controls.tsx:2](../frontend/src/resource_controls.tsx#L2) |
| ![Lucide-Cpu](icons/Lucide-Cpu.svg) | `Lucide-Cpu` | CPU | [frontend/src/host.tsx:45](../frontend/src/host.tsx#L45) |
| ![Lucide-Database](icons/Lucide-Database.svg) | `Lucide-Database` | 数据／存储 | [frontend/src/data_policy.tsx:3](../frontend/src/data_policy.tsx#L3) |
| ![Lucide-Download](icons/Lucide-Download.svg) | `Lucide-Download` | 导出／下载 | [frontend/src/config_backup.tsx:2](../frontend/src/config_backup.tsx#L2) |
| ![Lucide-EthernetPort](icons/Lucide-EthernetPort.svg) | `Lucide-EthernetPort` | 端口规则 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Eye](icons/Lucide-Eye.svg) | `Lucide-Eye` | 显示字段内容 | [frontend/src/management_security.tsx:7](../frontend/src/management_security.tsx#L7) |
| ![Lucide-EyeOff](icons/Lucide-EyeOff.svg) | `Lucide-EyeOff` | 隐藏字段内容 | [frontend/src/management_security.tsx:7](../frontend/src/management_security.tsx#L7) |
| ![Lucide-FileText](icons/Lucide-FileText.svg) | `Lucide-FileText` | 日志 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-FolderOpen](icons/Lucide-FolderOpen.svg) | `Lucide-FolderOpen` | 查看／选择文件 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Funnel](icons/Lucide-Funnel.svg) | `Lucide-Funnel` | 表格筛选 | [frontend/src/list_controls.tsx:12](../frontend/src/list_controls.tsx#L12) |
| ![Lucide-Gauge](icons/Lucide-Gauge.svg) | `Lucide-Gauge` | 测速／带宽 | [frontend/src/nodes.tsx:46](../frontend/src/nodes.tsx#L46) |
| ![Lucide-Globe](icons/Lucide-Globe.svg) | `Lucide-Globe` | IP & 域名；IP 规则；地址／域名／网络 | [frontend/src/custom_rules.tsx:5](../frontend/src/custom_rules.tsx#L5) |
| ![Lucide-GripVertical](icons/Lucide-GripVertical.svg) | `Lucide-GripVertical` | 拖动调整布局 | [frontend/src/layout_editor.tsx:2](../frontend/src/layout_editor.tsx#L2) |
| ![Lucide-HardDrive](icons/Lucide-HardDrive.svg) | `Lucide-HardDrive` | 磁盘／分区 | [frontend/src/host.tsx:45](../frontend/src/host.tsx#L45) |
| ![Lucide-Info](icons/Lucide-Info.svg) | `Lucide-Info` | 详情／查看规则详情；版本 | [frontend/src/ui.tsx:30](../frontend/src/ui.tsx#L30) |
| ![Lucide-Layers](icons/Lucide-Layers.svg) | `Lucide-Layers` | 全部／全局；分组／订阅 | [frontend/src/network_hub.tsx:13](../frontend/src/network_hub.tsx#L13) |
| ![Lucide-LayoutGrid](icons/Lucide-LayoutGrid.svg) | `Lucide-LayoutGrid` | 宫格；布局 | [frontend/src/host.tsx:46](../frontend/src/host.tsx#L46) |
| ![Lucide-List](icons/Lucide-List.svg) | `Lucide-List` | 端点列表；列表 | [frontend/src/connections.tsx:9](../frontend/src/connections.tsx#L9) |
| ![Lucide-ListChecks](icons/Lucide-ListChecks.svg) | `Lucide-ListChecks` | 策略路由列表 | [frontend/src/routing.tsx:5](../frontend/src/routing.tsx#L5) |
| ![Lucide-ListFilter](icons/Lucide-ListFilter.svg) | `Lucide-ListFilter` | 筛选／协议／状态 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-ListOrdered](icons/Lucide-ListOrdered.svg) | `Lucide-ListOrdered` | 优先级 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-ListTodo](icons/Lucide-ListTodo.svg) | `Lucide-ListTodo` | 任务列表 | [frontend/src/task_center.tsx:11](../frontend/src/task_center.tsx#L11) |
| ![Lucide-LoaderCircle](icons/Lucide-LoaderCircle.svg) | `Lucide-LoaderCircle` | 正在执行、加载 | [frontend/src/custom_rules.tsx:5](../frontend/src/custom_rules.tsx#L5) |
| ![Lucide-LockKeyhole](icons/Lucide-LockKeyhole.svg) | `Lucide-LockKeyhole` | 高级规则 | [frontend/src/management_security.tsx:7](../frontend/src/management_security.tsx#L7) |
| ![Lucide-LogOut](icons/Lucide-LogOut.svg) | `Lucide-LogOut` | 退出登录 | [frontend/src/management_security.tsx:7](../frontend/src/management_security.tsx#L7) |
| ![Lucide-MemoryStick](icons/Lucide-MemoryStick.svg) | `Lucide-MemoryStick` | 内存 | [frontend/src/host.tsx:45](../frontend/src/host.tsx#L45) |
| ![Lucide-Monitor](icons/Lucide-Monitor.svg) | `Lucide-Monitor` | 宿主机、监控界面 | [frontend/src/host.tsx:45](../frontend/src/host.tsx#L45) |
| ![Lucide-Moon](icons/Lucide-Moon.svg) | `Lucide-Moon` | 切换深色主题 | [frontend/src/main.tsx:27](../frontend/src/main.tsx#L27) |
| ![Lucide-MoreHorizontal](icons/Lucide-MoreHorizontal.svg) | `Lucide-MoreHorizontal` | 行内更多操作 | [frontend/src/action_menu.tsx:9](../frontend/src/action_menu.tsx#L9) |
| ![Lucide-Network](icons/Lucide-Network.svg) | `Lucide-Network` | 流量／节点／Xray／出口／接口 | [frontend/src/host.tsx:45](../frontend/src/host.tsx#L45) |
| ![Lucide-Pencil](icons/Lucide-Pencil.svg) | `Lucide-Pencil` | 编辑；有未保存修改；编辑／配置规则集 | [frontend/src/nodes.tsx:46](../frontend/src/nodes.tsx#L46) |
| ![Lucide-Pipette](icons/Lucide-Pipette.svg) | `Lucide-Pipette` | 选取颜色 | [frontend/src/color_input.tsx:3](../frontend/src/color_input.tsx#L3) |
| ![Lucide-Play](icons/Lucide-Play.svg) | `Lucide-Play` | 启动／连接隧道 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-PlugZap](icons/Lucide-PlugZap.svg) | `Lucide-PlugZap` | WARP 连接 | [frontend/src/warp.tsx:10](../frontend/src/warp.tsx#L10) |
| ![Lucide-Plus](icons/Lucide-Plus.svg) | `Lucide-Plus` | 新增／添加 | [frontend/src/cross_zone_rules.tsx:3](../frontend/src/cross_zone_rules.tsx#L3) |
| ![Lucide-Power](icons/Lucide-Power.svg) | `Lucide-Power` | 自启／代理状态／代理模式／启用／停用／关闭代理 | [frontend/src/firewall.tsx:17](../frontend/src/firewall.tsx#L17) |
| ![Lucide-Radio](icons/Lucide-Radio.svg) | `Lucide-Radio` | WARP／隧道 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-RefreshCw](icons/Lucide-RefreshCw.svg) | `Lucide-RefreshCw` | 更新／更新订阅；检查…更新／检查更新／刷新／重新发现 | [frontend/src/connections.tsx:9](../frontend/src/connections.tsx#L9) |
| ![Lucide-Repeat2](icons/Lucide-Repeat2.svg) | `Lucide-Repeat2` | 重新执行／重试 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-RotateCcw](icons/Lucide-RotateCcw.svg) | `Lucide-RotateCcw` | 重启；放弃／恢复／回退／重置 | [frontend/src/flow_chart.tsx:7](../frontend/src/flow_chart.tsx#L7) |
| ![Lucide-Route](icons/Lucide-Route.svg) | `Lucide-Route` | 代理模式／分流模式 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Save](icons/Lucide-Save.svg) | `Lucide-Save` | 保存／应用 | [frontend/src/nodes.tsx:46](../frontend/src/nodes.tsx#L46) |
| ![Lucide-Search](icons/Lucide-Search.svg) | `Lucide-Search` | 查询／搜索 | [frontend/src/adaptive_search.tsx:3](../frontend/src/adaptive_search.tsx#L3) |
| ![Lucide-Server](icons/Lucide-Server.svg) | `Lucide-Server` | 服务／服务器 | [frontend/src/data_policy.tsx:3](../frontend/src/data_policy.tsx#L3) |
| ![Lucide-Settings2](icons/Lucide-Settings2.svg) | `Lucide-Settings2` | 防火墙规则设置 | [frontend/src/firewall.tsx:17](../frontend/src/firewall.tsx#L17) |
| ![Lucide-Shield](icons/Lucide-Shield.svg) | `Lucide-Shield` | ICMP／WireGuard／防火墙／规则 | [frontend/src/management_security.tsx:7](../frontend/src/management_security.tsx#L7) |
| ![Lucide-ShieldCheck](icons/Lucide-ShieldCheck.svg) | `Lucide-ShieldCheck` | 纳入管理／批量纳管；服务放行 | [frontend/src/network.tsx:16](../frontend/src/network.tsx#L16) |
| ![Lucide-Sigma](icons/Lucide-Sigma.svg) | `Lucide-Sigma` | 流量汇总 | [frontend/src/traffic.tsx:18](../frontend/src/traffic.tsx#L18) |
| ![Lucide-SlidersHorizontal](icons/Lucide-SlidersHorizontal.svg) | `Lucide-SlidersHorizontal` | 配置与同步；流量监控 | [frontend/src/presentation_settings.tsx:28](../frontend/src/presentation_settings.tsx#L28) |
| ![Lucide-Square](icons/Lucide-Square.svg) | `Lucide-Square` | 停止／断开 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Sun](icons/Lucide-Sun.svg) | `Lucide-Sun` | 切换浅色主题 | [frontend/src/main.tsx:27](../frontend/src/main.tsx#L27) |
| ![Lucide-Table2](icons/Lucide-Table2.svg) | `Lucide-Table2` | 流量数据表 | [frontend/src/traffic.tsx:18](../frontend/src/traffic.tsx#L18) |
| ![Lucide-Timer](icons/Lucide-Timer.svg) | `Lucide-Timer` | 最近检测 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Trash2](icons/Lucide-Trash2.svg) | `Lucide-Trash2` | 删除／清理 | [frontend/src/firewall.tsx:17](../frontend/src/firewall.tsx#L17) |
| ![Lucide-Undo2](icons/Lucide-Undo2.svg) | `Lucide-Undo2` | 放弃保存／放弃修改 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Unplug](icons/Lucide-Unplug.svg) | `Lucide-Unplug` | 断开 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-Upload](icons/Lucide-Upload.svg) | `Lucide-Upload` | 导入／上传 | [frontend/src/ui_icons.tsx:61](../frontend/src/ui_icons.tsx#L61) |
| ![Lucide-UserCircle](icons/Lucide-UserCircle.svg) | `Lucide-UserCircle` | 当前登录账号 | [frontend/src/management_security.tsx:7](../frontend/src/management_security.tsx#L7) |
| ![Lucide-Users](icons/Lucide-Users.svg) | `Lucide-Users` | 账号管理 | [frontend/src/management_security.tsx:7](../frontend/src/management_security.tsx#L7) |
| ![Lucide-Waypoints](icons/Lucide-Waypoints.svg) | `Lucide-Waypoints` | 真连接／延迟 | [frontend/src/data_policy.tsx:3](../frontend/src/data_policy.tsx#L3) |
| ![Lucide-X](icons/Lucide-X.svg) | `Lucide-X` | 取消 | [frontend/src/custom_rules.tsx:5](../frontend/src/custom_rules.tsx#L5) |
| ![ManagementToolsIcon](icons/ManagementToolsIcon.svg) | `ManagementToolsIcon` | 管理归属／管理来源／管理 Peer | [frontend/src/requirement_icons.tsx:314](../frontend/src/requirement_icons.tsx#L314) |
| ![MonitoringIcon](icons/MonitoringIcon.svg) | `MonitoringIcon` | 监控／运行概况 | [frontend/src/note_icons.tsx:3](../frontend/src/note_icons.tsx#L3) |
| ![NetworkGlobeIcon](icons/NetworkGlobeIcon.svg) | `NetworkGlobeIcon` | 网络／网络管理 | [frontend/src/requirement_icons.tsx:80](../frontend/src/requirement_icons.tsx#L80) |
| ![NetworkInterfaceIcon](icons/NetworkInterfaceIcon.svg) | `NetworkInterfaceIcon` | 接口／网络接口 | [frontend/src/network_interface_icon.tsx:2](../frontend/src/network_interface_icon.tsx#L2) |
| ![NodeDetectionIcon](icons/NodeDetectionIcon.svg) | `NodeDetectionIcon` | 节点检测 | [frontend/src/requirement_icons.tsx:145](../frontend/src/requirement_icons.tsx#L145) |
| ![NodeManagementIcon](icons/NodeManagementIcon.svg) | `NodeManagementIcon` | 节点管理 | [frontend/src/requirement_icons.tsx:52](../frontend/src/requirement_icons.tsx#L52) |
| ![OperationIcon](icons/OperationIcon.svg) | `OperationIcon` | 操作／操作日志 | [frontend/src/log_icons.tsx:18](../frontend/src/log_icons.tsx#L18) |
| ![PageBackgroundIcon](icons/PageBackgroundIcon.svg) | `PageBackgroundIcon` | 页面背景 | [frontend/src/page_background.tsx:104](../frontend/src/page_background.tsx#L104) |
| ![PageDisplayRangeIcon](icons/PageDisplayRangeIcon.svg) | `PageDisplayRangeIcon` | 页面显示范围 | [frontend/src/requirement_icons.tsx:252](../frontend/src/requirement_icons.tsx#L252) |
| ![PathProbeIcon](icons/PathProbeIcon.svg) | `PathProbeIcon` | 转发路径诊断 | [frontend/src/requirement_icons.tsx:168](../frontend/src/requirement_icons.tsx#L168) |
| ![PolicyRoutingIcon](icons/PolicyRoutingIcon.svg) | `PolicyRoutingIcon` | 策略路由 | [frontend/src/note_icons.tsx:65](../frontend/src/note_icons.tsx#L65) |
| ![PreviewIcon](icons/PreviewIcon.svg) | `PreviewIcon` | 预览 | [frontend/src/action_icons.tsx:93](../frontend/src/action_icons.tsx#L93) |
| ![ProbeIcon](icons/ProbeIcon.svg) | `ProbeIcon` | 检测／检测延迟 | [frontend/src/action_icons.tsx:55](../frontend/src/action_icons.tsx#L55) |
| ![ProductIcon-foxray](icons/ProductIcon-foxray.svg) | `ProductIcon-foxray` | foxray 产品标识；通过 ProductIcon 的 product 参数复用 | [frontend/src/product_icons.tsx:3](../frontend/src/product_icons.tsx#L3) |
| ![ProductIcon-warp](icons/ProductIcon-warp.svg) | `ProductIcon-warp` | warp 产品标识；通过 ProductIcon 的 product 参数复用 | [frontend/src/product_icons.tsx:3](../frontend/src/product_icons.tsx#L3) |
| ![ProductIcon-wireguard](icons/ProductIcon-wireguard.svg) | `ProductIcon-wireguard` | wireguard 产品标识；通过 ProductIcon 的 product 参数复用 | [frontend/src/product_icons.tsx:3](../frontend/src/product_icons.tsx#L3) |
| ![ProductIcon-xray](icons/ProductIcon-xray.svg) | `ProductIcon-xray` | xray 产品标识；通过 ProductIcon 的 product 参数复用 | [frontend/src/product_icons.tsx:3](../frontend/src/product_icons.tsx#L3) |
| ![ProxyDirectIcon](icons/ProxyDirectIcon.svg) | `ProxyDirectIcon` | 直连 | [frontend/src/requirement_icons.tsx:336](../frontend/src/requirement_icons.tsx#L336) |
| ![ProxyLinkIcon](icons/ProxyLinkIcon.svg) | `ProxyLinkIcon` | 前往代理 | [frontend/src/requirement_icons.tsx:136](../frontend/src/requirement_icons.tsx#L136) |
| ![ProxyModeIcon](icons/ProxyModeIcon.svg) | `ProxyModeIcon` | 代理一级菜单、代理模式 | [frontend/src/requirement_icons.tsx:142](../frontend/src/requirement_icons.tsx#L142) |
| ![ProxySplitIcon](icons/ProxySplitIcon.svg) | `ProxySplitIcon` | 分流 | [frontend/src/requirement_icons.tsx:332](../frontend/src/requirement_icons.tsx#L332) |
| ![ProxyStatusIcon](icons/ProxyStatusIcon.svg) | `ProxyStatusIcon` | 代理状态 | [frontend/src/requirement_icons.tsx:160](../frontend/src/requirement_icons.tsx#L160) |
| ![RandomThemeIcon](icons/RandomThemeIcon.svg) | `RandomThemeIcon` | 随机主题 | [frontend/src/requirement_icons.tsx:202](../frontend/src/requirement_icons.tsx#L202) |
| ![ReadAllIcon](icons/ReadAllIcon.svg) | `ReadAllIcon` | 全部标为已读 | [frontend/src/read_state.tsx:6](../frontend/src/read_state.tsx#L6) |
| ![RestoreThemeIcon](icons/RestoreThemeIcon.svg) | `RestoreThemeIcon` | 恢复主题 | [frontend/src/requirement_icons.tsx:236](../frontend/src/requirement_icons.tsx#L236) |
| ![RoutingIcon](icons/RoutingIcon.svg) | `RoutingIcon` | 路由 | [frontend/src/note_icons.tsx:47](../frontend/src/note_icons.tsx#L47) |
| ![SelectAllIcon](icons/SelectAllIcon.svg) | `SelectAllIcon` | 全选／取消全选 | [frontend/src/action_icons.tsx:2](../frontend/src/action_icons.tsx#L2) |
| ![ServerIcon](icons/ServerIcon.svg) | `ServerIcon` | 服务器 | [frontend/src/requirement_icons.tsx:103](../frontend/src/requirement_icons.tsx#L103) |
| ![ServiceManagementIcon](icons/ServiceManagementIcon.svg) | `ServiceManagementIcon` | 服务管理／FoXray 服务管理 | [frontend/src/requirement_icons.tsx:35](../frontend/src/requirement_icons.tsx#L35) |
| ![ServiceOverviewIcon](icons/ServiceOverviewIcon.svg) | `ServiceOverviewIcon` | 服务总览 | [frontend/src/monitor_icons.tsx:21](../frontend/src/monitor_icons.tsx#L21) |
| ![SettingsIcon](icons/SettingsIcon.svg) | `SettingsIcon` | 配置；设置 | [frontend/src/requirement_icons.tsx:306](../frontend/src/requirement_icons.tsx#L306) |
| ![SnatIcon](icons/SnatIcon.svg) | `SnatIcon` | SNAT 源地址转换 | [frontend/src/snat_icon.tsx:2](../frontend/src/snat_icon.tsx#L2) |
| ![SortIcon](icons/SortIcon.svg) | `SortIcon` | 表格排序 | [frontend/src/resource_controls.tsx:4](../frontend/src/resource_controls.tsx#L4) |
| ![SpeedTestIcon](icons/SpeedTestIcon.svg) | `SpeedTestIcon` | 测速／检测速度 | [frontend/src/action_icons.tsx:37](../frontend/src/action_icons.tsx#L37) |
| ![SwitchLogIcon](icons/SwitchLogIcon.svg) | `SwitchLogIcon` | 切换日志 | [frontend/src/log_icons.tsx:65](../frontend/src/log_icons.tsx#L65) |
| ![ThemePaletteIcon](icons/ThemePaletteIcon.svg) | `ThemePaletteIcon` | 主题配色 | [frontend/src/monitor_icons.tsx:76](../frontend/src/monitor_icons.tsx#L76) |
| ![TrafficRangeIcon](icons/TrafficRangeIcon.svg) | `TrafficRangeIcon` | 流量统计范围 | [frontend/src/requirement_icons.tsx:186](../frontend/src/requirement_icons.tsx#L186) |
| ![TrueLatencyIcon](icons/TrueLatencyIcon.svg) | `TrueLatencyIcon` | 真连接／延迟 | [frontend/src/requirement_icons.tsx:4](../frontend/src/requirement_icons.tsx#L4) |
| ![UnknownRulesIcon](icons/UnknownRulesIcon.svg) | `UnknownRulesIcon` | 未知规则 | [frontend/src/firewall_icons.tsx:4](../frontend/src/firewall_icons.tsx#L4) |
| ![UpdateIcon](icons/UpdateIcon.svg) | `UpdateIcon` | 更新／一键更新／升级／应用更新 | [frontend/src/action_icons.tsx:74](../frontend/src/action_icons.tsx#L74) |
| ![ZoneOwnershipIcon](icons/ZoneOwnershipIcon.svg) | `ZoneOwnershipIcon` | 区域与流量归属 | [frontend/src/workspace_icons.tsx:10](../frontend/src/workspace_icons.tsx#L10) |
| ![ZonePolicyIcon](icons/ZonePolicyIcon.svg) | `ZonePolicyIcon` | 区域策略 | [frontend/src/workspace_icons.tsx:23](../frontend/src/workspace_icons.tsx#L23) |
| ![ZoneRulesIcon](icons/ZoneRulesIcon.svg) | `ZoneRulesIcon` | 区域规则 | [frontend/src/workspace_icons.tsx:27](../frontend/src/workspace_icons.tsx#L27) |
| ![ZoneSettingsIcon](icons/ZoneSettingsIcon.svg) | `ZoneSettingsIcon` | 区域设置 | [frontend/src/firewall_feature_icons.tsx:12](../frontend/src/firewall_feature_icons.tsx#L12) |

## 公共控件与静态标识

| 图形 | 名称与用途 | 复用入口 |
| --- | --- | --- |
| ![重置所有筛选](icons/ResetFilters.svg) | 重置所有筛选 | [frontend/src/list_controls.tsx](../frontend/src/list_controls.tsx)；复用原公共控件 |
| ![自动列宽](icons/AutomaticColumnWidth.svg) | 自动列宽 | [frontend/src/ui.tsx](../frontend/src/ui.tsx)；复用原公共控件 |
| ![表头升序指示](icons/SortAscending.svg) | 表头升序指示 | [frontend/src/list_controls.tsx](../frontend/src/list_controls.tsx)；复用原公共控件 |
| ![表头降序指示](icons/SortDescending.svg) | 表头降序指示 | [frontend/src/list_controls.tsx](../frontend/src/list_controls.tsx)；复用原公共控件 |
| ![FoXray 品牌标识](icons/foxray-icon.svg) | FoXray 品牌标识 | [静态资源](../frontend/public/foxray-icon.svg) |
| ![网关品牌渐变标识](icons/gateway-icon-spectrum.svg) | 网关品牌渐变标识 | [静态资源](../frontend/public/icons/gateway-icon-spectrum.svg) |
| ![网关旋转渐变标识](icons/gateway-rotor-spectrum.svg) | 网关旋转渐变标识 | [静态资源](../frontend/public/icons/gateway-rotor-spectrum.svg) |

国旗通过 `CountryFlag` 与 `flag-icons` 按国家码复用，保留国旗颜色。监控环形进度与图表曲线属于数据绘图，复用原公共控件。
