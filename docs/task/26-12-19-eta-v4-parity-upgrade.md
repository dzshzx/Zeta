# Eta v4.0.0–v4.0.2 对标全量升级（净室实施）

目标：在严守 Apache-2.0 净室规范（不拷贝/不直译 GPL-3.0 源码，不照搬 ColorOS 独占能力）与三项架构红线的前提下，分 P0 → P1（3 条并行 worktree）→ P2（含 Windows 全量一次到位）完成 5 项现网高危修复、手机全量通知持久化与远程主机同步、双坐标空间重构、无障碍事件静默收敛与热复用手势内核、虚拟屏 GPU 零拷贝与紧凑单窗手感/超级岛闭环，以及远程 CLI 聊天展示升级。

## 进度

- [x] 阶段 0（P0）：清零 5 项现网高危安全与功能缺陷（`c4a05a592`，见「阶段 0：P0 修复」）
- [x] 阶段 1A（P1-M1）：手机工具补齐、全量通知持久化同步、精简 MCP 缓存/预算与双坐标契约重构（含 Windows P1）（`362951e33`，见「阶段 1A：工具、全量通知同步与坐标契约」）
- [x] 阶段 1B（P1-M2）：无障碍事件静默期收敛、嵌套滚动修复与热复用手势内核（`924ee21ad`，见「阶段 1B：操作内核与手势动效」）
- [x] 阶段 1C（P1-M3）：虚拟屏 GPU 零拷贝 5/30fps、紧凑单窗手感、移交加固与超级岛闭环（`bbdd5802c`；模拟器回归修复与设备测试同步 `2969b96cc`，见「阶段 1C：虚拟屏、浮窗与超级岛」）
- [x] 阶段 2（P2-M4）：远程 CLI 聊天展示全量升级（Go 共享层协议 `7→8` + Android + Windows 全量一次到位）（本分支合入，见「阶段 2：远程 CLI 聊天展示升级」）
- [ ] 真机补验：在 Xiaomi 17 真机完成 10 项手动核对项与 `ZETA_R8=1 tools/phone-run tools/phone-probes/smoke.sh` 冒烟（待配置 `zeta.phoneSerial`）

> 验收记录：`android37` 模拟器 `tools/acceptance` 命中 15/15 全通（`2969b96cc` 修复静态屏丢帧与 `ImageReader` 槽位后 `BridgeCapsuleTest`/`PhoneToolGapsTest`/`CapsuleLiveTest` 连续 15/15 通过且零 Zeta `ImageReader_JNI` 告警）；阶段 0–2 全部 Go / Windows / Android JVM+Robolectric 与 `wt check` 门禁通过。

## 锁定边界、已拍板决策与真机实证基线

### 核心架构边界
- **工具面边界**：保留现有 34 个细粒度手机工具命名与 `device_info(wifi_passwords)` 原位不动（仅新增独立 `release_gui` 至 35）；不做大合并，不给 `zeta-phone-use` 套 `mcp_search_tools` 运行时代理壳；不迁 ColorOS 独占能力（小布记忆/DMP）或负一屏私有库。
- **浮窗架构**：坚持 Zeta 现有**紧凑单窗**（`TYPE_ACCESSIBILITY_OVERLAY`），不改常驻全屏透明舞台，避免支付/权限弹窗遮挡拦截。
- **通知协议**：只优化 **HyperOS 超级岛**（`miui.focus.*`）与通知互斥/脱敏，不做 Android 16 原生 Live Update 兜底（遵守 `scripts/source-rules.sh` 禁用 `setRequestPromotedOngoing`）。

### 已拍板决策（U1–U12，执行最高准绳）
- **U1**：录音转写/AI 摘要全文检索复用 `search_personal(source="audio", query=...)` 并行搜文件名 + 转写/摘要。
- **U2**：手机端全量持久化保存通知（不打码正文，仅滤高频刷屏常驻进度条噪声）并经 `HubPhoneBridge → zeta-helper` 增量同步到远程主机，打破 Android 24h 历史墙，同时服务手机侧 `search_personal(notifications/orders)` 与远程主机 CLI 直读检索。
- **U3（去过度防御）**：手机为完全授权自由的 root 设备，**砍掉**手机侧 6 组/35 工具细粒度封禁开关、调用审计日志与拦截墙、权限页灰显联动、`INSTRUCTIONS` 动态段落裁剪、活跃对话一键重连、`listChanged` 懒推与 Codex 单工具开关编辑；只保留总开关 + 修 `PhoneSetConfigParamsWire` 漏传 `device` + `ToolCache` v2 按 `device_id` 分槽防多设备互盖 + Codex 128 工具预算静态提醒 + `INSTRUCTIONS` 一行恒定画像（不热推 `listChanged`，100% 护住三家 CLI KV Cache）。
- **U4（甩掉旧截图像素包袱）**：淘汰“按截图缩放分辨率像素”旧约定；`tap`（含矩形中心 `x1,y1,x2,y2`）、`long_press`、`swipe` 统一在传坐标参数时要求**显式必填 `coordinate_space`**（`normalized` 0–999 整屏比例配截图；`screen` 真实物理像素配控件树），`node`/`match`/`id` 免填；每次观察返回附 `coordinate_contract`；`device_info(context)` 一步返回时间 + 时区 + 缓存位置，无多余参数开关。
- **U5**：空控件树自动补截图收口为仅主动 `screen` 触发并标 `auto_fallback`；节点点击与 `ACTION_SCROLL_*` 滚动视觉反馈在派发瞬间零延迟起笔。
- **U6**：轻点耳标先弹 `SideMini` 再点展开面板；`ResultCard` 底部维持 2 按钮动态切换（存活虚拟屏时为「完成」+ 主按钮「打开画面」，顶栏可回对话），点击直移主屏并关卡片。
- **U7**：`7a` 多任务超级岛主标题写 `N 个任务运行中`（去正文末尾重复人数后缀）；`7b` `Waiting` 审批态保留对话标题防盲批；`7c` 调完 `release_gui` 后若回合仍在纯文本思考，**允许超级岛回弹**显示「模型名 · 思考中」（不加 `usedGuiOverlay` 封杀，靠 `finalizingKeys` + 终态原子序 + `resultCardVisible` 防结果卡闪现）。
- **U8**：锁屏发出的 `ID_ALERT`/`ID_SCHEDULE` 主动脱敏（去 `BigText`）+ 解锁校验未滑掉后静默还原；锁屏 `Waiting` 保留 `Allow`/`Deny`（强制 `setAuthenticationRequired(true)`，隐藏 `Answer` 且 `float=false`）；亮屏已发通知交系统原生 `VISIBILITY_PRIVATE`。
- **U9**：文件工具 L3 全量检视 Android 用 `PageBottomSheet(scrollable=false)+LazyColumn`、Windows 用 `WideDialog(780)`，`read` 一键直达原文件页/右侧工作区标签。
- **U10**：上下文压缩做**纯成功态可点摘要胶囊**（压缩中留状态栏、失败走普通 `NoticeBlock`；落实 `post-v4.0.2` `531c4d6` 防多轮摘要串台与不误清上下文圆环护栏）。
- **U11**：`FileChangeCard` 顶栏并列**两个不同纯图标按钮**（复制路径图标 + 复制内容图标）；历史会话 >6000 字的 `read_file` 与压缩摘要支持经 `conv.tool_detail(full=true)`（256 KiB）与 `conv.notice_detail`（64 KiB）按需回读远端原始 JSONL。
- **U12**：**Windows 端全量同步一次性做齐**（并入阶段 1A 与阶段 2，不拆延后分期）。

### Xiaomi 17 真机探针关键定论（Android 17 API 37 / HyperOS 4.0 / Adreno 840）
- **护眼模式**：AOSP `night_display_activated` 为 `null`、`dumpsys color_display` 恒 `false`；HyperOS 控制中心真实开关是 `Settings.System.screen_paper_mode_enabled`（`0/1`，`<1ms` 零权限可读）。
- **录音机**：`record.db` 明文 SQLite3，`RootProvider(system=true)` 287ms 支持 `LIKE ?`；HyperOS 4.0 已置空 `transcription_records.original_content(0/16)`，新增明文 `outline_summary(5/15)` 与 `polish_result(207/207)`。
- **通知历史与信噪比**：盘上实存 57 个明文 24h protobuf，但 `ProviderHelper.kt:424` 调 `getNotificationsToWrite()` 跨 Binder 返回 `history=0`；快递强信号 100%，外卖宽泛误报 80–100%（须白名单包名+强履约动词+营销黑名单）。
- **`AppTools` 实测**：16 应用 / 94 工具 / 0 重名，概览 2,515 chars，全量详情 56,534 chars（Top 3 单次达 8.5K–12.2K chars）。
- **无障碍、GPU/ARR 与窗口**：Zeta 空闲基线 `0.0% CPU / 63 线程 / 167.3 MiB PSS / 0.18% 掉帧`；HWUI 走 Skia Vulkan 1.4.0 且 Gralloc 启用 **UBWC**，`ImageReader` 必须纯 `USAGE_GPU_SAMPLED_IMAGE`（**严禁混加 `USAGE_CPU_READ_OFTEN`** 防废 UBWC）；原生 15 档 ARR **无 6 Hz**，微缩锁定 **`5 fps / 200ms`**、展开 **`30 fps / 33ms`**；第三方 `type=2032` 自动获 `TRUSTED_OVERLAY`，但唯有 **`View.GONE`** 释放 Surface 并退出 InputDispatcher；屏幕四角大圆角 `190px (58.5dp)`、侧边返回热区 `68px`；`am stack list` 混入 5 行 `miui-magic-windows`/`unknown` 空占位栈。

### `post-v4.0.2` 提交对照与不纳入主线的截图小项
- `2e2b81f`（**`post-v4.0.2`**，贴边半隐顶栏胶囊图标泄漏）：Zeta 分支隔离且单因子 `coerceIn`，架构免疫；阶段 1C 顺补 `StatusCapsule.kt:317,649` `(1f - clearance).coerceIn(0f, 1f)`。
- `87a9f5c`（**`post-v4.0.2`**，观察者脱离误杀后台）：Zeta 绑 `Application` 级 `ZetaRuntime` 与 `zeta-hub`，架构免疫；阶段 1C 补 1 条 `MainActivity.finish()` 不中断后台对话回归单测。
- `531c4d6`（**`post-v4.0.2`**，上下文压缩准确性/缓存/失败态）：模型提示词逻辑不适用，阶段 2 吸纳防误显、边界锚点防串台、不误清上下文圆环三条护栏。
- 仅列差异、不纳入主线：数字助理唤醒浮窗（Zeta 已 95%+ 对齐且 `ScreenRow` 更优）、内置浏览器停靠舞台与胶片带（Zeta 独立 `BrowserActivity` 更稳）；虚拟屏画布底栏 `· 后台画布/接管中` 文案与接管态高亮 `继续` 钮在阶段 1C 顺手微调。

## 跨阶段协议、依赖与构建护栏

- **合入顺序**：先合阶段 0（`wt-p0-fixes`）解锁底座，再并行 3 条 P1 worktree（`wt-p1-tools-mcp`、`wt-p1-gui-kernel`、`wt-p1-overlay-island`）；`wt-p1-gui-kernel` 先合 `TouchMark`/`GestureMotionSpec` 契约解耦 1C，`wt-p1-tools-mcp` 与 `wt-p1-overlay-island` 对齐 `usedPhoneInTurn`/`release_gui` 字段名；最后合阶段 2（`wt-p2-chat-ui`）。
- **协议版本与内嵌资源**：`serveProtocol`（[helper/serve.go](../../helper/serve.go)）与 `hostlink.Protocol`（[client/hostlink/serve.go](../../client/hostlink/serve.go)）当前均为 `7`，**同版窗口仅递增一次 `7 → 8`**；每次改动 `helper/` 后、跑 `hub/`/`windows/`/`app/` 测试或打包前**必须先执行 `bash hub/scripts/assets.sh`**。
- **并发与缓存红线**：严守单向锁序 `PhoneTools.lock → UiSettleTracker.lock`；`MainDisplayGate` 仅锁 `mainDisplay` 不影响后台虚拟屏并行；Android `ToolDetailCacheKey`（[ToolLook.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/ToolLook.kt)）与 Windows `ToolDetailKey`（[detailstore.go](../../windows/internal/ui/chatview/detailstore.go)）**必须加入 `full`/`Full` 布尔键**防 L2/L3 缓存污染；所有动效统一 `SystemClock.uptimeMillis()`，禁与 `elapsedRealtimeNanos` 混减。
- **功耗、R8 与规则门禁**：全方案零新增常驻轮询线程，不阻塞 `TestIdleCoreExitsWhilePhoneUseStaysOpen`；Compose 流式状态强制 `Lifecycle.State.STARTED`；涉及反射或 `@Serializable` wire 变更必跑 `bash scripts/check.sh` 与 `ZETA_R8=1 tools/phone-run tools/phone-probes/smoke.sh`（完后 `tools/install.sh` 装回测试版）；所有 UI 文案走 ARB 文字表。

## 阶段 0：P0 修复

- **现状**：
  1. [ProviderHelper.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/tools/ProviderHelper.kt)（第 424 行附近）反射调 `getNotificationsToWrite()` 跨 Binder 在 Xiaomi 17 实测返回 `history=0`；
  2. [HubProcessWire.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubProcessWire.kt)（第 20–25 行）与 [HubPhoneBridge.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubPhoneBridge.kt)（第 77 行）在 `PhoneSetConfigParamsWire` 漏传 `device`，运行时切开关会清空 `hub.phoneProvider.Device`；
  3. [ZetaAccessibilityService.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/ZetaAccessibilityService.kt)（第 83–97 行）`detachOverlays()` 未清 `PhoneHost` 内残留 `ControlGate` 暂停/接管态，无障碍异常断开时外部 CLI 可卡死 30 分钟；
  4. [AgentService.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/AgentService.kt)（第 104 行）与 [ScheduleRunner.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/schedule/ScheduleRunner.kt)（第 581 行）虽已有 `LockPrivacy.alert()`，但未查 `ScreenLock` 替换主体与 `bigText`，HyperOS 默认锁屏下 `ID_ALERT`/`ID_SCHEDULE` 仍直露明文；`serviceNotification` 的 `Stop`/`Capture` 缺解锁认证、锁屏超级岛未置 `float=false`、`AccessibilityGuard.notice` 缺 `LockPrivacy.alert()`、`ReadAloudService` 未显式设 `VISIBILITY_PUBLIC`；
  5. [AgentDisplayView.kt](../../app/src/main/kotlin/com/dzshzx/zeta/ui/chat/AgentDisplayView.kt)（第 168 行）`screen.frames.collectAsState()` 未按 `Lifecycle.State.STARTED` 门控。
- **做法**：
  1. `ProviderHelper.kt` 改调 `hasNextNotification()`/`getNextNotification()`，并补 root 只读解析 `/data/system_ce/0/notification_history/history/` protobuf 兜底；
  2. `PhoneSetConfigParamsWire` 补传 `device` 与稳定匿名 `device_id`（`sha256(ANDROID_ID + ":" + packageName)[:12]`）；
  3. `ZetaAccessibilityService.detachOverlays()` 调用 `PhoneHost.releaseOrphanedOverlayPauses()`，经 `cancelWaiting(reason)` 作废挂起调用并清零暂停态（严禁 `resumeByUser()` 防无人看管误执行高危点击）；
  4. 落地 `LockRedactedNoticeRegistry`（按 U8=A）：锁屏发出 `ID_ALERT`/`ID_SCHEDULE` 时以脱敏主体发通知且置 `bigText = null`，解锁时先核 `manager.activeNotifications` 仍在列再静默还原（防复活已滑掉通知）；`Waiting` 锁屏保留 `Allow`/`Deny` 且加 `setAuthenticationRequired(true)`、隐藏 `Answer`、锁屏焦点 `float = false`；`Stop`/`Capture` 加 `setAuthenticationRequired(true)`；`AccessibilityGuard` 补 `LockPrivacy.alert()`；`ReadAloudService` 显式设 `VISIBILITY_PUBLIC`；
  5. `AgentDisplayView.kt:168` 改为 `collectAsStateWithLifecycle(minActiveState = Lifecycle.State.STARTED)`。
- **验收**：
  - `bash scripts/check.sh` 全绿；单测验证锁屏无明文与 `bigText`、已滑掉通知解锁不复活、`detachOverlays()` 立即唤醒并取消挂起 `ControlGate`；
  - Xiaomi 17 真机 `search_personal(source="notifications")` 实测返回 `history > 0`，熄屏触发定时任务与对话完成通知锁屏零明文、解锁静默还原；
  - `ZETA_R8=1 tools/phone-run tools/phone-probes/smoke.sh` 通过并执行 `tools/install.sh` 装回测试版。

## 阶段 1A：工具、全量通知同步与坐标契约

- **现状**：
  - 工具面：`DeviceSwitches.kt` 缺护眼模式（蓝牙读 `bluetooth_on` 已天然规避 Eta `46d934f`）；`PersonalTools.kt` 未暴露 `edit_calendar(batch_create)`；`DeviceInfo.kt` 缺聚合 `context`/`environment`；`SoundRecorder.kt` 仅支持按 `id` 读单条且受 HyperOS 4.0 `original_content` 置空影响；`search_personal` 缺外卖/快递 `orders`；`AppTools.kt` 缺关键词过滤/分页/预算裁剪；无 `release_gui`，且 `press_key` 等参数校验滞后于 `act()`；并发操作物理主屏无互斥。
  - 通知监听：[NotifyTriggers.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/notify/NotifyTriggers.kt)（第 131–154 行）`ZetaNotificationListener.onNotificationPosted()` 未入库任何通知；`ClipboardHistory.kt` 已有零三方依赖 SDK `SQLiteDatabase` 惯例；远端持久化惯例位于 `~/.local/share/`（参考 [acctlog.go](../../helper/acctlog/acctlog.go)）。
  - 坐标契约：[PhoneToolsObserve.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/PhoneToolsObserve.kt)（第 193、294–296 行）、[PhoneToolsGestures.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/PhoneToolsGestures.kt)（第 84–86、122–123、167、210–217 行）、[ScrollCheck.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/ScrollCheck.kt)（第 331–343 行）全链路使用经 `screen.toModel`/`toScreen` 缩放的截图坐标；[AgentBrowser.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/browser/AgentBrowser.kt) 独立使用网页视口坐标。
  - MCP 缓存与预算：单文件 `phone-tools-cache.json` 无设备槽位易互盖；`PhoneToolCatalog.INSTRUCTIONS` 无静态设备画像；Zeta + Codex 标配约占 56–57 / 128 上限且 Windows `host.go` 缺 `PhoneMcp` 入口。
- **做法**：
  1. **通用工具与 `AppTools` 补齐（Android）**：
     - `device_state` 补 `night_light`（HyperOS 优先读写 `Settings.System.screen_paper_mode_enabled`，读 `<1ms` 零权限；非 HyperOS 回退 AOSP）；
     - `edit_calendar` 补 `batch_create`（单次 `applyBatch` 原子事务 ≤30 条 + 单次 `IN` 批量回读）；
     - `device_info` 补 `context`（一步返回时间 + 时区 + 320ms 缓存位置，**无多余参数开关**，按 U4）与 100% 进程内 `<1ms` `environment`（亮锁屏/勿扰/响铃/`AudioManager.getDevicesForAttributes` 多音频路由/多屏拓扑），保留 `wifi_passwords`；
     - `SoundRecorder.kt` 升级为 5 表批量查询（补读 `outline_summary`、优先 `polish_result`），并在 `search_personal(source="audio", query=...)` 并行经 `RootProvider(system=true)` 做 `LIKE ? ESCAPE '\'` 全文检索（按 U1）；
     - 新建 `OrderHints.kt` 落地 `search_personal(source="orders")`（融合本地全量通知库 + 24h 历史 + 7 天短信；快递强规则，外卖严格限定白名单包名 + 强履约动词 + 营销黑名单）；
     - 新增独立 `release_gui`（34→35，`close_background: Boolean = false` 默认休眠后台屏还音频焦点，不进 `ENGAGING`、不走 `act()`，终止外部 `BridgeFocus` 30s linger）；`PhoneHost` 增仅锁 `mainDisplay` 的 `MainDisplayGate`；`ScreenToolArgs.kt` / `PhoneToolsDispatch.kt` 将 `press_key`/`tap`/`long_press`/`swipe`/`scroll`/`type_text` 静态入参校验全部前置至 `act()` 之前；
     - `AppTools.kt` / `AppToolDefs.kt` 补 `query` 分词相关性排序、`limit`/`offset`/`include_params`、10K 字符软预算与超长 Schema 骨架降级、重名与近似候选提示。
  2. **U2 全量通知持久化与远程主机同步（Android + Go）**：
     - Android 新建 `NotificationArchive.kt`（SDK `SQLiteOpenHelper` + WAL + 单懒建 daemon 写线程，存 `context.noBackupFilesDir/notifications.db` 防云备份）：表 `notifications(seq PK, dedup_key UNIQUE, sbn_key, pkg, post_time, title, body, ongoing, category)` + 索引 `(post_time DESC)`/`(pkg, post_time DESC)`/`(seq)`，及 `sync_watermarks(host_id PK, last_acked_seq, updated_at)`；**不打码正文**，仅过滤 Zeta 本包、空标题正文、`CATEGORY_TRANSPORT`/`MediaStyle`、高频进度条（`CATEGORY_PROGRESS`/`EXTRA_PROGRESS_INDETERMINATE`/`EXTRA_PROGRESS_MAX > 0` 且状态未完成）及相同 `sbn_key` 常驻未变更通知（128 条内存 LRU）；`onListenerConnected()` 补采当前 `activeNotifications`；`PersonalQueries.kt:1036` 将 `STATE_ORDER` 扩为 `listOf("active", "removed", "archive", "history")` 无缝融合去重；
     - Go & 桥接新增 `phone.sync_notifications` RPC（`HubPhoneBridge` → `hub/mobile/phone.go` → `hub/events.go` → `helper/coreapi/phone.go` → `helper/internal/phonehub/hub.go`）：每批 ≤100 条 / ≤256 KiB，返回 `{ acked_max_seq, accepted, deduped }`；**低功耗零轮询触发**（新通知入库且连线时 15s 防抖合批 + 建连 `syncPhoneProvider` 补传，无 backlog 零唤醒、不阻 `core` 空闲退出）；
     - 远程主机落盘至 `~/.local/share/<ZETA_NAME>/notifications/<device_id>/YYYY-MM-DD.jsonl`（目录 `0700`、文件 `0600`）+ `sync-state.json`（幂等水位与近 2 日 `dedup_key` 去重）+ `device.json`，三家 CLI 可直接 `rg`/`jq` 检索任意历史日期。
  3. **U4 全线双坐标契约重构（Android，严格隔离 `phone/browser/`）**：
     - `ScreenToolArgs.kt` 新增 `CoordinateSpace`（`normalized` 0–999 映射 `[0, extent-1]`，`screen` 物理像素夹紧 `[0, extent-1]`）；`tap` 新增 `x1,y1,x2,y2` 矩形中心；`tap`/`long_press`/`swipe` 传坐标参数时 `coordinate_space` **显式必填**（缺失即报参数错，传 `node`/`match`/`id` 免填）；
     - `PhoneToolsObserve.kt`、`PhoneToolsGestures.kt`、`PhoneToolsRecordScroll.kt`、`ScrollCheck.kt` 全面移除控件树、`locate()` 与 `scrollSummary()` 的 `screen.toModel`/`toScreen` 缩放，改为直接输出真实物理像素并附 `coordinate_contract`；`PhoneTools.kt` 保留 `modelWidth/modelHeight` **仅给 `capture()` JPEG 压缩用**；
     - 同步更新 `ScreenToolDefs.kt` 与 `PhoneToolCatalog.INSTRUCTIONS` 清除所有 `screenshot pixels` 旧文案，并保持 `phone/browser/AgentBrowser.kt` 不动。
  4. **U3 精简收口 + 画像 + Codex 预算 + Windows P1（Android + Go + Windows）**：
     - `PhoneDeviceProfile.kt` 生成一行恒定只读画像（`ro.product.marketname`/Android/HyperOS/SoC/持久化稳定 Root 态，严禁动态词）并经 `PhoneToolCatalog.instructionsFor(profile)` 注入（无动态裁剪、无 `listChanged`）；
     - `helper/internal/phonehub/{cache,hub}.go` 升级 `ToolCache` v2：按 `<coreDir>/phone-tools-cache/<device_id>.json` 分槽并维护兼容主指针 `phone-tools-cache.json`；
     - `helper/internal/configrpc/config.go` + `helper/claudecfg/{codexmcp,mcptools,mcp}.go` 新增 `config.mcp.tool_budget` RPC + `mcp-tool-counts.json` 指纹缓存（读入 Codex 原生 `enabled`/`enabled_tools`/`disabled_tools` 精准计入预算，默认跳过项目 `.mcp.json` 防自动执行，96/115/128 三档预警，零运行时代理壳）；`helper/transcript/present.go` 补 `release_gui` 映射；运行 `bash hub/scripts/assets.sh`；
     - Android `PhoneMcpScreen` / MCP 配置页与 **Windows** `windows/internal/ui/claudecfg/{host,mcp}.go` 同步补齐 `phoneMcpRow` 与 Codex 128 工具预算预警卡（含 ARB/locales）。
- **验收**：
  - Android 单测：`DeviceToolsTest.toolsAreFewAndSmall`（≤8000 chars）、`CalendarWritesTest`、`OrderHintsTest`、`SoundRecorderTest`、`AppToolDefsTest`、`NotificationArchiveTest`（去重/进度条过滤/断点续传）、`ScreenToolArgsTest` & `ScrollCheckTest`（`coordinate_space` 必填/矩形中心/物理像素）、`PhoneDeviceProfileTest`（零动态词）；
  - Go 与 Windows 测试：`bash hub/scripts/assets.sh && go test ./helper/... ./hub/... ./windows/internal/ui/claudecfg/...`（验证 `TestIdleCoreExitsWhilePhoneUseStaysOpen` 不回归、`phone.sync_notifications` 幂等、Codex 预算计算）；
  - Xiaomi 17 & Windows 实测：`night_light` 联动控制中心、录音 `audio` 检索命中 AI 摘要、手机新通知入库并增量落盘远端 `~/.local/share/<ZETA_NAME>/notifications/<device_id>/YYYY-MM-DD.jsonl`、U4 双坐标实点精准、三家 CLI 多轮 KV Cache 无击穿、Windows `PhoneMcp` 与 Codex 预算预警卡渲染正常。

## 阶段 1B：操作内核与手势动效

- **现状**：
  - [PhoneToolsDispatch.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/PhoneToolsDispatch.kt) 仍采用固定盲睡 + `awaitStill()` 多次全树遍历；`zeta_accessibility.xml` 仅订阅 2 类事件（`timeout=200`）；
  - [ScreenControls.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/ScreenControls.kt)（第 91–99 行）一律把 `ViewPager2` 判为横向；[ScrollCheck.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/ScrollCheck.kt) `best()` 面积优先压死内层列表且缺 `refresh()==false` 重采与嵌套归属；
  - [PhoneToolsObserve.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/PhoneToolsObserve.kt) 7 处 `observe()` 全量触发空树自动补截图；
  - [GestureIndicator.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/GestureIndicator.kt) 缺少短驻热复用单窗与 `uptimeMillis` 零延迟起笔；节点点击滞后且 `ACTION_SCROLL_*` 无视觉轨迹；虚拟屏 [Overlay.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/Overlay.kt) `TouchMark` 为单槽互盖。
- **做法**：
  1. 新建 `UiSettleTracker.kt`：按 `displayId` 隔离（防主屏/后台虚拟屏串扰）、排除本包与非前台 `systemui` 自激、25ms 节流、窗口切换静默延长、4 路唤醒（静默达标/超时/`release_gui`/断开）；活跃期按需 `setServiceInfo` 扩增事件掩码（`timeout=50`）并在空闲 10s 回落 `200ms` 轻量掩码，事件回调 O(1) 严禁拉 `event.source`（仅在 `ScreenControls.scroll()` 显式开启 `scrollTrackingActive` 瞬态才读边界），移除旧 `awaitStill()`；
  2. `ScreenControls.kt` & `ScrollCheck.kt`：升级 `ScrollAxisHint` 三态模型（`ViewPager2` 向下 1 层探测子 `RecyclerView`，精确排斥传统 `ViewPager`/`HorizontalScrollView`）；重构 `ScrollPlan.best()` 为 20% 主体门槛 + 方向支持优先 + `hasContent` 空壳降权；补 `refresh()==false` 裁剪重采与 `TYPE_VIEW_SCROLLED` ≥50% 重叠面积嵌套归属；
  3. `PhoneToolsObserve.kt`（按 U5=A）：新增 `allowAutoScreenshotFallback: Boolean = false` 收口为**仅主动 `screen`** 触发自动补图，附 `auto_fallback` 文本与 MCP `_meta` 标记，同步瘦身交互动作空树重试；
  4. 新建 `GestureMotionSpec.kt` 纯函数核并向后兼容扩展 `TouchMark`（`sequence`/`durationMs`/`isScrollAction`/`at = SystemClock.uptimeMillis()`，**先合此公共契约以解耦阶段 1C**）；重构主屏 `GestureIndicator.kt` 为短驻热复用单窗（播完即置 **`View.GONE`** 释放 Surface 与 120Hz ARR，空闲 2.5s / 敏感弹窗 / 截屏 / `release_gui` 立即 `removeViewImmediate`）+ 零 GC 原生 `Canvas` + `uptimeMillis` 零延迟起笔；节点点击与 `ACTION_SCROLL_*` 节点滚动反推轨迹在派发瞬间同步触发（按 U5=A）。
- **验收**：
  - 机器测试：`UiSettleTrackerTest`、`ScrollCheckTest`、`PhoneToolsOrchestrationTest`、`GestureMotionSpecTest`、`GestureIndicatorTest`、`tools/acceptance` 全绿；
  - Xiaomi 17 真机：`tap`/`type_text` 动作后等待显著下降、待机恢复 `0.0% CPU / ~63 线程`、抖音竖屏 `ViewPager2` 与 B 站半屏评论区滚向准确、支付安全键盘与系统权限弹窗零 `FLAG_WINDOW_IS_OBSCURED` 拦截。

## 阶段 1C：虚拟屏、浮窗与超级岛

- **现状**：
  - [VirtualScreen.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/VirtualScreen.kt) 与 `FrameRate.kt` 已有 2/20fps、`SNAPSHOT_EDGE=640f`、音频焦点保护/休眠/30min 回收，但预览仍走 `518.8 MB/s` CPU `Bitmap` 拷贝且未用 `HardwareBuffer`；[AgentDisplayStage.kt](../../app/src/main/kotlin/com/dzshzx/zeta/ui/overlay/AgentDisplayStage.kt) 为单槽 `TouchMark` 且 `freeze()` 未兼容 `HARDWARE` 位图；
  - [OverlayHost.kt](../../app/src/main/kotlin/com/dzshzx/zeta/ui/overlay/OverlayHost.kt)、`CapsuleDrag.kt`、`CapsulePlacement.kt` 已有三态停靠、`capsuleDocked` 与暂停回落 `SideMini`，缺 `(vx,vy)` 顶部上甩贴边、初速度弹簧、点耳标弹 `SideMini`、新任务降级残留 `EdgePeek`、侧边展开「恢复顶部胶囊」钮与 `190px` 大圆角/IME 弹簧避让；
  - [VdHelper.kt](../../app/src/main/kotlin/com/dzshzx/zeta/phone/VdHelper.kt) 与 `PhoneToolsOpenApp.kt` 缺空占位栈过滤与三级移交兜底、缺跨应用自动更新顶层包名并补静音；[ResultCard.kt](../../app/src/main/kotlin/com/dzshzx/zeta/ui/overlay/ResultCard.kt) 已有「回到对话」缺「打开画面」；
  - [LiveUpdate.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/LiveUpdate.kt) 与 [AgentService.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/AgentService.kt)（第 479–480 行）运行态与保活均露 `conv.title`；[FocusCoordinator.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/FocusCoordinator.kt)、[TurnAlerts.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/TurnAlerts.kt)（第 384–389 行）与 [Conversation.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/Conversation.kt)（第 1149–1165 行）存在终态顺序反转、关闭结果卡未 `sync()` 致并发岛永久不恢复、`ending` linger 与结果卡叠显等竞态。
- **做法**：
  1. **虚拟屏硬件预览与并发手势**：
     - 新增 `WatchSpec(intervalMs, maxHeight)` 聚合微缩（**`200ms / 5fps` 对齐原生 ARR**）、展开（**`33ms / 30fps`**）与 `ScreenRecorder` 录屏并发不降画质；切换档位不重建 `ImageReader` 零闪黑；
     - 主路径改为纯 **`HardwareBuffer.USAGE_GPU_SAMPLED_IMAGE`**（**严禁混加 `USAGE_CPU_READ_OFTEN`** 防废 UBWC）+ `maxImages = 5` + 2 帧冷却队列零拷贝持帧（`sleep`/`release`/无观察者必 `close()`，低频 `capture()` 走 `wrap -> copy(ARGB_8888, false)`），异常兜底 4 槽降采样软件池；修 `AgentDisplayStage.freeze()` 兼容 `HARDWARE` 位图；保持既有音频焦点保护、休眠与 30 分钟回收优势；
     - `AgentDisplayStage` 升级为 `Lifecycle.State.STARTED` 约束的 4 并发 `TouchMark`（空队列零帧循环）；`SideMiniPipCard` 补滑动轨迹、顶岛运行圆点/暂停宽条与暂停框提亮；顺手微调 `StageControls` `· 后台画布/接管中` 文案与接管态高亮 `继续` 钮。
  2. **紧凑单窗手感补齐**：
     - `CapsuleDrag.kt` / `CapsulePlacement.kt` / `OverlayHost.kt` / `StatusCapsule.kt` 补 `(vx, vy)` 顶部上甩贴边、零新依赖 `FloatSpringSpec` + `Choreographer` 纯 `lp.x/y` 位移弹簧、轻点耳标先弹 `SideMini`（按 U6=A）、新任务启动自动将残留 `EdgePeek` 降级为 `SideMini`、侧边展开态补「恢复顶部胶囊」钮、140ms `imeTop` 纯 `lp.y` 弹簧避让、`190px` 四角大圆角纵坐标夹紧与 `≤200dp` 侧边排除区；顺补 `StatusCapsule.kt:317,649` `(1f - clearance).coerceIn(0f, 1f)` 护栏（对应 `post-v4.0.2` `2e2b81f` 防回归）。
  3. **移交加固、跨应用静音与 `ResultCard`「打开画面」**：
     - 抽离 `VirtualTaskSelector` 强制 `!packageName.isNullOrBlank() && !topActivity.isNullOrBlank()` 过滤 HyperOS 5 行 `miui-magic-windows`/`unknown` 空占位栈，落「`am display move-stack` → `VdHelper ATM` → `launch_fallback`（轮询主屏落定再释放）」三级链路；
     - 无障碍事件与观察双触发追踪虚拟屏内跨应用跳转，自动刷新顶层包名并补 `AudioFocusGuard.mute`；
     - 拆分 `PhoneTools` 的 `engagedThisTurn`（控胶囊）与 `usedPhoneInTurn`（仅回合结束清零，兼容 `Conversation.kt:1149` `turnEndedOffline`），在 `ResultCard` 按 U6=A 实现底部动态 2 按钮（有存活虚拟屏时为「完成」+ 主按钮「打开画面」，顶栏可点「回到对话」；点「打开画面」直移主屏并关卡片，走 `ButtonBarAction` + ARB）。
  4. **HyperOS 超级岛精简与 U7a/7b/7c 状态机闭环**：
     - `LiveUpdate.resolveRunTitle` 四级精简（定时任务名 → `composerModel`/精简 `modelLabel` → `Harnesses.shortTitle` → `"Zeta"`，24/64 字安全截断，去除提问原文）；
     - **U7a=B**：`runningCount > 1` 时 `LiveStatus.title` 直接显示 `N 个任务运行中`（新 ARB 词条），并**移除 `AgentService.kt:479-480` 往正文末尾拼的重复人数后缀**；
     - **U7b=A**：`FocusCoordinator.kt:274` 保持 `Waiting` 审批态显示对话标题；
     - **U7c=B**：**不加 `usedGuiOverlay` 抑制屏障**；`ConversationStatus` 补精简 `modelLabel`，`release_gui` 收起胶囊后经 `OverlayHost.publishBounds()` 边沿 `alerts.activityChanged()` 触发 `sync()`，后台纯文本思考自然回弹超级岛显示「模型名 · 思考中」；
     - **零闪现收尾屏障**：修正 `Conversation.kt:1153-1163` 终态原子序为「进 `finalizingKeys` → `phoneSession?.onTurnEnded()` → `store.onTurnFinished(...)`（`offerResultCard` 命中即立撤 2s `ending` linger）→ 出 `finalizingKeys` → 单次 `sync()`」；`FocusSnapshot` 补 `resultCardVisible`/`resultCardKey`（不压高优 `Waiting`）；`TurnAlerts.dismissResultCard()` 末尾补 `sync()`；补 1 条 `MainActivity.finish()` 不中断后台运行防回归单测（对应 `post-v4.0.2` `87a9f5c`）。
- **验收**：
  - 机器测试：`CapsulePlacementTest`、`OverlayHostTest`、`VirtualTaskSelectorTest`、`VirtualScreenPowerTest`、`FocusCoordinatorTest`（覆 7a `N 个任务运行中`、7b `Waiting` 保标题、7c `release_gui` 后回弹 `模型名 · 思考中`、`ResultCard` 零闪现与 `dismissResultCard` 恢复并发岛）、`TurnAlertsTest`、`StatusCapsuleTest`、`tools/acceptance` 全绿；
  - Xiaomi 17 真机 & R8 冒烟：虚拟屏微缩 ~5fps / 展开 ~30fps 零黑屏、持续 60s 无显著 GC 与异常发热、后台录屏收起胶囊不降画质；120Hz 单窗弹簧跟手且支付弹窗零遮挡；跨应用自动刷新包名且不抢主屏音乐；`dumpsys notification --noredact` 核验运行态超级岛无提问原文、弹/关结果卡零闪现且并发岛立即恢复；`ZETA_R8=1 tools/phone-run tools/phone-probes/smoke.sh` 通过并装回测试版。

## 阶段 2：远程 CLI 聊天展示升级

- **现状**：
  - 文件工具：三家 CLI 均覆盖 `read`/`grep`/`glob`，`list_directory` 由 Agy `list_dir`（现误归 `ToolRead`）与 Codex `commandActions.listFiles/list_files`（`codexitem/step.go` 现漏解析）覆盖，`stat` 三家均无原生工具（协议预留）；Claude `ToolSearch`/`LSP` 现混入 `ToolGrep`，Claude `toolUseResult` 富字段在 `claudestore` 被丢弃且受 `MaxText=6000` 截断；Android 内联 `MonoBlock` 存在嵌套纵向滚动冲突；`ToolDetailCache` 为无界 `HashMap` 且 `ToolDetailCacheKey`（[ToolLook.kt](../../app/src/main/kotlin/com/dzshzx/zeta/core/ToolLook.kt)）与 Windows `ToolDetailKey`（[detailstore.go](../../windows/internal/ui/chatview/detailstore.go)）均不含 `full` 字段；
  - `FileChangeCard`：Android [FileChangeCard.kt](../../app/src/main/kotlin/com/dzshzx/zeta/ui/chat/FileChangeCard.kt)（第 314–347 行）已有长按 `CopyPathMenu`，但 `showCopyPath = copyTrailing == null` 致有 Diff 时隐藏顶栏复制路径键；Windows 反向缺「复制内容」键；内联 `HunkGap` 硬编码 `"⋯"` 且纯删除 hunk 漏算；
  - 压缩与终端/手机工具：Android 压缩胶囊不可点、Windows 纯文字；Claude `isCompactSummary` 在 `claudestore:392` 被丢弃，Codex 写死空边界；`present.go:747` `phoneToolIcon` 仅区分 7 个手机工具，Windows 退化裸英文 `手机 · {tool}`。
- **做法**：
  1. **Go 共享层（同版窗口单次递增 `serveProtocol`/`hostlink.Protocol` `7 → 8`，合入前必跑 `bash hub/scripts/assets.sh`）**：
     - `helper/transcript/tools.go` 拆 `ToolListDir`（Agy `list_dir`）、补 Claude `Grep`/`Glob` `Path`、排除 `ToolSearch`/`LSP`；`helper/codexitem/step.go` 补 `listFiles`/`list_files`；`helper/claudestore/` 在 `ClipText` 前提取 `toolUseResult` 计数；
     - `helper/transcript/` 新增 `Look.FileActivity`（<120B，纳入 `stepDetailVer`）与 `fileactivity.go`；扩展 `conv.tool_detail(full=true)`（256 KiB / 2000 行硬护栏 + 按需回读远端原始 JSONL，按 U11）；
     - 压缩记录（按 U10=B 纯成功态 + `post-v4.0.2` `531c4d6` 三条护栏）：`claudestore` 绑定 `isCompactSummary` 唯一边界锚点与跨分页覆盖轮数（防多次压缩串台、标注 `post_tokens` 不含系统提示、绝不误清上下文圆环），`codexstore` 解明文 `compacted.message`（滤密文）与前序 `token_count`；`Item.Compaction` 仅带轻量元信息，新增 `conv.notice_detail`（64 KiB 懒加载摘要 Markdown + 历史回读），旧记录无锚点时平滑降级；
     - `hub/chat/items/items.go` 新增双端共用 `HunkGapLines` 纯函数（`Numbered=true` 守卫 + 纯删除 hunk 回退 `oldLine`）；
     - `helper/transcript/present.go` 扩充 25+ 手机工具语义图标与跨端基础标题（双端受益），终端折叠行补跳过 `#` 注释与放行手机 `shell` 的 `Outcome`/`ExitCode`；`hub/chat/convcache.go` 纳入新字段字节估算。
  2. **Android UI**：
     - `ToolDetailCache` 升级为 8 MiB LRU 且 `ToolDetailCacheKey` **加入 `full: Boolean`**；
     - 5 类文件工具补 L1 行尾 `tnum` 计数徽标 + L2 无 `verticalScroll` 头尾结构化预览卡 `FileActivityCard`（替代内联 `MonoBlock`）+ L3 `FileActivitySheet`（`PageBottomSheet(scrollable=false)+LazyColumn`，`read` 一键直达 `FilePreviewHost`，按 U9=A）；
     - `FileChangeCard` 解除 `copyTrailing == null` 互斥，顶栏并列**两个不同纯图标按钮**（路径图标 + 复制内容图标，按 U11）并接入 `HunkGapLines`（同步修复 `DiffPreviewPage` 纯删除 hunk）；
     - `NoticeRow` 升级为**纯成功态可点压缩胶囊** + `CompactionSheet`（Markdown 摘要、覆盖轮数、Token 统计与旧记录降级，按 U10=B）。
  3. **Windows 全量同步（按 U12=B，一次性做齐）**：
     - 解码新协议字段，`ToolDetailStore` `ToolDetailKey` **加入 `Full bool`** 并纳入 16 MiB 字节估算；
     - `windows/internal/ui/chatview/{filechange,changeview,filepath}.go` 顶栏并列两个不同纯图标按钮（路径图标 + 复制内容图标）+ 接入 `HunkGapLines`；
     - `windows/internal/ui/chatview/rows.go` & `chatpage/compaction_dialog.go` 补齐居中**纯成功态可点压缩胶囊**与 `WideDialog` Markdown 摘要弹窗；自动继承 25+ 手机工具语义图标与中文标题；
     - 新增 `windows/internal/ui/chatview/fileactivity.go` & `chatpage/fileactivity_dialog.go` 落地 **5 类文件工具桌面 L1/L2/L3**（`WideDialog(780)` + `read` 一键跳右侧工作区标签，按 U9=A）。
- **验收**：
  - Go 测试：`bash hub/scripts/assets.sh && go test ./helper/... ./hub/... ./windows/...`（覆 `ToolListDir`、`claudestore`/`codexstore` 多边界防串台与密文过滤、`conv.tool_detail(full)`、`conv.notice_detail`、`HunkGapLines`、Windows `ToolDetailStore` `Full` 键隔离、`FileChangeCard` 双图标、压缩 `WideDialog` 与 5 类文件工具桌面 L1/L2/L3）；
  - Android 测试：`bash scripts/check.sh`（覆 `ToolDetailCache` `full` 键隔离与 8 MiB LRU、无嵌套纵滚、双纯图标、纯成功态压缩胶囊与旧记录降级）；
  - 真机与桌面实测：长会话 120fps 流畅、展开 `read`/`grep` 上下滑不抢聊天滚动、点击老会话长读/压缩摘要正确回读完整内容且不误清底栏上下文圆环，Windows 桌面文件工具卡片与工作区跳转正常。
