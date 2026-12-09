# Windows 桌面端界面规范收敛与交互重构

目标：消除 `windows/internal/ui/` 中多套容器表面、状态指示、菜单与控件规范互相冲突的问题，解决侧栏选中/悬停混淆与行尾横跳、聊天区输入条带叠罗汉与多处重复播报，并建立防回潮的静态与几何门禁。

## 进度

- [ ] 侧栏色阶、固定尾槽与状态记号收敛（见「侧栏色阶、固定尾槽与状态记号收敛」）
- [ ] 消息流工作组单步扁平化、整行吸顶与运行状态条去重（见「消息流工作组与状态条去重」）
- [ ] 聊天底部收口为单底座与单一附着托盘（见「聊天底部 Composer Dock 重构」）
- [ ] 全端菜单、按钮、色彩、代码块与弹窗列表体系清债（见「全端组件、色彩与菜单体系清债」）
- [ ] 落地 AST/色彩/几何防回潮门禁、同步文档与实机验收（见「防回潮门禁、文档同步与实机验收」）

## 侧栏色阶、固定尾槽与状态记号收敛

- **现状**：
  - `windows/internal/ui/widget/colors.go` 中浅色 `Sidebar` 为 `#F4F5F6`、`Selected` 为 `#E9EAEC`，而 `Hover`（`0x0D000000`）叠在侧栏底色上合成 `#E8E9E9`，比 `Selected` 更暗；加上 `windows/internal/ui/sidebar.go` 行外边距仅 `Margin(0.5, 10)` 且 `hovered || current || open` 同时显示行尾操作键，选中行与悬停行视觉混成一体。
  - `windows/internal/ui/sidebar.go` 将状态记号与条件渲染的 `24×24` 操作键并排摆放，悬停或选中时状态记号左移 `34 DIP` 横向跳动。
  - 同一行左右两端叠加双彩色状态标：行首工具图标右下角手绘 `7×7` 绿点（`sidebar.go`），行尾由 `windows/internal/ui/search.go` 的 `drawMark` 手绘粗蓝旋转点圆环（未用 `widget.SpinnerColored`，且悬停卡片 `rowCard` 重复绘制），草稿前缀借用 `k.Error` 红色；多选勾选框在 `windows/internal/ui/sessionops.go` 中手绘 `18×18` 圆形，与 `widget/choice.go` 的 `4 DIP` 圆角方框规范冲突。
  - `k.Selected` 同时被 `windows/internal/ui/widget/nav.go`（`NavItem`/`NavCount`，用于后台任务与设置侧栏）无描边复用；`widget/icons/more.svg` 为竖三点，与 `docs/desktop.md` 的「…」描述不一致。
- **做法**：
  - 修正侧栏色阶：新增侧栏专用悬停色（不压低全局 `k.Hover`，以免淡化全端白底按钮悬停反馈），将行间距扩大为 `Margin(2, 10)`；浅色选中态采用明确区分于悬停的层级（方案 A 推荐：`#FFFFFF` + `1px Divider` 描边微浮起；备选方案 B：`#E0E3E8` + 左侧 `3px` 竖条，开工前出预览图确认），并同步补齐 `widget/nav.go` 中 `navRow` 的选中态描边与深色模式层级。
  - 固定 `24×24` 行尾槽位消除横跳：多选态渲染 `widget.MarkCheck`（移除 `sessionops.go` 手绘圆框）；非多选态默认展示状态记号，悬停、菜单展开或键盘 `Focused()` 时原地切换为操作键（保住键盘 `Tab` 可达性）；对 `hub.Waiting` 等高优先级待确认状态不因悬停而遮挡提示。
  - 收敛状态记号：将 `search.go` 中 `drawMark` 的 `hub.Answering` 收口为 `widget.SpinnerColored`（显式设 `Size(16, 16)`，悬停卡片 `rowCard` 用 `SpinnerXS` 或 `StatusDotSM` + 短词，并补无障碍 `Label`），同步规范 `Unread`（去除硬编码白色对勾）、`Waiting`、`Background`、`Idle` 四个分支；草稿前缀改为中性或警告色，不再借用 `k.Error`；若移除工具图标右下角 `7×7` 绿点，须先由维护者确认并同步提升 `EndedIcon` 对比度（现行在浅/深底色上仅 `1.88:1` / `2.13:1`）及更新 `docs/desktop.md`。
  - 同步迁移 `windows/internal/ui/statusmark_test.go` 与 `framerate_test.go`，新增侧栏多态零横跳几何测试与「选中 + 相邻行悬停」预览场景。
- **验收**：浅/深色预览图确认侧栏选中与悬停一眼可辨、行尾零横跳、`widget/nav.go` 同步协调，相关单元测试全部通过。

## 消息流工作组与状态条去重

- **现状**：
  - `windows/internal/ui/chatview/work.go` 中仅含 1 步的工作组仍套「父标题 + 同名子行」双层结构，重复展示步骤文案与耗时；展开态通过 `-summaryHeight` 负底边距在右上角叠加独立粘性 `IconChevronUp`（`^`），既遮挡右侧状态、多占 `8 DIP` 高度，又违背 `widget.FoldChevron`（收起 `>`、展开 `∨`）规范；`stepLeadIcon` 进行中呼吸误用 `k.Primary` 而非 `StatusRunning`；`windows/internal/ui/chatview/changeview.go` 的 `editStepRow` 漏画 `ToolFailed` 失败态；耗时标签缺少等宽数字 `tnum`。
  - `windows/internal/ui/chatpage/chatstrips.go` 的 `chatStatusBar` 在三类场景与界面已有承载物重复播报：`TurnPrompt`（下方已弹出 `promptCard`）、`TurnTargetWork`（消息流中对应 `workGroup` 可见）、`TurnTargetAgentTree`/`TurnTargetSwarm`/`TurnTargetTasks`（上方已展示 `taskStrip`）；且使用 `ShapeRow`（10px）浅蓝底边条与 `widget.Badge` 计时胶囊，与相邻 28px 浮板样式割裂。
- **做法**：
  - **单步工作组扁平化**：`len(it.Steps) == 1` 时渲染为单层卡片，消除父子复读；流式 `1 → 2` 步增长时同步迁移展开状态键（`work:<id>` 与 `step:<id>` / `edit:<id>`），避免已展开卡片突然收起；分别兼容 `editStepRow`（补耗时与呼吸动画、避免与 `collapsedChanges` 重复）、`Subagent`（跳页不套折叠壳）、`!expandable` 与 `workImages`。
  - **展开态整行吸顶**：移除 `workGroup` 展开态的 `-summaryHeight` 负底边距与独立浮动 `^` 按钮，改为仅在展开态对 `p.Trigger` 施加 `.Sticky().Top(ch.Top)`，铺不透明 `ch.surface(c)` 底色与吸顶底分隔线，全程复用 `widget.FoldChevronProgress`（`>` ↔ `∨`）；同步修正 `stepLeadIcon` 呼吸色为 `StatusRunning`、`editStepRow` 补齐 `ToolFailed` 状态标、耗时标签统一加 `FontFeatures("tnum")`。
  - **三类重复状态条展示层去重**（保持 `hub/chat/activity.go` 对外契约与 `queueStrip` 的 `act.QueueNote` 不变）：
    - 在 `windows/internal/ui/chatview/chat.go` 封装基于 `ui.List.Visible()` 的工作组运行区可见性方法（不读取构造后恒为 `true` 的 `FollowEnd`，首帧未布局 `last < first` 按 `AtEnd()` 兜底，并避免超长展开工作组仅顶部露出少量像素时误判为可见）；
    - `TurnPrompt` 且下方已渲染 `promptCard` 时抑制 `chatStatus`；
    - `TurnTargetWork` 且对应工作组运行处可见时抑制 `chatStatus`；
    - `TurnTargetAgentTree`/`TurnTargetSwarm`/`TurnTargetTasks` 仅在 `taskStrip` 实际已渲染且指向同一来源时抑制重复行（防止 `s.Process == false` 或 `Swarm.Members` 为空时漏报），并将实时秒表透出到 `taskStrip` 行尾；
    - 保留 `backToBottom` 浮动回底按钮（不因离屏状态条而隐藏，确保任意运行态均可一键回底并恢复跟底）；
    - 去除 `chatStatus` 的带框胶囊计时器，改为等宽弱字（`Mono` + `tnum`）。
- **验收**：更新并全量跑通 `chatview/{chat,alignment,animation}_test.go` 与 `chatpage/{subagent,chatgaps,chat}_test.go`，新增首帧无闪烁及 6 种忙碌场景的去重断言测试，预览图确认无父子复读、无三连播报、无浮动 `^` 遮挡。

## 聊天底部 Composer Dock 重构

- **现状**：
  - `windows/internal/ui/chatpage/chat.go` 在输入栏上方以 `Gap(6)` 独立堆叠 `taskStrip`、`todoStrip`、`queueStrip`、`editStrip`（均用 `ShapeComposer` 28px 圆角 + 独立 `PanelShadow`，单行 44px `todoStrip` 被夹成胶囊）、`chatStatusBar`（10px 无阴影浅蓝条）与 `chatNotices`（8px）；满载时底部高度近 `185 DIP`。
  - `taskStrip` 整行 `ButtonBase` 缺少圆角与悬停/按下态；`todoStrip`（原地展开）与 `taskStrip`（跳转子页）均使用 `>` 箭头，语义混淆；`composer` 内部 `slashList` 与 `attachments`（`12px`）未与外框圆角同心。
- **做法**：
  - 在 `windows/internal/ui/widget/` 建立停靠底座 `DockSurface`（底部唯一承载 `Field` + `Edge` + `PanelShadow` 的主面板，供 `composer`、`promptCard`、`handoffCard` 共用）与无阴影单一附着托盘 `DockTraySurface`。
  - **严格满足 G2 连续圆角几何衔接**：`widget/shape.go` 的延伸系数 `continuousExtent = 1.528665`，若托盘使用 `OpenBottom: true` 贴合底座顶边，左右内缩须 `≥ ceil(r_dock * 1.528665)`，或同步收小底座顶角圆角，或让托盘底边延展至底座顶角弯弧之下并由底座背景遮盖衔接区，彻底避免底角悬空断线。
  - 将 `taskStrip`、`todoStrip`、`queueStrip`、`editStrip` 及需展示的轻量 `chatStatus` 统一收进单一 `DockTray`，每项为 `34 DIP` 紧凑单行、行间用 `1px Divider` 分隔，取消各自独立的 `panel()` 与阴影；`todoStrip` 展开清单直接内嵌在托盘内；为 `taskStrip` 补齐悬停/按下反馈；统一全端箭头语义（`>` 仅用于跳转/定位，原地展开/收起使用 `∨`/`∧` 或 `FoldChevron`）；收敛 `composer` 内部 `slashList` 与 `attachments` 的同心圆角。
- **验收**：满载场景（后台任务 + 待办清单 + 排队消息 + 运行状态）底部仅呈 1 个带阴影底座 + 1 个无阴影托盘，总高度显著降低，底角无悬空缝隙，预览图与 `ui.NewTester` 几何断言全绿。

## 全端组件、色彩与菜单体系清债

- **现状**：
  - **菜单三套并存**：`widget.MenuButton`、`sidebar.go` 的 `PopoverMenu`/`PopoverMenuButton`、以及 9 处直接调用（`widget/notice.go`、`chatpage/{artifacts,mcp}.go`、`chatview/{actions,changeview,rows,peer,work,viewer}.go`）与 `MarkdownLinkMenu`/`markdown.View`/`editor.DiffView`/文本选区间接调用的 Win32 原生 `ContextMenu`。
  - **色彩对比度与表面冲突**：`widget/colors.go` 中深色危险按钮白字配红底（`#FFFFFF` on `#FF6764`）对比度仅 `2.85:1`，浅色 `Tertiary` 在侧栏/选中行仅 `2.69–2.96:1`，浅色 `Success`/`Error` 在选中行与 `StatusFill` 上仅 `2.79–3.20:1`；浮层阴影分裂为 `widget.Shadow` 与私有 `popupShadow`；`chatpage/mcp.go` 在 `WideDialog` 中嵌套整页 `widget.Group`；`settings.go` 的 `updateBar` 混搭 `PopupEdge`+阴影且用 `StatusError` 红点标有新版本；`accounts/accounts.go` 直读 `c.Theme()` 绕开 `StatusColor`。
  - **散装控件与覆写**：7 处对 `Small*Button` 链式覆写 `.MinHeight`（`devices.go:87`、`settings.go:395`、`accounts/relay.go:202,204`、`diag/diag.go:358`、`claudecfg/memory.go:389`、`widget/form.go:72`）；6 套散装徽章/标签（`dirpicker/picker.go`、`artifacts.go`、`attachments.go`、`prompts_input.go`、`launch.go`、`claudecfg/{hooks,skills,mcp}.go`）；3 套选项卡；4 套代码块/等宽块（含 `about/about.go` 自建残缺 `markdown.Theme`、`diag/diag.go` 白卡包日志、`taskpages.go:540` `11.5px` 越界字号）；多处硬编码字重与零散 `.Alpha(...)`。
- **做法**：
  - **菜单收敛**：不采用会丢失 `*ui.Menu` 私有 `EditItems()`、破坏 `.Selectable()` 选区保活与 `Tester.Menu()` 的 `ui.ContextMenuBase` 重写；改为评估在 `App.View` 启用 `c.SetMenuPresentation(ui.PopoverMenus)` 统一收口全部原生右键菜单，并在需要对齐 `k.Hover` 浅灰高亮与连续圆角时在 `mygo` 侧补全局菜单样式钩子。
  - **色彩与表面修正**：保持 `CodeBody` 独立于 `NestedBlock`（防止深色代码块比 `Card`/`Dialog` 更亮）；`DialogBlock` 保留独立，或在合并至 `NestedBlock` 时为 `msgactions.go:410` 与 `prompts.go:165` 补 `1px Divider` 描边；合并 `Shadow` 与 `popupShadow`；修复深色危险按钮及浅色低对比色值；在 `widget/dialog.go` 新增 `DialogList` 替代 `mcp.go` 弹窗内 `widget.Group`；`updateBar` 改用统一浮层与信息色图标（去红点）。
  - **组件与骨架统一**：保留 `widget.Badge`（卡片/顶栏状态与告警胶囊）与 `widget.Tag`（行内 `4px` 标签）分工，清理各地手绘标签与裸文本状态；下划线 Tab 下沉为 `widget.TabBar`；为 `widget/controls.go` 按钮引入统一尺寸选项消除全部 7 处 `.MinHeight` 覆写（不平铺两套新前缀家族）；保持 `claudecfg` 全包一致的顶栏主操作位（`HeaderWith`），仅将 `accounts/relay.go` 底部按钮排改用 `widget.ButtonBarWith`，局部加载/错误统一走 `LoadingRow`/`ErrorRow`/`Notice`/`PageMessage`；`about/about.go`、`diag/diag.go` 与 `claudecfg/memory.go` 复用统一的 Markdown/代码块与 `widget.Body` 规范。
  - **收敛绕行**：在 `widget/` 补 `SystemDark`、`MarkdownBaseTheme`、`EditorTheme` 封装，清理业务层非必要 `c.Theme()`、裸 `FontWeight` 数字、越界 `11.5px` 字号与散装 `.Alpha(...)`。
- **验收**：`widget/specimen_test.go` 与各业务页浅/深色预览图视觉一致，对话框、设置各子页与菜单测试全部通过。

## 防回潮门禁、文档同步与实机验收

- **现状**：`windows/internal/ui/widget/shape_test.go` 目前以行正则守门 `.Radius(...)`，缺少对裸色、裸字重、裸阴影、色彩对比度与关键交互几何的自动化守门；`docs/desktop.md` 需同步更新。
- **做法**：
  - 将 `widget/shape_test.go` 升级为 `go/ast` 门禁（`widget/design_lint_test.go`，不加 `testing.Short()` 跳过），只锁可静态精准判定的红线（连续圆角、非白名单硬编码颜色、裸 `FontWeight` 数字、裸 `.Shadow(`、新增 `PopoverMenu` 等），保留 `widget.Surface` 作为合法连续圆角原语且不误杀公式/空白页大标题；在清债期配存量棘轮清单（新增违规即报错，清零项未删除也报错），清债完成后整表删除。
  - 新增 `widget/colors_test.go` 色彩数学测试：校验侧栏悬停/选中合成色一致性与明度单调差值，并按正文（`≥ 4.5:1`）与图形/大字（`≥ 3.0:1`）分层锁死对比度。
  - 同步更新 `docs/desktop.md`（修正 `IconMore` 图标描述、更新输入区 Dock、侧栏与共用零件表），跑 `ZETA_GATE_FULL=1 bash scripts/check.sh`，并在 Windows 实机安装 `Zeta Dev` MSI 核对亮/暗主题、高 DPI 缩放、长工作组滚动吸顶、侧栏多选与右键菜单。
- **验收**：全量检查通过且变异验证（故意引入裸色值、倒挂悬停色或侧栏横跳）能被测试拦截，Windows 实机走查通过后将本文档移入 `docs/task/archive/`。
