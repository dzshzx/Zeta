# Android 界面约定

组件实现与用法见 `ui/components/` 与 `ui/components/miuix/` 的 KDoc；禁用 `stringResource`、业务文件硬编码 `Color(0x...)`、裸调 `TextButton`/`PageDialog`、`remember(colorScheme)` 已由 `scripts/source-rules.sh` 守门。

## 设计与配色判断

- **上游对照**：组件参数以 `compose-miuix-ui/miuix` 源码为准（对照前先 `git pull`）；缺失组件与样式补在 `ui/components/miuix/`。
- **配色层级**：成句说明、元信息、可点图标用 `onSurfaceVariantSummary`；较淡的 `onBackgroundVariant` 只用于分组小标题、字段名、占位文字/图标、路径分隔符与输入跳点。状态色仅用于图标、圆点或一两个字的状态词，不把整句染色；整句强调改用 `ListNotice` / `NoticeRow`。
- **整页滚动不加 `overflowFade`**：仅在有边界的局部滚动区（等宽块、横排胶囊、弹层列表）加 `Modifier.overflowFade`。
- **图标选义不选名**：优先用 `MiuixSymbolIcons`（注意 `ExpandMore1` 是全屏四角，向下折角用 `ZetaIcons.ChevronDown`，玻璃顶栏返回用 `MiuixSymbolIcons.ChevronBackward`）；自绘图标放 `ZetaIcons.kt` 并用 `tools/shots Icons` 比对粗细。

## 设置页信息密度

- **首页分组顺序**：设备 → 手机与工具 → 通用 → 关于；每个设置项只在单一位置修改，其他页面仅指引跳转。
- **首页行只写当前状态**：右侧值或一行状态摘要，不写功能说明、不加组下说明（仅「关于」组保留 `Strings.aboutUnofficial` 非官方声明）。
- **子页行不放图标**：摘要最多一行，长说明放 `PreferenceGroup(footer = …)`；配置子页加载失败用 `loadPendingItem`，出错时不放顶栏刷新、读不出列表时不放添加。

## 浮层与截图测试坑

- **Scaffold 外用 `Window*` 版本**：悬浮层窗口与应用最外层不在 Miuix `Scaffold` 内，对话框/菜单/弹窗必须用 `Window*` 版本且不加页面毛玻璃。
- **浮层面板不用 `surfaceContainer`**：深色模式下与面板底色一致无层次，玻璃面板内分组卡改用 `GlassSectionCard`。
- **截图测试限制**：Robolectric 截图无法渲染平滑圆角着色器（会整块空白，截图里可临时关 `LocalSquircleEnabled`）与公式；`ScheduleStore`、`NotifyRuleStore` 为进程级单例，测试前须清空。
