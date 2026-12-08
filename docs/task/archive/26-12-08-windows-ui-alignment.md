# Windows 桌面端界面错位、裁切与提示压边系统性治理

目标：消除 Windows 桌面端 `windows/internal/ui/` 中因容器契约缺失、控件高度分裂、基础控件写死 Tooltip 与焦点环安全区不足引发的界面错位、圆角穿框、提示压边与焦点裁切，并补齐悬停与聚焦几何回归防线。

## 进度

- [x] 治理 `widget/` 共用层系统根因（见「共用组件层根因治理」）
- [x] 清扫 `chatpage/` 的 P0 与 P1 界面错位与提示压边（见「聊天页错位清扫」）
- [x] 清扫 `chatview/` 的 P0 与 P1 排版、描边与焦点裁切（见「聊天视图清扫」）
- [x] 清扫窗口外壳、侧栏、目录选择器与设置子页错位（见「外壳与设置子页清扫」）
- [x] 补齐悬停、聚焦与对齐几何回归测试并核对预览图（见「悬停与聚焦回归防线」）

## 共用组件层根因治理

- **现状**：`windows/internal/ui/widget/` 中存在多项共用根因：`menu.go` 的 `Margin(6, 0)` 上下抵消导致弹出菜单零间距粘连；`menuPanel` 上下留白 6 与子项 `Margin(0, 4)`/`Radius(8)` 不同心且缺少省略与图标防压缩；`list.go` 的 `GroupWith`（`Padding(2, 0)`）配直角 `List.Row` 导致首尾行残角、悬停压细边与焦点环四角断裂；`dialog.go` 的 `Panel` 内 `Scroll` 零边距裁切焦点框、`DialogTitleWith` 滚动区未让出滚动条宽度；`controls.go`/`form.go`/`rows.go`/`notice.go`/`choice.go` 存在控件高度常量缺失、多处漏判 `IsDisabled()`、`SearchField` 左偏 1px 与清除键圆角顶角、`ErrorRow` 双重 Padding 膨胀、`PasswordInput` 34/28 混高、`Notice` 缺裁切与省略号；基础图标按钮写死 `.Tooltip` 导致放在卡片顶部时普遍压边。
- **做法**：
  - 新增 `widget/tooltip.go` 提供 `Tooltip(c, anchor, text, extraGap)` 及 `FlatButtonTip`/`IconButtonTip`/`NavItemTip` 偏移变体，统一卡片顶部提示留白并复用至 `todostrip.go` 与各处顶部按钮。
  - 修复 `menu.go` 菜单偏移为单边 `MarginTop(6)`、`menuPanel` 为 `Padding(4, 0).Clip()` 与 `Radius(8)` 同心，补齐文本省略与图标防压缩。
  - 调整 `GroupWith` 为 `Padding(4, 0)`、可点击 `List.Row` 为 `Margin(0, 4).Radius(RadiusMD).Padding(8, 12)`，既同心又不盖左右细边、完整保留焦点环；同步修复 `ErrorRow` 双重 Padding 与 `Choice` 无障碍角色/禁用态。
  - 为 `Panel` 滚动内容补齐 3 DIP 焦点安全区、`DialogTitleWith` 滚动区预留 `ScrollbarTrack` 宽度、`WideDialog` 增加窗口高度上限。
  - 在 `controls.go`/`form.go`/`notice.go`/`nav.go`/`shape.go` 补齐控件高度常量、`Shape.InnerRadius`、各控件 `!IsDisabled()` 判断、`SearchField` 对齐与清除键同心、`PasswordInput`/`TextButton` 高度一致及 `Notice` 裁切省略。
- **验收**：`windows/internal/ui/widget` 单元测试全部通过，新增菜单间距、卡片对齐、焦点安全区与提示防压边单测通过。

## 聊天页错位清扫

- **现状**：`windows/internal/ui/chatpage/` 中存在 `prompts_input.go` 多选题「可多选」徽章拉伸成全宽灰条、多题步骤栏选中态高出 2 DIP 且无折行挤压、MCP 表单文本标签零间距；`find.go` 顶行按钮与清除键 Tooltip 压穿边框且搜索框与按钮不等高；`attachments.go` 顶部附件与移除键 Tooltip 落入输入框；`composer.go`/`slash.go` 底栏中线错位 3 DIP 且斜杠列表文字偏右 2 DIP、滚动区直角裁切；`savedprompts.go` 列表行左贴边、右侧按钮被滚动条遮挡且焦点环被裁；`usageturns.go` 左右留白 8 vs 20 失衡且刷新键左焦点环被裁；`swarm.go` 成员行比分隔线和折叠行多缩进 4 DIP、告警卡分隔线比内容窄 2 DIP、`meta` 缺 `MinWidth(0)`；`launch.go` 候选按钮间距叠加且缺滚动保护；`artifacts.go` 说明文字左缘 20 不对齐。
- **做法**：逐项对齐边距、高度、折行、圆角与焦点安全区，并对顶部按钮接入 `widget.Tooltip` / `FlatButtonTip` 消除压边。
- **验收**：`chatpage` 单测与预览场景全过，对应 P0/P1 项均有几何断言覆盖。

## 聊天视图清扫

- **现状**：`windows/internal/ui/chatview/` 中 `markdown.go` 代码块正文双重 Padding 致左缘比顶栏右偏 14 DIP 且上下失衡、顶栏按钮焦点环被裁且圆角不同心；`work.go`/`changeview.go`/`peer.go` 贴边按钮缺 `FocusRingOffset(-2)` 致焦点环被 `.Clip()` 全裁；`frame.go` 多段 `cardSegment` 段间画双边框；`changeview.go` 中 `DiffState` 缺背景主题致深色模式色块割裂、截断提示零顶距贴死代码；`math.go` 块公式滚动条遮挡底边 10 DIP；`work.go`/`filepath.go` 详情路径条右偏 10 DIP；`chat.go` `earlierRow` 固定 44px 致两行重试溢出；`rows.go`/`actions.go` 操作排顶距不统一。
- **做法**：消除代码块双重 Padding 与顶栏焦点裁切，按首尾段分别开关 `cardSegment` 上下边框，补齐所有 `.Clip()` 卡片贴边按钮的 `FocusRingOffset(-2)`，为 `DiffView` 传入匹配 `NestedBlock` 的主题色，补齐块公式底部滚动条留白并统一路径条与操作排间距。
- **验收**：`chatview` 单测与预览图确认无错位、无双边框、无焦点裁切与色块割裂。

## 外壳与设置子页清扫

- **现状**：`dirpicker/picker.go` 快捷胶囊在零 Padding 水平滚动区内焦点环被裁、上级键 36 vs 输入框 34、无快捷项时零间距相贴、目录行 `Radius(8)` 与 `ShapeCard(12)` 不同心；`settings.go` `updateBar` 关闭键 Tooltip 压边框且与左侧按钮不等高；`sidebar.go`/`sessionops.go` 底栏按钮 Tooltip 压顶部分隔线、品牌图标偏左 4 DIP、`sessionRow` 滚动贴边焦点被裁；`sidebarsort.go` 「对话」标题行拖拽横线宽出 20 DIP 且首项上沿横线被裁 75%；`claudecfg/memory.go` 加载态双重 16px 留白致切换跳宽 32 DIP；`accounts/accounts.go` 顶部警示条上 24 下 0；`about/about.go` 开源许可箭头错位 4 DIP；`search.go` 页脚左缩进不对齐。
- **做法**：按各页精准修正边距、高度、拖拽横线宽度/首项偏移、Tooltip 偏移与滚动区焦点安全区。
- **验收**：`windows/internal/ui` 及各子包单元测试全过。

## 悬停与聚焦回归防线

- **现状**：预览测试长期避开悬停态，单元测试缺少对齐、圆角留白与 Tooltip 防压边的几何断言。
- **做法**：在 `widget`、`chatpage`、`chatview` 与外壳测试中补充菜单间距、卡片行对齐、焦点安全区、徽章不拉伸、代码块对齐及悬停 Tooltip 位置等确定性几何断言，并重新生成全套浅/深色预览图人工目检。
- **验收**：`go test ./...` 全绿，预览图无错位/压边/穿框，经 `wt land` 通过全仓门禁合入主分支后将本任务文档移入 `archive/`。
