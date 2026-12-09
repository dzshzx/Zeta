# Android 界面写法

Android 端界面采用 Kotlin + Jetpack Compose + Miuix（`top.yukonga.miuix.kmp`，HyperOS 风格），顶栏与对话框采用 `miuix-glass` 的 HyperOS 4 玻璃样式。

## 照什么写

- 组件参数以 Miuix 源码为准（github `compose-miuix-ui/miuix`，克隆一份到本地，对照前先 `git pull`）：`miuix-ui`、`miuix-preference`、`miuix-glass`、`miuix-blur`、`miuix-squircle` 的 `src/commonMain`；组件的样子看 `docs/components/`。
- Miuix 没有的组件与样式缺口统一补在 `ui/components/miuix`。
- 字符串不用 Compose resources，走 Zeta 自己的文字表（见 `docs/i18n.md`）；页面切换由 Zeta 自己管（聊天页上的页面栈 `ui/PageStack.kt`，一层层盖上去的页面用 `SlideInPage`），不用 miuix-nav；页面骨架用 `ui/components/miuix` 的，不再复制。

## Zeta 的补充件

通用零件位于 `ui/components/`，Miuix 扩展零件位于 `ui/components/miuix/`，每种零件只有一份实现，新增共用件也放在这两处。各零件的用途和写法看所在文件的 KDoc，挑选时先看下面「常见的选法」；本节只记 KDoc 之外的约定。

### 滚动

- 整页滚动的页面不加 `Modifier.overflowFade`（有边界的滚动区才加，见下面「常见的选法」）。

### 颜色

- Miuix 配色里没有的槽写成配色对象的扩展，放在 `ui/components/ZetaColors.kt`；业务文件里不写死颜色。
- 颜色怎么选：成句的说明、元信息、能点的图标用 `onSurfaceVariantSummary`（和 Miuix 标准行的副标题同色）；偏淡的 `onBackgroundVariant` 只给分组小标题、字段名、占位的字和图标、路径分隔符、输入中的跳点。状态色只放在图标、圆点、一两个字的状态词上，不把整句染色；要强调一整句时用提示块 `ListNotice`、`NoticeRow`。

### 聊天页输入栏一带

聊天页输入栏底栏的新按钮用 `BarButton`、`BarMenuButton`（`ui/chat/BarButtons.kt`），放进 `Composer` 的 `tools`（右侧固定只留发送/停止/语音键），间距由 `Composer` 统一给。

## 设置页

照 Eta 的设置页：首页是一张按「管什么」分组的入口清单，说明文字放进子页。

- 首页的组和顺序：设备 → 手机与工具 → 通用 → 关于。界面上手机和远程主机都叫「设备」（SSH 的术语照旧：主机指纹、主机密钥、地址里的「用户@主机」）。
  - 设备：手机和各台远程主机各一行（右侧展示默认模型与思考强度或不可用原因），末尾为「添加远程设备」。设备页（`HostSettingsScreen`，配置与账号规则见 `docs/core.md`）两端的工具部分先后一致：新对话默认工具单独一组 → 「命令行工具」（按 `harnessdef.Infos` 的先后，每个工具一行：工具标识、全名，摘要是版本与额度，默认工具标「默认」；设备用不了时灰着，手机版仍能点进工具子页（各项灰着、写明原因），桌面版点不了、组下说明先开「连接」）→ 「这台设备」（不分工具、整台一份：手机版是手机工具、闲置超时、定时任务与通知触发，用不了时灰着；桌面版只有闲置超时，连着时才有这一组）。手机端另含「自定义设备名」与 Linux 环境入口，远程主机另含「连接」开关与自定义设备名；连接、名称、地址、指纹、删除等各端自己的项放在这几组前后。桌面版见 `docs/desktop.md`。
    - 工具子页（`HarnessSettingsScreen`）：新对话默认、账号与额度（`AccountsScreen` 及草稿式编辑页 `RelayScreen`）、自动压缩与自动标题、远程设备的 CLI 更新、该工具的各配置页；对话里的 `/config` 直接打开对话所用工具的这一页。
  - 手机与工具（手机操作、数字助理、浏览器、权限健康）、通用（外观、屏幕常亮、网络图片、朗读、存储、备份）、关于：Zeta 自身的应用级设置。
  - 新入口按职责归入上述分组；每个设置项只在单一位置提供修改入口，其他页面需要时在说明文字中指引跳转。
- 首页的行只写当前状态：右侧值（`PreferenceValue`，出错时红字）或一行状态摘要（账号、下次运行时间），不写这一项是干什么的；也不加组下说明，只有「关于」组下留一行非官方声明（Claude 是 Anthropic 的商标，Zeta 不是 Anthropic 的产品，`Strings.aboutUnofficial`）。
- 子页的行不放图标。摘要最多一行，说这一项是什么或当前状态；要讲清楚的放组下说明（`PreferenceGroup(footer = …)`），一段两三句。
- 设备页下的配置子页（记忆、Skills、MCP、Subagent、工具权限、Antigravity 的几页）读不出来时用 `loadPendingItem`（`ui/setup/ClaudeConfigScreens.kt`）；出错行在时顶栏不放刷新，读不出列表也不放添加。
- 首页上的开关、下拉直接改；要配几项的东西做成子页（`SettingsSubPage` 加一项，在 `SettingsScreen` 子页的 `when` 里加一个分支），首页只留一个带状态的入口。

## 侧栏的会话列表

- 主列表按中枢下发的全局手动顺序固定分「置顶 / 对话」两组展示（归档视图下为「已归档」，排序规则见 `docs/core.md`「会话」），新会话默认排在「对话」首位，后台回复不会让列表跳动。
- 常态主列表长按会话行可直接拖动排序（`ui/pane/SessionReorder.kt`）：长按弹出玻璃菜单，松手停在菜单；不松手直接上下拖则收起菜单、浮起整行玻璃卡，原槽位留空、其余行实时让位。可同组换位，也可跨组拖进置顶或拖回对话（原本无置顶时拖过「对话」标题上方自动现出「置顶」组）；松手先乐观更新本地列表与置顶状态，再经中枢 `move` 写入文件。读屏用户用会话行的无障碍自定义操作「上移 / 下移」调序。
- 长按会话行弹出精简菜单：第一组为「置顶 / 取消置顶」「选择」「结束」（仅运行中显示）和「归档 / 取消归档」，分隔线下为「更多」二级菜单（含「重命名」「复制链接」「导出」「分享」及分隔线下的红色「删除」）。「复制链接」复用中枢生成的侧栏会话链接（`session_link`）。

## 聊天页的图片

- 回答内图片分组由核心与中枢拆解下发（见 `docs/core.md`），Android 端将其排在正文下方；对话内查找使用去除图片标记的正文，复制与朗读使用原文。
- 网络图片在未开启「自动加载网络图片」时，单张和组内各页显示「加载图片」按钮，点击后加载；加载失败且无回退图时显示「图片无法显示」。

## 补上游缺口

- `GlassPopupItem` 的按压高亮上游也是固定圆弧，待上游统一后同步清理。

## 图标

- 先用 Miuix 自带的符号图标（全部样子见 Miuix 仓库的 `miuix-icons-symbol` 源码和 `docs/guide/icons.md`），从 `MiuixSymbolIcons` 取，新图标加进那里。按意思选，不按名字：`ExpandMore1` 是全屏的四个角，向下的折角用 `ZetaIcons.ChevronDown`。玻璃顶栏里的返回键用 `MiuixSymbolIcons.ChevronBackward`。
- Miuix 没有、或者它的是实心而旁边都是线条的，在 `ui/components/miuix/ZetaIcons.kt` 里画（规格在文件开头）；画完看 `tools/shots Icons` 出的 `zeta-icons` 总览图，和开头几个 Miuix 图标比粗细、大小。

## 常见的选法

| 要做的 | 用 |
| --- | --- |
| 设置页 | `MiuixPage(title, onBack, dialogs = { 对话框 }) { item { PreferenceGroup(title, footer) { item { 行 } } } }`，首页和子页的分别见上面「设置页」 |
| 点了进别的页 | `ArrowPreference` |
| 点了执行操作、开对话框 | `BasicComponent(onClick = …)`（不带箭头），右侧值 `endActions = { PreferenceValue(…) }` |
| 点了弹出选值、改值的对话框（时间、日期、间隔、设备名），或进下一页改这一项 | `ValuePickerRow`（`ui/components/miuix/PreferenceRows.kt`：右侧值加箭头；值的颜色和只读的一样，光靠它看不出能点） |
| 对话框里的单选、复选、开关 | `DialogOptionRow` |
| 对话框里一组选项、一个字段的小标题 | `DialogSectionTitle` |
| 开关、勾选、单选、下拉选一个、滑杆 | `SwitchPreference`（加载中 `SwitchLoadingPreference`）、`CheckboxPreference`、`RadioButtonPreference`、`DropdownPreference`（照 Miuix 玻璃下拉行画的下拉行，自己带上页面背景；带「跟随」项的用 `FollowDropdownPreference`）、`SliderPreference` |
| 列表行带开关、点行进编辑页 | `SwitchWithDividerPreference` |
| 分组标题、页面底部说明 | `SmallTitle`、`FooterHint` |
| 卡片、对话框、弹层里的小号说明或报错 | `SmallNote` |
| 页面上单独一句告警、出错；卡片里一块读不出来 | `ListNotice`；`ErrorRow`（卡片里别的要留意的话用 `NoticeRow`） |
| 一排可选的标签、行里的小按钮、只展示的文件名 | `SelectPill`、`ActionPill`、`LabelPill` |
| 有边界的滚动区（等宽块、横排的胶囊、弹层里的列表） | 滚动修饰前紧挨着加 `Modifier.overflowFade`；原样显示的等宽文字直接用 `MonoBlock` |
| 两三个选项切换 | `SegmentedTabs(tabs, selectedIndex, onSelect, modifier, enabled)`；忙着时传 `enabled = false`，要撑满整行传 `Modifier.fillMaxWidth()` |
| 选时间、日期、数字 | 对话框里放几列 Miuix 的 `NumberPicker`（见 `ui/settings/ScheduleWheels.kt` 的 `WheelColumn`） |
| 列表上的搜索 | Miuix 的 `SearchBar` 放进 `MiuixPageScaffold` 的 `topBarBottomContent`，搜索中把列表换成结果列表（见 `ui/settings/NotifyTriggerScreen.kt`） |
| 图标按钮 | `IconActionButton`（玻璃圆钮默认用于顶栏，支持 `busy` 态；平的小圆钮 `FlatIconButton`，复制键 `CopyIconButton`） |
| 按钮 | `ButtonBar(ButtonBarAction(…), ButtonBarAction(…, role = ButtonRole.Primary))`，不直接用 Miuix 的 `TextButton`；列表行里和文字并排的小按钮用 `ActionPill`（最主要的那个动作加 `primary`）；次要操作做成一句 `LinkText` |
| 输入框 | 编辑页里一项一项填的用 `FieldGroup(title, footer) { TextField(…) }`（照 Eta 的角色编辑页：小标题，输入框直接放在页面上、不套卡片），对话框里带标题的 `DialogTextField`，其他用 Zeta 的 `TextField` |
| 跨多个列表项的长卡片分组（文件列表、应用清单、开源库等） | `LazyListScope.cardListGroup(key, title, footer) { item(...); items(...) }` |
| 顶栏、底栏与页面边缘安全区 | 不随键盘抬起的用 `barSafeInsets()`，随键盘抬起的输入底栏用 `barSafeWithImeInsets()`；顶栏、底栏的高度与留白复用 `PageTopBar.kt`、`MiuixBlur.kt` 里的常量 |
| 卡片分组与列表条目共享缩进 | `CardGroupHorizontalPadding`、`CardRowHorizontalPadding`、`CardTextInset`；聊天页、子代理页与数字助理浮窗经 `LocalChatItemInsets` 传正文/卡片缩进，不在调用点逐个手传 `inset` |
| 确认、告知、单行输入 | `ConfirmDialog`（危险操作 `destructive = true`，确认键画成红色；支持 `options` + `content` 槽）、`NoticeDialog`（支持 `content` 槽）、`TextInputDialog`；业务对话框优先使用这些封装，不直接裸调 `PageDialog` 手写边距 |
| 底部弹层（如聊天页 MCP、Prompt、设置选择面板） | `PageBottomSheet(show, onDismissRequest, title, bottomBar)`，放在页面 `Scaffold` 内；纯查看类面板底栏不放纯「关闭/取消」键；选项组包进 `GlassSectionCard` |
| 「更多」菜单 | 顶栏 `TopBarMoreMenu(entries)`，列表行 `RowMoreMenu(说明, entries)`；别的图标点开菜单用 `IconMenuButton(图标, 说明, entries)` |
| 长按菜单 | `LongPressMenu(entries) { 内容 }` |
| 菜单项、挂在别的元素上的菜单 | `MenuItem(文字, 图标, onClick)`，删除这类 `alert = true`；`Box { 元素; AnchoredMenu(show, entries, onDismiss) }`，对齐由锚定、调用方不选 |
| 二级菜单（如模型菜单的「更多模型」） | 那一项写 `MenuItem(文字, summary = 选中的子项, children = 子项)`，点它在旁边弹出下一层（`GlassSecondaryPopup`，头一行点了回到上一层）；两层的选择菜单用 `choiceEntries` |

## 坑

- 悬浮层窗口和应用最外层（比如「放进哪个对话」）不在任何 Miuix `Scaffold` 里，对话框、菜单、弹窗用 `Window*` 版本，而且不给页面毛玻璃。
- 浮层（对话框、胶囊、弹窗这类面板）上不用卡片配色 `surfaceContainer`：深色下它和面板底色一样，分不出层次；玻璃面板里的分组卡用 `GlassSectionCard`。
- 换主题时 Miuix 就地改同一个配色对象，`remember(colorScheme)` 会拿到旧颜色；要按具体的颜色值做键。
- 截图测试默认开启 `windowBackdrop = true`（可渲染真实液态玻璃与毛玻璃）；画不出的是平滑圆角（着色器裁剪，块会整块空白，截图里可以临时关掉 `LocalSquircleEnabled`）与公式，这些装到设备上看。`ScheduleStore`、`NotifyRuleStore` 是进程级单例，同一个 JVM 里前面测试留下的数据会串到后面，用到的测试先清空。
