# Android 界面约定

组件实现见 `ui/components/` 与 `ui/components/miuix/`；视觉设计系统与 Stitch Canvas 映射协议见 [docs/design/android-design.md](design/android-design.md)；机械守门清单以 `scripts/source-rules.sh`（确定性禁令）与 `tools/uidlint/` + `scripts/uidlint-budget.txt`（跨行语义槽分包棘轮）为唯一真源。

## Android 公共控件

跨页面的 Compose 控件优先复用 Miuix 原生组件（`BasicComponent`、`ArrowPreference`、`SwitchPreference` 等）；仅在绕过上游真实缺陷（如 `IconActionButton`、`SegmentedTabs`）或跨页语义模板时放入 `ui/components/miuix/`。只服务于一类业务的组合就近放置，例如文件预览的菜单在 `chat/FilePreviewControls.kt`，载入、失败与重试在 `chat/FilePreviewLoad.kt`，手机操作和跨对话工具共用 `setup/McpInstallRows.kt` 中的 `McpInstallPage`，各自的页面只负责连接数据源和提供附加内容。看板收发人、时间、成员行的读屏与跳转由 `tasks/BoardCommon.kt` 统一处理。

| 场景 | 用法 |
|---|---|
| 设置行与操作行 | 优先直用 Miuix `BasicComponent`、`ArrowPreference`、`SwitchPreference`；卡片内自绘操作行沿用 `CardRowPadding`（定义见 `PreferenceGroup.kt`）。 |
| 表单 | 带取消和提交的底部面板用 `ConfirmSheet`。字段未填完用 `confirmEnabled = false`，提交期间用 `busy = true` 同时锁定提交、取消和手势关闭。提交成功再关面板，失败后保留草稿，字段下方用 `SmallNote` 提示错误。滚轮自行滚动时传 `scrollable = false`。 |
| 筛选 | 横向单选且允许再点清除时用 `FilterPillRow`，未选时值为空串。按标识区分选项，成员名和频道名可传 `ignoreCase = true`。筛选项向读屏软件声明单选，已选项可清除。 |
| 标签与说明 | 中性短标签用 `TextTag`，状态标签用 `StatusTag`。卡内说明用 `SmallNote`，默认换行，限制 `maxLines` 后末尾省略。 |
| 内容失效 | 会话已关闭或任务已移除用 `UnavailablePage` 保留顶栏和返回入口。页面仍有其他内容时只在对应分组用 `EmptyRow`。 |

```kotlin
FilterPillRow(nodeFilter, onSelectNode, Modifier.weight(1f)) {
    option("", Strings.agentTreeFilterAll())
    choices.forEach { (id, label) -> option(id, label) }
}
```

## 设计与配色判断

- **上游对照**：组件参数以 `gradle/libs.versions.toml` 锁定版本对应的 `compose-miuix-ui/miuix` tag 源码为准（升级评估时再对照 `main`）；缺失组件与绕过上游缺陷的薄适配补在 `ui/components/miuix/`。
- **表面材质、超椭圆与渲染约束**：
  - 全应用已移除 `miuix-glass` 依赖与 `ClearGlass` 伪透层，禁绝在流式滚动主列表挂载实时背景录制与模糊采样（禁止 `rememberLayerBackdrop`、`layerBackdrop`、`drawBackdrop`）；常驻栏、菜单、独立模态窗与面板统一采用 **HyperOS 4.0 轻量半透明实色（`94%–98%` 校准透光）+ `0.75dp` 方向性描边（`SolidSurface.specularRimBrush()`：浅色为克制冷灰细边、深色为顶部受光高光描边）+ 轻柔浅色环境影**（深色模式停用黑阴影改靠表面明度阶梯与高光描边拉开层次，二级叠层菜单保持 100% 不透明防双层叠透），顶栏滚动保留 `TopBarBand` 五次平滑渐隐色带与底栏渐变对称，底部面板严格保留 32dp 四角悬空卡片形态并锁定 `EXP-B2-SHEET` S1 对比参数，IME 高度下沉至 Layout 阶段计算；侧边抽屉底色（`paneBaseColor()`）回归 `surface`（深色纯黑 `#000000`）。
  - 圆角调用点已全面收敛为 Miuix 原生 `miuix-squircle`（删除假 `SquircleShape`），`ZetaTheme.kt` 统一开启 `LocalSquircleEnabled provides true` 渲染真 G2 连续超椭圆曲线（禁止在业务文件零散开关；核心悬浮面板、胶囊与弹出菜单已经 `SquircleOutlineShape` 的 `clip + background` 绕开 `0.9.5-rc06` `squircleSurface` 的离屏 `RuntimeShader` 层，其余 `Card`/`squircleSurface` 仍受 `0.9.5-rc06` 上游离屏实现约束，待升级上游后一并受益）；页面骨架（`MiuixPageScaffold`）统一采用带平滑渐隐色带的居中 `PageTopBar`，输入框全面基于 `TextField(state: TextFieldState)`；全屏子页进场静止后经 `ProvidePageOcclusion` 挂起底层绘制（并隔离底层返回分发器），收起态 `PaneDrawer` 不做后台空转测量与绘制；流式 Markdown `RevealModifier` 按整字素走硬件轴对齐 `clipRect` 绘制，不用 `saveLayerAlpha` 或凹多边形 `clipPath`。
- **配色层级**：成句说明、报错与元信息保持中性色（正文说明/可点图标用 `onSurfaceVariantSummary`，分组小标题/字段名/占位/路径分隔符/输入跳点用 `onBackgroundVariant`）；仅状态图标、圆点、极短状态词及协同成员「正在做什么」进行中摘要使用状态色，整句强调改用 `ListNotice` / `NoticeRow`。
- **横向溢出与纵向 `overflowFade`**：横向滚动区（代码块、宽表格、块级公式与横向标签栏）禁止在左右边缘叠加渐隐遮罩（避免离屏层与边缘发虚），溢出提示改用轻量统一横向滚动条与非侵入操作条；`Modifier.overflowFade` 仅用于有边界的纵向滚动区，纯实底容器传入 `fadeColor` 改走主画布渐变覆盖、跳过 `saveLayer`。
- **图标选义不选名**：优先用 `MiuixSymbolIcons`（顶栏返回用 `MiuixSymbolIcons.ChevronBackward`；Miuix 符号库不含上下折角，向下/向上折角与细描边下箭头统一用 `ZetaIcons.ChevronDown` / `ZetaIcons.ChevronUp` / `ZetaIcons.ArrowDown`）；自绘图标放 `ZetaIcons.kt`。

- **工具步骤的合并规则两端共用**：改 `hub/chat/items/timeline.go` 的合并、标题、用时或头尾预览规则时，同步改 `ui/chat/WorkTimeline.kt` 并更新共用用例 `hub/chat/items/testdata/timeline.json`。相邻同类步骤（含运行中、失败与实时输出）并成一行，仅带图与子代理保持独立；看着的一步并进合并行时保持展开。Android 仅含 1 步的工作组对齐 Windows 单步直出；多步工作组折叠态不挂历史折叠思考摘要或 Diff 卡片，仅当前活体运行中思考在收起态挂 3 行流式尾窗预览（展开态组头退为组级摘要），合并组展开也不截断。
- **步骤标题行的尺寸与层级以 `FoldHeader.kt` 为单一真源，全仓首行图文对齐以 `FirstLineAlignedRow` 与 `TextLineMetrics` 为单一真源**：图标槽、嵌套圆点槽与竖线断口统一在 `ui/components/miuix/FoldHeader.kt` 定义；`FoldHeaderRow`（`Step` 与 `Card` 两级）、`ChatStripItem`、`SheetTodoRow`、`DialogOptionRow`、`DialogSectionTitle`、`SmallNote(error = true)`、`WorkflowAgentRow`、`AgentListRow`、`NoticeBlock` 均复用 `FirstLineAlignedRow`（基于 `TextLineMetricsSnapshot.fontMetricsCenter` 与 `FirstBaseline` 的闭式无负坐标公式，且仅透传 `content` 的 `FirstBaseline`）。`FoldHeaderLevel.Step` 级右侧计数、状态标签、`BrowserStepButton` 与展开折角全部对齐首行；`TimelineNode` 通过 `LocalStepRailHost`（在 `FoldBlock` 展开子树内清空以隔离嵌套子项）跟踪 `StepNodeIcon` 实际落位坐标绘制竖线断口。`WorkSummaryRow` 直接复用 `FoldHeaderRow`，已完成步骤保持柔灰退后，运行态提亮并带呼吸光晕与统一扫光，失败原因小字保持柔灰不整句染红。页面底色上的块用 `pageBlock`，卡片里的用 `nestedBlock`；流式思考尾部渐隐（`ThinkingTail`）按已知底色走主画布渐变覆盖、跳过 `saveLayer`。
- **三种多代理各有样子**：普通子代理按会话 ID 固定彩色头像，聊天条展开后就能打开对话，完整列表分进行中（含等待）和已结束两组，工作流是状态图标加进度条，协同队伍是带身份图标的头像（`ui/components/CrewParts.kt`）。进展只在输入框上方更新，翻历史、接着聊天都不收起；聊天里只留一行记录。
- **输入框上方的状态只占一行**（`ComposerStatusLane`）：工作流或协同队伍占主位，待办和其余代理（`background.rest`）缩成右侧的圆形标记，不往上叠第二条胶囊；主位点开后只剩它自己。单独展示的子代理点开后在输入框上方展开，底部进入完整列表。底栏纵向预算由 `ChatBottomAwareLayout` 扣除顶栏净空、由 `ChatBottomBar` 统一扣除安全区与键盘后沿 `Constraints` 下传；输入获焦弹起键盘时展开态面板自动收为单行，严禁在任何紧缩态静默隐藏已挂附件或待审批入口。

## 双引擎范围与能力对齐

界面面向 **Antigravity（默认首选）与 Codex** 双引擎设计。7 项 Antigravity 原生能力（动态 `configOptions`、独立 `thought_tokens`、富工具内容、6 态计划优先级、动态多选项权限、结构化 Elicitation、子代理控制）的协议契约以 `docs/core.md` 与 `helper/sessionproto/` 为准。

## 设置页信息密度

- **首页分组顺序**：设备 → 手机与工具 → 通用 → 关于；每个设置项只在单一位置修改，其他页面仅指引跳转。
- **首页行只写当前状态**：右侧值或一行状态摘要，不写功能说明、不加组下说明（仅「关于」组保留 `Strings.aboutUnofficial` 非官方声明）。
- **设置子页行不放图标**（目录浏览页 `RemoteDirPickerScreen` 除外）：摘要最多一行，长说明放 `PreferenceGroup(footer = …)`；配置子页加载失败用 `loadPendingItem`，出错时不放顶栏刷新、读不出列表时不放添加。
- **存储管理页**：分区按 **剩余空间 → Zeta → 对话记录（Antigravity / Codex） → Antigravity（运行缓存 / 孤立残留 / 运行日志） → Codex（运行日志）** 排布；各目录口径与子项明细见 `ui/settings/StorageScreen.kt` 与 `docs/core.md`。

## 状态胶囊

`ui/overlay/OverlayHost.kt` 维护状态胶囊自身的单一紧凑窗口（`TYPE_ACCESSIBILITY_OVERLAY`），仅在后台虚拟屏操作时显示（主屏操作不弹胶囊），稳态绝不常驻全屏透明覆盖窗（以免触发 `FLAG_WINDOW_IS_OBSCURED` 遮挡保护与触摸吞没）；其余独立辅助浮窗（如结果卡 `ResultCardHost`）各自按需挂载，非交互结果卡须保持 `FLAG_NOT_FOCUSABLE` 不抢夺焦点与返回键。

- **三态停靠与半隐体系**（`CapsuleSpot`）：位置按比例记、不记像素（转屏、展开后按 `CapsulePlacement.area` 重算，让开状态栏、挖孔、导航条、侧滑热区与键盘）；几何与动效常量以 `ui/overlay/CapsuleLayout.kt` 为单一真源。
  - **顶中胶囊（`Home`）**：紧凑单/双行，保持 `MicroLens` 与 `ThoughtLine`，展开/补充输入态平滑切换且不叠影。
  - **侧边磁吸挂件（`SideMini` / `docked`）**：无虚拟屏为正圆灵动扣，有虚拟屏为竖向画中画卡片；后台虚拟屏激活且处于 `Home` 未手动拖动时自动归至右上侧边。
  - **贴边半隐光刃耳标（`EdgePeek`）**：拖出外缘超阈值或点击「贴边收起」时收为贴边光刃；任务进入 `PAUSED` / `CONTROLLING` 时自动探出为 `SideMini`。`SideMini` 与 `EdgePeek` 贴边态均须设置精确 `systemGestureExclusionRects` 避免与系统侧滑返回冲突，且两者均置 `OverlayBridge.capsuleDocked = true` 放行超级岛与完成通知。
- **拖动实时流变**：拖动只挂在标题行或紧凑态表面（画布划动只操作后台屏幕），位移按屏幕坐标计算；在紧凑拖动窗内连续插值宽高、圆角并交叉溶解内容，文字按标称宽度测量裁切避免被压扁；落位后立刻收敛窗口尺寸消除透明触摸死区。
- **窗口与投影余量**：展开与拖出前先撑大、收起动画放完再缩回；窗口四周预留投影 bleed，半透明用 `ModulateAlpha` 避免投影被切平。

## 内置浏览器

实现与技术契约见 `phone/browser/AgentBrowser.kt`（全应用共享单一桌面版 WebView、切换布局重建实例、息屏停帧/停定时器且亮屏或回收时成对恢复 `pauseTimers`、表单填写以页面最终保留值为准）。

## 浮层与界面测试坑

- **Scaffold 外用 `Window*` 版本**：悬浮层窗口与应用最外层不在 Miuix `Scaffold` 内，对话框/菜单/弹窗使用 `Window*` 版本（全屏预览查看器 `ImageViewer` / `AgentDisplayView` 为仅有的原生 `Dialog` 例外）；`AnchoredMenu` / `AnchoredCardPopup`（`renderInRootScaffold = true`）仅限 Miuix `Scaffold` 内部使用。
- **浮层面板不用 `surfaceContainer`**：深色模式下与面板底色一致无层次，面板内分组卡改用独立对比底色。
- **进程级单例清理**：`ScheduleStore`、`NotifyRuleStore` 仍为进程级单例，Robolectric 测试前须清空（见 `docs/testing.md`）。
