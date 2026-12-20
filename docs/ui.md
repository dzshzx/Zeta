# Android 界面约定

组件实现与用法见 `ui/components/` 与 `ui/components/miuix/` 的 KDoc；禁用 `stringResource`、业务文件硬编码 `Color(0x...)`、裸调 `TextButton`/`PageDialog`、`remember(colorScheme)` 已由 `scripts/source-rules.sh` 守门。

## Android 公共控件

跨页面的 Compose 控件优先用 `ui/components/miuix/`。只服务于一类业务的组合就近放置，例如文件预览的菜单在 `chat/FilePreviewControls.kt`，载入、失败与重试在 `chat/FilePreviewLoad.kt`，手机操作和跨对话工具共用 `setup/McpInstallRows.kt` 中的 `McpInstallPage`，各自的页面只负责连接数据源和提供附加内容。看板收发人、时间、成员行的读屏与跳转由 `tasks/BoardCommon.kt` 统一处理。

| 场景 | 用法 |
|---|---|
| 操作与当前值 | 点击执行操作用 `ActionRow`，展示当前值用 `ValueRow`，进入选择页用 `ValuePickerRow`。卡片内自绘操作行沿用 `CardRowPadding`（水平 16 dp、垂直 12 dp）。 |
| 表单 | 带取消和提交的底部面板用 `ConfirmSheet`。字段未填完用 `confirmEnabled = false`，提交期间用 `busy = true` 同时锁定提交、取消和手势关闭。提交成功再关面板，失败后保留草稿，字段下方用 `SmallNote` 提示错误。滚轮自行滚动时传 `scrollable = false`。 |
| 筛选 | 横向单选且允许再点清除时用 `FilterPillRow`，未选时值为空串。按标识区分选项，成员名和频道名可传 `ignoreCase = true`。筛选项向读屏软件声明单选，已选项可清除。每周多选日期用独立的 `SelectPill` 复选框，宽度不足时换行。 |
| 标签与说明 | 中性短标签用 `TextTag`，状态标签用 `StatusTag`。卡内说明用 `SmallNote`，默认换行，限制 `maxLines` 后末尾省略。 |
| 内容失效 | 会话已关闭或任务已移除用 `UnavailablePage` 保留顶栏和返回入口。页面仍有其他内容时只在对应分组用 `EmptyRow`。 |

```kotlin
FilterPillRow(nodeFilter, onSelectNode, Modifier.weight(1f)) {
    option("", Strings.agentTreeFilterAll())
    choices.forEach { (id, label) -> option(id, label) }
}
```

## 设计与配色判断

- **上游对照**：组件参数以 `compose-miuix-ui/miuix` 源码为准（对照前先 `git pull`）；缺失组件与样式补在 `ui/components/miuix/`。
- **轻量半透明玻璃与硬件圆角**：
  - 全应用不做实时背景录制与模糊采样（禁止 `rememberLayerBackdrop`、`layerBackdrop`、`drawBackdrop`、`glassPanel`），玻璃控件统一经 `ClearGlass` 使用高可读半透明底色（边栏圆钮/胶囊 `capsuleFill()`、搜索胶囊 `searchCapsuleFill()` 与浮岛/查找栏/弹出菜单 `floatPanelFill()` 统一浅色 96% / 深色 94%，对话框/底部面板 `panelFill()` 浅色 98% / 深色 96%）+ `GlassEdgeStrokes` 高光描边 + `ClearGlass.shadow()` 收窄柔和投影（`radius = 20f, offsetY = 1f, alpha = 2.5%`，按 Miuix `SourceDensity = 3f` 约合 `6.7dp / 0.33dp`）；弹窗、面板内子控件通过 `LocalOnGlassPanel` 改用面板内简洁填充。
  - 主界面与悬浮窗统一设 `LocalSquircleEnabled = false`，`SquircleShape` / `AbsoluteSquircleShape` 与 `clearGlassShape`（`smoothing = 0f`）统一输出硬件解析圆角 `Outline.Rounded`，避免每帧 A8 软件路径掩码纹理上传；全屏子页进场静止后经 `ProvidePageOcclusion` 挂起底层绘制，收起态 `PaneDrawer` 不做后台空转测量与绘制；流式 Markdown `RevealModifier` 按整字素走硬件轴对齐 `clipRect` 绘制，不用 `saveLayerAlpha` 或凹多边形 `clipPath`。
- **配色层级**：成句说明、元信息、可点图标用 `onSurfaceVariantSummary`；较淡的 `onBackgroundVariant` 只用于分组小标题、字段名、占位文字/图标、路径分隔符与输入跳点。状态色仅用于图标、圆点或一两个字的状态词，不把整句染色；整句强调改用 `ListNotice` / `NoticeRow`。
- **仅纵向局部滚动加 `overflowFade`**：横向滚动区（`horizontalScrollOnOverflow`、代码块、公式、宽表格与横向标签栏）直接在视口边界裁切、不加左右边缘渐隐；`Modifier.overflowFade` 仅用于有边界的纵向滚动区（`MonoBlock`、`ChatStrip`、对话框、底部面板、`PromptSheet`、`ResultCard`），纯实底容器传入 `fadeColor` 改走主画布渐变覆盖、跳过 `saveLayer`。
- **图标选义不选名**：优先用 `MiuixSymbolIcons`（注意 `ExpandMore1` 是全屏四角，向下折角用 `ZetaIcons.ChevronDown`，玻璃顶栏返回用 `MiuixSymbolIcons.ChevronBackward`）；自绘图标放 `ZetaIcons.kt`。

- **工具步骤的合并规则两端共用**：改 `hub/chat/items/timeline.go` 的合并、标题或头尾预览规则时，同步改 `ui/chat/WorkTimeline.kt` 并更新共用用例 `hub/chat/items/testdata/timeline.json`。相邻同类步骤（含运行中、失败与实时输出）并成一行，仅带图与子代理保持独立；看着的一步并进合并行时保持展开。Android 工作组折叠态只留单行摘要，不挂折叠思考预览或 Diff 卡片，合并组展开也不截断；Windows 端折叠态改动预览已收口为无底色扁平行、展开态已完成步骤降权为次要灰，仍保留合并预览截断与折叠思考/改动预览，已接入压缩胶囊，尚未接入单行冗余隐藏与单轮统计浮卡。
- **步骤标题行的尺寸与层级只在 `FoldHeader.kt` 定**：图标槽、首行高度（`stepLineHeight`）、嵌套圆点槽（`NestedBulletGutter`）、竖线宽与断口（`StepRailWidth` / `stepRailGap`）共用一份，`WorkSummaryRow` 直接复用 `FoldHeaderRow`，图标对齐首行标题，不随下面的小字挪；已完成步骤保持柔灰退后，运行态提亮并带呼吸光晕与 10 fps 统一扫光（`sweeping`），失败原因小字保持柔灰不整句染红。页面底色上的块用 `pageBlock`（复用 `ZetaCorner.Nested` 12dp 圆角；输出与对比是卡片色实底 + 次要灰字，命令是实底描边 + 深字），卡片里的用 `nestedBlock`；流式思考尾部渐隐（`ThinkingTail`）按已知底色走主画布渐变覆盖、跳过 `saveLayer`。
- **三种多代理各有样子**：普通子代理按会话 ID 固定彩色头像，聊天条展开后就能打开对话，完整列表分进行中（含等待）和已结束两组，工作流是状态图标加进度条，协同队伍是带身份图标的头像（`ui/components/CrewParts.kt`）。进展只在输入框上方更新，翻历史、接着聊天都不收起；聊天里只留一行记录。成员「正在做什么」那一行用进行中的蓝字，是上面「不把整句染色」的唯一例外。
- **麦克风是单独一个键**：一直在发送键左边，草稿有字、带附件、正在回答时都能用。状态条（`ui/voice/TalkBar.kt`）放在输入框上面，录音时不换掉输入栏里的控件，换了正按着的手指就收不到松手。
- **输入框上方的状态只占一行**（`ComposerStatusLane`）：工作流或协同队伍占主位，待办和其余代理（`background.rest`）缩成右侧的圆形标记，不往上叠第二条胶囊；主位点开后只剩它自己。单独展示的子代理点开后在输入框上方展开，底部进入完整列表。

## Antigravity 原生能力与界面裁剪

界面面向 **Antigravity（默认首选）与 Codex** 双工具设计，已移除 Claude-first 逻辑以及 Ultracode、Rewind、MCPPanel、autoMemory/autoDream 与 `~/.claude` 存储分组；同步展现全部 7 项 Antigravity 原生能力：

1. **动态 `configOptions`**：按服务端下发的配置项动态渲染模型、思考等级、模式与扩展选项（`conv_mode.native` 无损保留原生模式名）。
2. **独立思考用量**：轮次统计与会话汇总独立呈现 `thought_tokens` / `total_thought_tokens`，与正文输出分开展示。
3. **富工具内容**：工具步骤支持实时 `in_progress` 状态、多份文件 `diff`、实时终端块（`terminal`，含输出流、截断标记与退出码）及精确文件行号跳转（`locations`）。
4. **6 态计划与优先级**：计划列表原生呈现 `pending` / `in_progress` / `completed` / `failed` / `cancelled` / `skipped` 六态与 `high` / `medium` / `low` 优先级。
5. **动态多选项权限**：权限审批卡按 ACP 下发的动态选项数组展示操作按钮，答复原样回传 `option_id`。
6. **结构化 Elicitation**：支持 JSON-Schema 表单与 URL 交互征询，按 `accept` / `decline` / `cancel` 应答。
7. **子代理控制**：在执行树与详情面板支持子代理查询、追问、停止与终止控制。

## 设置页信息密度

- **首页分组顺序**：设备 → 手机与工具 → 通用 → 关于；每个设置项只在单一位置修改，其他页面仅指引跳转。
- **首页行只写当前状态**：右侧值或一行状态摘要，不写功能说明、不加组下说明（仅「关于」组保留 `Strings.aboutUnofficial` 非官方声明）。
- **子页行不放图标**：摘要最多一行，长说明放 `PreferenceGroup(footer = …)`；配置子页加载失败用 `loadPendingItem`，出错时不放顶栏刷新、读不出列表时不放添加。
- **存储管理页（D7）**：主页分区严格按 **剩余空间 → Zeta → 对话记录（Antigravity / Codex） → Antigravity（运行缓存 / 孤立残留 / 运行日志） → Codex（运行日志）** 排布，不再包含 `~/.claude` 分组与 `cleanupPeriodDays` 清理周期行。其中「对话记录」的 Antigravity（`__agy__`）摘要汇总 `conversations` + `brain`（副路径 `~/.gemini/antigravity-cli`，二级页对 `rest > 0` 单独列出共享摘要索引行），Codex（`__codex__`）副路径 `~/.codex`；多子项清理确认框（如 `agy-cache` 的 `cache`/`scratch`/`crashes`、`agy-orphan` 的 `conversations`/`annotations`/`presence`/`brain`）分部列出各目录小计。

## 状态胶囊

`ui/overlay/OverlayHost.kt`，窗口只有一个、挂在无障碍服务上（`TYPE_ACCESSIBILITY_OVERLAY`），稳态始终保持紧凑窗口尺寸，绝不常驻全屏透明覆盖窗（以免触发系统 `FLAG_WINDOW_IS_OBSCURED` 遮挡保护与触摸吞没）。

- **三态停靠与半隐体系**（`CapsuleSpot`）：位置按比例记、不记像素（转屏、展开后按 `CapsulePlacement.area` 重算，让开状态栏、挖孔、导航条、侧滑热区与键盘）。
  - **顶中胶囊（`Home`）**：紧凑单/双行，保持 `MicroLens` 与 `ThoughtLine`；展开态顶栏左右内边距对称 `12dp`，补充输入态隐藏画布时外框圆角收回 `22dp`，`MicroLens` 与 `TitlePill` 用 `AnimatedContent` 串行切换不叠影，画布底部按钮在暂停/接管态下保持「全屏」锚定右侧不跳位。
  - **侧边磁吸挂件（`SideMini` / `docked`）**：无虚拟屏为 `44×44dp` 正圆灵动扣；有虚拟屏为 `48×86dp` 竖向画中画卡片（`13.5dp` 外圆角、`3dp` 留白衬底、`10.5dp` 内画框、顶部 `14×5dp` 微型状态岛、实时画面帧与触控脉冲）。后台虚拟屏激活且处于 `Home` 未手动拖动时，延迟 `1.6s` 自动平滑归至右上侧边（`y ≈ 0.12f`）。
  - **贴边半隐光刃耳标（`EdgePeek`）**：拖动继续推出外缘超阈值或点击控制面板「贴边收起」时，收为 `20×58dp`、直贴物理屏边一侧 `0dp` / 内侧 `12dp` 圆角、居中 `3×22dp` 呼吸光刃（触摸脉冲加宽至 `4.2×28dp`）并设置精确 `systemGestureExclusionRects`。任务进入 `PAUSED` / `CONTROLLING` 时自动探出为 `SideMini`；`SideMini` 与 `EdgePeek` 均置 `OverlayBridge.capsuleDocked = true`，放行超级岛与完成通知。
- **拖动实时流变**：拖动只挂在标题行或紧凑态表面（画布划动只操作后台屏幕），位移按屏幕坐标计算；在紧凑拖动窗内按距顶中锚点位移经 Smoothstep（`20dp..108dp`）连续插值宽高、圆角并交叉溶解内容，文字始终按标称宽度测量裁切避免被压扁闪出省略号；落位后立刻收敛窗口尺寸消除透明触摸死区，落点按真实测量宽度计算。
- **窗口与投影余量**：展开与拖出前先撑大、收起动画放完再缩回；窗口四周预留足够投影 bleed（不裁切 `12dp` 投影），半透明用 `ModulateAlpha` 避免投影被切平。

## 内置浏览器

`phone/browser/AgentBrowser.kt`，全应用一个 WebView：模型调用时挂在屏幕外的窗口里，用户打开浏览器页时挪到手机屏幕上。

- **默认桌面版**，两处都按 1280 个 CSS 像素排（脚本改写页面的 viewport），所以接管前后是同一种排版。标识和客户端提示头要一起改，有的网站只看后者。
- **换布局就换一个新的 WebView**：标识和像素密度在建好以后改不干净；旧元素编号随之失效。截图后视口变了，按坐标点按会被拒绝。
- **息屏只停帧、停定时器，不收掉**；闲置上限按真实时间算，手机睡着也算。`pauseTimers` 管着全应用的 WebView（HTML 预览、Mermaid 图），亮屏或收掉时一定要放开。
- **填表以页面最后留下的内容为准**：先像键盘那样插字，页面退回了再换办法，还不行就报没输进去。

## 浮层与界面测试坑

- **Scaffold 外用 `Window*` 版本**：悬浮层窗口与应用最外层不在 Miuix `Scaffold` 内，对话框/菜单/弹窗必须用 `Window*` 版本且不加页面毛玻璃；`AnchoredMenu` / `AnchoredCardPopup`（`renderInRootScaffold = true`）仅限 Miuix `Scaffold` 内部使用。
- **浮层面板不用 `surfaceContainer`**：深色模式下与面板底色一致无层次，玻璃面板内分组卡改用 `GlassSectionCard`。
- **进程级单例清理**：`ScheduleStore`、`NotifyRuleStore` 为进程级单例，Robolectric 测试前须清空。
