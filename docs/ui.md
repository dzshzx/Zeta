# Android 界面写法

Android 端界面采用 Kotlin + Jetpack Compose + Miuix（`top.yukonga.miuix.kmp`，HyperOS 风格），顶栏与对话框采用 `miuix-glass` 的 HyperOS 4 玻璃样式。

## 照什么写

- 组件参数以 Miuix 源码为准（github `compose-miuix-ui/miuix`，克隆一份到本地，对照前先 `git pull`）：`miuix-ui`、`miuix-preference`、`miuix-glass`、`miuix-blur`、`miuix-squircle` 的 `src/commonMain`；组件的样子看 `docs/components/`。
- Miuix 没有的组件与样式缺口统一补在 `ui/components/miuix`；改写自第三方的文件在 `core/about/ThirdParty.kt` 的 `BUNDLED` 中登记。
- 字符串不用 Compose resources，走 Zeta 自己的文字表（见 `docs/i18n.md`）；页面切换由 Zeta 自己管（聊天页上的页面栈 `ui/PageStack.kt`；一层层盖上去的页面都用 `ui/components/SlideInPage.kt`，带返回键时给 `onBack`；页面要带着一个值打开时用带值的写法 `SlideInPage(value) { … }`，值变空就关，退场动画期间仍用最后的值画），不用 miuix-nav；页面骨架用 `ui/components/miuix` 的，不再复制。

## Zeta 的补充件

本节是全部共用零件的清单：通用零件位于 `ui/components/`，Miuix 扩展零件位于 `ui/components/miuix/`，每种零件保持单一实现。新增共用件统一放在此处并在本节登记。以下未注明目录的文件均位于 `ui/components/miuix/`。

### 页面骨架与表面

- `MiuixPage`（列表页）、`MiuixPageScaffold`（内容随意）：页面骨架，内嵌共用 `PageTopBar`，自动录制页面背景供顶栏与弹层做毛玻璃，宽屏时内容居中，键盘弹出时让位；顶栏按钮槽放 `IconActionButton`（自动渲染为玻璃圆钮，`LocalInGlassTopBar`）。
- `PageTopBar`（`PageTopBar.kt`）：页面骨架、聊天页与看图页共用的玻璃顶栏（看图页用 `band` 切为透明底）。直接组合自控渐进模糊背景带（`topBarGlass`，滚离顶部时柔和渐显）与标题/按钮单次测量布局，经 `LocalEdgeBarBackdrop` 供按钮串联采样（同时保留 `LocalPageBackdrop` 给弹出菜单）；毛玻璃停用时滚离顶部铺一条不透明页面底色并柔化下缘。容器本身透传触摸，仅按钮槽、`bottomContent` 和 `titleContent` 里的可点击件拦截触摸（`TopBarTouchTest` 校验）。
- `MiuixBlur.kt`：毛玻璃接线。页面骨架用 `rememberPageBackdrop()` 建这一页的毛玻璃（支持静止冻结，录制范围只录一遍，屏幕上显示的就是录下的这一层），`Modifier.pageBlurSource(backdrop, frozen)` 标出录进背景图的范围，`PageBlurHost(backdrop) { }` 包住要弹东西的槽位（顶栏、内容），五处（`MiuixPageScaffold`、聊天页、侧栏容器、浏览器、看图页）都这么接；盖在录制范围上面的顶/底渐进模糊边栏统一用 `rememberEdgeBarGlass(backdrop)` 加 `Modifier.topBarGlass(glass)` / `Modifier.bottomBarGlass(glass)`，边栏上的玻璃控件通过 `LocalEdgeBarBackdrop`（`glass.buttons`）串联采样；`LocalMiuixBlurEnabled`（默认开启，含 JVM 截图测试；悬浮窗与无需毛玻璃的行为单元测试按需关闭）。
- `Modifier.miuixPageScroll()`（`MiuixPage.kt`）：用 `MiuixPageScaffold` 自己排列表时要的滚动修饰（滚到头的触感、越界回弹）。
- `SlideInPage`（`ui/components/SlideInPage.kt`）：一层层盖上去的页面，写法见上面「照什么写」。`BackHandler`（`ui/components/BackHandler.kt`）：`enabled` 时把返回键、返回手势交给 `onBack`。
- `ConversationSidePaneScaffold`（`ui/components/ConversationSidePaneScaffold.kt`，位移、停靠、摆放和遮罩阴影在同目录的 `PaneDrawer.kt`）：聊天页和左侧会话栏的推移容器，两边由同一个位移推着走；外面一层 Miuix 的 `Scaffold` 是整个窗口的弹窗宿主。
- 表面只有三档（`Surfaces.kt`，照 HyperOS 设置页：浅色是极浅灰的底上放白卡，深色是纯黑的底上放深灰卡）：底板 `baseSurfaceColor()`（页面、侧栏、弹层的底）；分组卡用 Miuix 的 `Card`，要随内容改高度、整张可点、放不进 `Card` 的用 `Modifier.cardSurface()`，卡片里再圈一块（等宽块、文件改动、代码块）用 `Modifier.nestedBlock()`（小一档的 12dp 超椭圆、半透明中性底、不描边，内嵌块里不再圈块）；浮在别的东西上面的面板（输入栏一带、悬浮窗的胶囊和结果卡）用 `Modifier.floatSurface(shape)`（分组卡底色加一圈细描边，悬浮窗另加阴影）。侧栏的底、侧栏里的卡片和输入框用 `paneBaseColor()`、`paneCardColor()`、`paneFieldColor()`（深色下各提一档，和聊天页推在一起分得开）。
- `cardListGroup` / `CardListGroupScope` / `CardListSegment`（`CardListSegment.kt`）：几百行的长列表逐行放进 `LazyColumn` 时仍画成一整张卡片；业务侧优先用 `LazyListScope.cardListGroup(key, title, footer)` 自动汇总圆角与底注间距。

### 设置页和列表里的行

- `PreferenceGroup`、`PreferenceValue`、`FooterHint`：设置页的一组（分类标题 `SmallTitle`、卡片、卡片下的说明），设置行右侧的值（状态色用 `color`），卡片下或列表末尾的一段说明（直接放在页面底板上，灰色和卡片里的说明一样是 `onSurfaceVariantSummary`；偏淡的 `onBackgroundVariant` 只给分组小标题这类短标签用）。HyperOS 的卡片里行与行之间不画分隔线。标题加当前值的一行用 `ValueRow`（`ui/settings/SettingsRows.kt`）。值的颜色按行的 `enabled` 走，和能不能点无关：只读的值（版本号、已用时长）和能点的值同色，都是 Miuix 的值色 `onSurfaceVariantActions`；只有禁用的行用禁用灰 `disabledOnSecondaryVariant`（`ValueRow` 把行的 `enabled` 传给 `PreferenceValue`）。
- `DangerRow`（`ui/settings/SettingsRows.kt`）：危险操作的一行（编辑页最下面的「删除…」、停止后台任务），错误色的标题，点了通常弹确认框；不能点时标题变灰，`summary` 写为什么（如「对话的进程已结束」）。
- `LoadingRow`、`EmptyRow`、`NoticeRow`、`ErrorRow`（`PreferenceGroup.kt`）：分组卡片里的一行「正在读取」（右边转圈）；没有内容的一行（置灰、不可点，说明写原因或下一步）；和别的行在同一张卡片里的一句要留意的话（行首是 `tone` 色的提示图标，和别的行的行首图标一样大，标题和说明用默认字色）；某一块读不出来的一行（出错的 `NoticeRow`，行尾是重试键）。都放在 `PreferenceGroup` 的 `item { }` 里；整页没有内容用 `PageMessage`。
- `RowEndIconButton`（`PreferenceGroup.kt`）：行尾的图标按钮（重试、编辑），放进行的 `endActions`。它把按钮外框比图标多的那一圈（`IconButtonSize.inset`）让出去，图标的右缘和别的行行尾的内容对齐；图标用读得清的 `onSurfaceVariantSummary`。
- `RowArrow()`（`RowArrow.kt`）：行尾「点进去」的箭头，和 Miuix `ArrowPreference` 行尾的同一个。`ArrowPreference` 的标题和说明只收一段文字，内容要自己排、又要点进去的行用 `BasicComponent`，把它放在 `endActions` 的最后。
- `StepRow`、`StepState`（`StepRow.kt`）：设置卡片里长操作的一步（装环境、维护镜像、导入导出），行尾按状态写「完成」「失败」、百分比或转圈。
- `SettingsIcon(图标)`：设置首页行首的图标，放进行的 `startAction`。
- `DropdownPreference`（`DropdownPreference.kt`）：设置页唯一的下拉选择行，行和弹层照 Miuix 的玻璃下拉行画（菜单从值上长出来）。选一个时传选项和选中序号，存着的值认不出来时照原样显示（`unknownValue`，默认「未知」），不冒充第一项；右边的值和菜单项不一一对应（显示「可读写」、点开是操作）或要分组、二级菜单时传 `entries` 加 `value`。
- `FieldGroup`、`SwitchWithDividerPreference`、`SwitchLoadingPreference`（`InputRows.kt`）：编辑页里的一个输入项（小标题、直接放在页面上的输入框、下面的说明，照 Eta 的角色编辑页；输入框自带底色，不套卡片）；点行进编辑页、右边开关单独管的行（开关前一条竖线）；开关在等异步结果时换成转圈的行。
- `TextField`（`TextFields.kt`）：参数照 Miuix 的 `TextField`，加了 `showClearButton`，光标由 Zeta 管（见「补上游缺口」）；应用代码里的输入框都用它。`title` 是框上方的字段名，`label` 是框里的占位字（举例、写格式），两者不写成一样的字。表单内各字段名（输入框、单选/多选字段）共用 `FieldLabel`（footnote1、`onBackgroundVariant`）。同一容器里的字段名、选项组标题、开关标题共用一条左缘：编辑页上字段名缩进到框里的字，和分组小标题、组下说明一条线；对话框里（`DialogTextField`）字段名对齐框的外缘，和选项组小标题、`DialogOptionRow` 的标题一条线。框的底在页面上是 `secondaryContainer`，在玻璃面板（对话框、玻璃底部面板）上深色取 `tonalFill`、浅色取 `fill8`，放进面板里的 `GlassSectionCard` 也分得出。
- `textBlock`（`TextBlock.kt`）：设置风格的页面里一张卡片放一段能选中的文字（命令、输出、日志、文件预览、许可证全文），卡片上方是分类标题。`mono` 用等宽小字；`chunked` 按换行切段放进列表，用于可能很长的文字；`collapsible` 默认只露几行，末尾一行「展开」。
- `PickerRow`、`PickerList`（`PickerRow.kt`）：弹层、对话框和输入框上方的列表里「点一项选它」的一行（常用指令、斜杠命令、目录浏览）：可选的行首图标、标题、说明、行尾，字号和颜色同 Miuix 标准行。行里的内容对齐所在内容区的左右缘，按下的高亮往两边各伸出 8dp，所以容器两边要留出比 8dp 大的内边距。要滚动时放进 `PickerList`，高亮才不被列表的裁剪切掉。
- `FolderBrowserContent`（`FolderPicker.kt`）：目录浏览对话框的内容：路径输入框、系统选择器链接、子文件夹列表（每行是 `PickerRow`），下面接各对话框自己的说明。
- `StatLine`（`StatLine.kt`）：面板里「名称加数值」的一行（用量弹窗里的 token、费用、额度窗口）：名称用 `onSurfaceVariantSummary` 靠左、太长时省略，数值用默认字色、等宽数字靠右；`valueColor` 只在数值本身要表示状态时换（额度快用完）。

### 按钮、胶囊、菜单与对话框

- `IconActionButton`、`FlatIconButton`、`CopyIconButton`（`IconActionButton.kt`）：只放一个图标的按钮。`IconActionButton` 参数照 Miuix 的 `IconButton`（顶栏的新建、刷新、返回，在顶栏里是玻璃圆钮）；`FlatIconButton(size)` 是平的小圆钮（查找栏、消息下方、排队条），`size` 选 `IconButtonSize` 的四档之一（`Mini`、`Small`、`Medium`、`Large`），不传数；按钮贴着一列内容的边放时，用这一档的 `inset`（外框比图标每边多出的一圈）让出去，图标的边才和那一列对齐；`selected` 是全应用唯一的开启态样子（中性浅灰圆底加正文色图标）；`CopyIconButton` 是点了复制、短暂显示对勾的复制键。图标按钮都从这三个建，不直接用 Miuix 的 `IconButton`、`GlassIconButton`。
- `ButtonBar`、`ButtonBarAction`、`ButtonRole`（`ButtonBar.kt`）：页面、卡片、对话框里所有带字的按钮排，平分整行、次要在左主操作在右，只有一个时就是整行宽的按钮；角色是普通、主操作（主题色底）、危险（普通的底、红字），`busy` 时转圈并禁用。对话框和玻璃底部面板（`OnGlassPanel`）里画玻璃按钮，别处画 Miuix 的普通文字按钮，调用处不选。
- `LinkText`：一句可点的主题色文字（对话框、卡片里不值得占一个按钮的次要操作）。顶栏右侧的操作统一用 `IconActionButton`（玻璃顶栏里是玻璃圆钮，侧栏多选栏里是平面圆钮，支持 `busy` 原位转圈）。
- 小胶囊（`Pill.kt`）：一小块胶囊形淡底里放几个字，可带前置图标。按用户能怎么用分三种，外形一样（32dp 高、`tonalFill` 底、footnote1 字），只在交互和选中色上不同：`SelectPill` 可选中（一排筛选项、开关、多选的星期几），选中时主题色实底加反白字；`ActionPill` 点了做一件事（跳到某个目录、载入更早的消息、行尾的登录和重连），可以有载入态 `loading`，一处里最主要的那个动作加 `primary`（主题色实底）；`LabelPill` 只展示（文件名、图片取不到这类说明），可以点了复制，可带尾部内容。胶囊统一限宽 240dp（`PillMaxWidth`），`SelectPill` 窄一档是 160dp（一排里并列几个，长名字也要给旁边留出位置），字放不下时省略。`TextTag` 是比胶囊小一档的纯文字标签，标在名字旁边说明属性（频道、工具名，`mono` 用等宽字）。
- `DropdownPill`（`Menus.kt`）：带下拉箭头的入口（设备切换、Agent 和模型切换），显示当前选的值，和同一个 `Box` 里的 `AnchoredMenu` 配着用。至少 38dp 高，底色和小胶囊同一档 `tonalFill`，下拉箭头与行尾/折叠箭头统一用 `onSurfaceVariantActions`，最宽也是 240dp（`PillMaxWidth`），名字太长时省略名字、箭头留着；不给 `cornerRadius` 是胶囊（聊天页中间），给了是这一档圆角的超椭圆矩形（侧栏顶部，和旁边的入口块并排）。它的菜单写 `AnchoredMenu(…, coverAnchor = true)`：菜单至少和入口一样宽（不超过菜单最宽），盖住整个入口，入口两头不从菜单两边露出来；别的锚不用。
- `SegmentedTabs`（`SegmentedTabs.kt`）：两三个选项切换的分段标签，补的缺口见「补上游缺口」。
- `MenuItem`、`MenuEntry`、`AnchoredMenu`、`TopBarMoreMenu`、`RowMoreMenu`、`IconMenuButton`（`Menus.kt`）、`LongPressMenu`：菜单的一项和一组；挂在胶囊、按钮、标题上的玻璃菜单（照 Eta：Miuix 的 `GlassTransformPopup` 和 `GlassPopupItem`，从锚上长出来、盖住锚，图标在文字前，警示项文字和图标都是红色，二级菜单是 `GlassSecondaryPopup`，打开时一级菜单只盖一层蒙层、不缩小，两层左右对齐）；顶栏（各页都用 `TopBarMoreMenu`）和列表行里的「更多」；长按内容弹出的菜单（不吃掉普通点按，没有 Miuix `Scaffold` 的浮窗里用 `LocalLongPressMenuEnabled` 关掉）。
- `PageDialog`、`ConfirmDialog`、`NoticeDialog`、`TextInputDialog`、`DialogTextField`、`DialogSummaryText`（`Dialogs.kt`）：玻璃对话框（模糊页面背景；外框固定 `ZetaCorner.Sheet` 32dp 圆角、外边距左右 12dp / 底 8dp 与输入浮岛及底部面板同底对齐；居中的标题折行时各行排得一样长，不让末行只剩一两个字；说明按普通段落断行，排出来一两行居中、超过两行左对齐，长说明照样传 `summary`，不挪进 `customContent` 自己排；排在别的内容后面的另一段说明用 `DialogSummaryText`，同一条规矩），对话框里带标题的输入框（`title` 在框上方，框里的占位字只在给了 `hint` 时有，不拿标题顶替）。对话框内容左右与底部留白为 `DialogContentPadding`（16dp，与 32dp 外壳 − 16dp 得到 16dp 连续圆角按钮同心）。
- `DialogOptionRow`（`DialogRows.kt`）：对话框与半屏弹层里的单选、复选、开关行（`kind`），单选常驻圆形单选框、多选常驻圆角方形复选框、圆圈首行顶部对齐、选中带柔和主题色底，支持 `badge` 克制小签（如「推荐」）、行内代码底块与 `showDivider` 细分割线，放在 `PageDialog`、`ConfirmDialog` 或 `PageBottomSheet` 的 `GlassSectionCard` 里。`DialogSectionTitle(title, annotatedTitle, summary, error, badge)`：问答或确认弹层里一组选项的全宽深色半粗体题干标题（字号高于下方选项），需要补充规则（如「可多选」）时在下方附中性 `TextTag`，下面可接说明或报错。

### 状态与提示

- 状态语义（`ui/components/StatusTone.kt`）：`StatusTone` 是状态的几种语义（进行中、成功、出错、警告、等待用户、中性、停用、用户接管），取色只有两个入口，警告色也只在这里：画圆点、圆环、记号、进度条、描边用 `statusColor(tone)`，铺成淡底用 `colors.tintFill(statusColor(tone), 比例)`（比例是主题蓝在这里取的值，别的颜色按自己的明暗换算，一排不同颜色的淡底轻重一致；提示块的底 `noticeSurface` 就这么取），写字用 `statusTextColor(tone)`（浅色下警告和成功的字另取调深的一档，其余语义两者相同）。各页面只写「自己的状态 → 语义」的映射（不上色时映射成 null，取色用带默认色的那个），不直接拿 `primary`、`error`、`success` 给状态上色。圆点加短文字用 `StatusDotLabel`，只要圆点用 `StatusDot`（`StatusDot.kt`），两种颜色由组件自己取。
- `StatusMark`（`ui/components/StatusMark.kt`）：圆形状态记号。`StatusMarkKind` 定形状和颜色（进行中、后台还在跑、等用户、用户接管、完成、空闲），除「完成」是实心圆加对勾外都是一圈细环、环里各画一样东西，不靠颜色也分得开；`StatusMarkSize` 只有两档（`Compact` 12dp 跟一两个字的状态词并排，`Regular` 16dp 放列表行首），调用处不给数字。
- `StatusDot`、`StatusDotLabel`、`StatusDotLabelIndent`（`ui/components/StatusDot.kt`）：圆点后面跟名字（MCP 服务器、成员）时只用圆点；跟一句短的状态字时用 `StatusDotLabel`，字默认和点同色，`mutedText` 时只让点带颜色；下面另起一行要和字对齐时缩进 `StatusDotLabelIndent`。圆点大小、间距、字号都定在零件里。
- `NoticeBlock`、`ListNotice`（`ui/components/NoticeBlock.kt`）：页面上一句要留意的话（告警、出错、功能用不了）。`tone` 决定图标和极淡的底色（深色下淡底叠在分组卡的深灰上，不比卡片暗），`permission` 表示缺权限、安全类的提醒，图标换成盾牌，正文始终用默认字色，`summary` 是下面小一号的补充（后果、怎么处理），`onClick` 时整块可点、行尾带箭头。`ListNotice` 是放进页面列表的那个（左右和分组卡片对齐，下面留出和下一组的间距）：页面上单独一句告警或出错都用它，不用带颜色的说明文字；分组卡片里的一行用 `NoticeRow`。聊天里 Markdown 的提示块和它共用表面 `Modifier.noticeSurface`。
- `PageMessage`（`PageMessage.kt`）：整页或整块用不了、没有内容时居中放的说明：标题、一段话、还在检查时的转圈、操作、最底下一句小字，各项都可以没有。
- `LoadingSpinner`、`LoadingPlaceholder`、`TypingIndicator`、`TypingRow`（`Loading.kt`）：全应用统一的低频转圈（外观、转速同 Miuix `InfiniteProgressIndicator`，走 `rememberIndicatorClock()`）；内容还在取时放在内容位置上的转圈（后面可跟一句说明）；模型在回答、子代理在干活时的三个跳点（只在聊天里表示「在等它」，取数据的等待用转圈）；聊天列表或步骤卡片末尾的等待行（跳点后面跟状态）。
- `SmallNote(text, modifier, error, mono)`：卡片、对话框、弹层面板里的一句小号说明或报错（footnote1，灰色和 Miuix 标准行的副标题一样是 `onSurfaceVariantSummary`，`error` 时行首多一个出错图标（和 `NoticeRow` 同一个圆圈感叹号），字仍是说明色，折行时悬挂缩进）；页面底板上的说明用 `FooterHint`。

### 可折叠块、滚动与动画

- `FoldHeaderRow`、`FoldBlock`、`Chevron`（`FoldHeader.kt`、`Chevron.kt`）：可折叠块的标题行（行首 15dp 图标、标题、行尾内容、展开箭头），分卡片头（`FoldHeaderLevel.Card`）和卡片里的一步（`Step`）两级；`FoldBlock` 是标题行加展开内容一整块。展开内容与标题行同宽（左缘对行首图标、右缘对箭头），由零件摆放，调用处不写缩进。展开箭头全应用只用 `Chevron`：收着朝右、展开朝下；它不带读屏说明，展开、收起由所在那一行的 `onClickLabel` 或看得见的字说。进行中的标题给 `active`，行首图标换主题色、标题轻微呼吸；时间线里弱化的字和图标的颜色取 `rememberWorkInk()`（数字助理浮窗的工作过程那一行也用）。
- `FoldToggleRow`（`FoldHeader.kt`）：卡片末尾展开、收起的一行（「展开」「收起」或带行数的说法，后面跟 `Chevron`，整行可点，footnote1、说明灰），`contentPadding` 让字对齐卡片里正文的左缘；`textBlock` 的长文字和文件改动卡的长对比都用它。
- 展开收起的动画（`ui/components/Fold.kt`）：竖向展开收起用 `FoldEnter`、`FoldExit`（从顶上展开、往顶上收起用 `foldEnter(Alignment.Top)`、`foldExit(Alignment.Top)`），`animateContentSize` 用 `FoldResize`。时长固定（Compose 默认的弹簧内容越高收得越慢），展开收起一段内容都用这几个，不另写时长。
- `Modifier.overflowFade(scrollState, orientation)`（`ui/components/OverflowFade.kt`）：能滚动的内容在还有东西没露出来的那一头渐隐，提示可以往那边滚，也不让字被边缘齐刷刷切掉一半。有边界的滚动区（等宽块、横排的胶囊、弹层里的列表、表格）都加，紧挨着写在 `horizontalScroll`、`verticalScroll` 的前面；整页滚动的页面不加。内容没超出时什么都不加。
- `rememberIndicatorClock(pace)`、`IndicatorPace`、`turn`、`pingPong`、`Modifier.breathing(active)`（`ui/components/IndicatorClock.kt`）：一直循环的提示动画的时钟，用法见下面「坑」；「进行中」的呼吸全应用只有 `breathing` 这一种（状态圆点、可折叠块进行中的标题）。
- 组合里用的几样记忆（`ui/components/Remembered.kt`）：`rememberRetained(value)` 记住最后一个非空值，对话框、页面退场动画期间内容还在；`rememberNow()` 每秒走一次的当前时间，界面在后台时暂停，只在显示时间的那一小块里读；`whileStarted { }` 只在界面看得见时跟着变的值，流式输出时频繁变的状态经它读；`rememberLineHeight(style)` 按样式排一行字的高度，图标、记号放在这么高的框里居中就对着第一行字（`ChatStrip`、`SmallNote` 都用它）。

### 文字、代码与图片

- `MonoBlock`（`MonoBlock.kt`）：卡片或对话框里一段原样显示的等宽文字（工具调用的参数、权限确认里的命令、选项的预览）。外框是内嵌块（`nestedBlock`），不折行，太宽时左右滚，高过 260dp 时上下滚，还有内容的那一头渐隐；能选中。
- 行内代码（`ui/components/InlineCode.kt`）：一句话里夹的一段等宽字，背后按每一行各画一块比行高矮的圆角 `fill8` 底，上下行之间留缝。写字时用 `withInlineCode { }`（前后自动加窄空格撑出留白）；原文两头本来就有字当留白（Markdown 原文的反引号）时用 `markInlineCode(start, end)`，文字一个不变；同样画法、别的字形的底块文字（可点的编号引用）用 `withInlineBlock`。画的时候用 `rememberInlineCodeBackdrop(text)` 加 `Modifier.inlineCodeBackdrop(…)`。
- `MonoFont`（`ui/components/MonoFont.kt`）：随包的等宽字体（JetBrains Mono 无连字版），代码、命令、路径、日志都用它，不用 `FontFamily.Monospace`。
- `Thumbnail`（`Thumbnail.kt`）：固定大小、裁切填满的方形小图（用户消息里的图、输入栏里待发的图），圆角 `ZetaCorner.Nested`，底下垫一层正文色的淡底 `tonalFill`（产物页的图片卡片没出图时也用它）。还在取时只有淡底，取不到（`failed`）时中间放「图片坏了」的图标；`onClick` 一般是看大图，`onRemove` 时右上角有移除键。

### 颜色、圆角与图标

- 配色补充（`ui/components/ZetaColors.kt`）：Miuix 配色里没有的槽，写成配色对象的扩展：`isDark`、`success`；半透明中性底有 `tonalFill`（照 Miuix 玻璃按钮 tonal 比例，浅色 15/255、深色 36/255，用于按钮开启态、小胶囊、下拉胶囊、缩略图占位与深色玻璃输入框）、`fill8`（侧栏卡片提亮、细描边、行内代码与浅色玻璃输入框的底）和 `fill16`（代码块的描边、分隔），另有内嵌块专用的一档 `nestedBlockColor()`（`Surfaces.kt` 里私有，正文色浅色 4%、深色 6%，只经 `Modifier.nestedBlock()` 用）；按钮禁用共用色 `disabledOnTonalFill`、`disabledDestructiveText`，输入框占位色 `fieldPlaceholder`；`textHighlight`（文字选中、查找命中）；`tintFill(color, alpha)` 把状态色、强调色铺成淡底（见上面「状态语义」）；强调色 `accentPurple`；只有一处用、但要和别的颜色分开的 `userBubble`（用户消息气泡）、`diffAdded`（文件改动里新增行的字）、`GestureIndicatorColor`（模拟点按、滑动的指示，原生 View 画，不经配色）。业务文件里不写死颜色。
- 颜色怎么选：成句的说明、元信息、能点的图标用 `onSurfaceVariantSummary`（和 Miuix 标准行的副标题同色）；偏淡的 `onBackgroundVariant` 只给分组小标题、字段名、占位的字和图标、路径分隔符、输入中的跳点。状态色只放在图标、圆点、一两个字的状态词上，不把整句染色；要强调一整句时用提示块 `ListNotice`、`NoticeRow`。
- `SquircleShape`、`AbsoluteSquircleShape`、`ContinuousRoundedShape`、`drawSquircleRect`、`ZetaCorner`（`SquircleShape.kt`）：全端禁用固定圆弧（由 `ShapeSourcesTest` 守卫）。常规卡片、气泡、控件统一用 `SquircleShape` / `AbsoluteSquircleShape` / `drawSquircleRect` 或 Miuix `squircle*`（纯 CPU 路径在悬浮窗下同样生效）；液态玻璃层使用 `clearGlassShape`（`GlassShape`，`smoothing = 1f`）搭配轮廓精确贴合的 `ContinuousRoundedShape`（外描边、裁切、无着色器回退与玻璃面板内的 `GlassSectionCard`、`ButtonBar` 共用，半径高于 `minHalf / 1.528665` 时平滑过渡至圆弧保持同心深度不截停）；正圆与胶囊用 `CircleShape`。圆角统一取语义档位 `ZetaCorner`（`Micro` 4dp、`Compact` 6dp、`Control` 8dp、`Nested` 12dp、`Card` 16dp、`Surface` 20dp、`Panel` 24dp、`Sheet` 32dp），遵循嵌套同心法则 `r_inner = r_outer - padding`（底部浮卡与模态容器统一 32dp：`PageBottomSheet` 32dp 外壳减三边 12dp 留白内嵌 20dp `GlassSectionCard` 与底部按钮、`PageDialog` 32dp 外壳减 16dp 留白内嵌 16dp 按钮、`Composer` 32dp 外壳减左右 14dp 留白与 36dp 底栏圆钮同心），不在页面里手写裸数字。
- `ZetaIcons`：Miuix 没有的图标，照它的画法自己画（见下面「图标」）；`ZetaIcons.gauge(档位, 格数)` 是刻度表，`ZetaIcons.harness(工具名)` 是该工具的标识。

### 聊天页输入栏一带

- `ChatStrip`、`ChatStripList`、`ChatStripItem`、`ChatStripAction`、`ChatStripDivider`（`ChatStrip.kt`）：聊天页输入卡片上方的一条（后台任务、任务清单、编辑提示、排队、后台屏幕），条里点开的清单（折叠展开、限高滚动、边缘渐隐），清单的一行，条上的小图标键，条里的分隔线。输入栏一带的面板（输入卡片、这些条、查找卡片、「别处运行」的说明卡）都是浮层这一档 `chatPanelSurface`（轻阴影加 `floatSurface`，主底栏卡片形状是 `ChatPanelShape`）。
- `ChatStripStatusLines`（`ChatStrip.kt`）：条里「圆点加两行」的那块（后台任务与协同工作板、后台屏幕）：第一行是 `StatusDotLabel`，第二行是正文大小的内容，缩进 `StatusDotLabelIndent` 和第一行的字对齐，圆点挂在字的左边。

聊天页输入栏的底栏另有 `BarButton`、`BarMenuButton`（`ui/chat/BarButtons.kt`）：与发送/停止键同尺寸（36dp）、同透明液态玻璃材质的单色圆形图标按钮，一句说明同时当读屏说明和长按提示。底栏不写字，档位、百分比都在这句说明、菜单和用量弹窗里；新按钮放进 `Composer` 的 `tools`（右侧固定只留发送/停止/语音键），间距由 `Composer` 统一给。

输入框的 Markdown 实时着色在 `ui/chat/ComposerMarkdown.kt`（接入 `outputTransformation`）：保留原文发送，显示时淡化标记符号并应用加粗、斜体、删除线、等宽代码（行内代码绘制圆角底块随输入框滚动）、标题、引用与列表样式；识别规则与用例共用 `client/mdmarks`。用户消息气泡复用同一套 `markdownSourceText` 样式并叠加查找高亮。

## 设置页

照 Eta 的设置页：首页是一张按「管什么」分组的入口清单，说明文字放进子页。

- 首页的组和顺序：设备 → 手机与工具 → 通用 → 关于。界面上手机和远程主机都叫「设备」（SSH 的术语照旧：主机指纹、主机密钥、地址里的「用户@主机」）。
  - 设备：手机和各台远程主机各一行（右侧展示默认模型与思考强度或不可用原因），末尾为「添加远程设备」。点入对应设备页（`HostSettingsScreen`，配置与账号规则见 `docs/core.md`）：上面是新对话默认工具；「编程工具」一组每个工具一行（工具标识、全名，摘要是版本与额度，默认工具标「默认」），点进工具子页（`HarnessSettingsScreen`：新对话默认、账号与额度（`AccountsScreen` 及草稿式编辑页 `RelayScreen`）、自动压缩与自动标题、远程设备的 CLI 更新、该工具的各配置页；对话里的 `/config` 直接打开对话所用工具的这一页）；「这台设备」一组是不分工具的手机工具、闲置超时、定时任务与通知触发；手机端另含「自定义设备名」与 Linux 环境入口，远程主机另含「连接」开关与自定义设备名。
    - 三端设备页的工具部分先后一致：新对话默认工具单独一组 → 「编程工具」（按 `harnessdef.Infos` 的界面名字母序，加工具不用改界面；设备用不了时灰着，手机版仍能点进工具子页（各项灰着、写明原因），桌面版和 iOS 点不了、组下说明先开「连接」）→ 「这台设备」（不分工具、整台一份的设置：手机版是手机工具、闲置超时、定时任务与通知触发，用不了时灰着；桌面版只有闲置超时，连着时才有这一组；iOS 还没有这一组，闲置超时在各工具的配置页里）。连接、名称、地址、指纹、删除等各端自己的项放在这几组前后。桌面版见 `docs/desktop.md`，iOS 在 `DeviceSettingsView.swift`。
  - 手机与工具（手机操作、数字助理、浏览器、权限健康）、通用（外观、屏幕常亮、网络图片、朗读、存储、备份）、关于：Zeta 自身的应用级设置。
  - 新入口按职责归入上述分组；每个设置项只在单一位置提供修改入口，其他页面需要时在说明文字中指引跳转。
- 首页每行行首一个 `SettingsIcon`。
- 首页的行只写当前状态：右侧值（`PreferenceValue`，出错时红字）或一行状态摘要（账号、下次运行时间），不写这一项是干什么的；也不加组下说明，只有「关于」组下留一行非官方声明（Claude 是 Anthropic 的商标，Zeta 不是 Anthropic 的产品，`Strings.aboutUnofficial`）。
- 子页的行不放图标。摘要最多一行，说这一项是什么或当前状态；要讲清楚的放组下说明（`PreferenceGroup(footer = …)`），一段两三句。
- 设备页下的配置子页（记忆、Skills、MCP、Subagent、工具权限、Antigravity 的几页）读不出来时用 `loadPendingItem` / `ConfigLoadErrorRow`（`ui/setup/ClaudeConfigScreens.kt`）：那台用得了时行尾重试；用不了（没有 Linux 环境、没连上）时设备页经 `LocalHostSetup` 给出路，行尾是「去设置」。出错行在时顶栏不放刷新，读不出列表也不放添加。
- 首页上的开关、下拉直接改；要配几项的东西做成子页（`SettingsSubPage` 加一项，在 `SettingsScreen` 子页的 `when` 里加一个分支），首页只留一个带状态的入口。

## 侧栏的会话列表

- 主列表按中枢下发的全局手动顺序固定分「置顶 / 对话」两组展示（归档视图下为「已归档」，排序规则见 `docs/core.md`「会话」），新会话默认排在「对话」首位，后台回复不会让列表跳动。
- 常态主列表支持直接长按拖动排序（`ui/pane/SessionReorder.kt`、`ui/components/miuix/LongPressMenu.kt`）：长按会话行弹出玻璃菜单，松手则停留在菜单；长按后手指不松开直接上下拖动则立即收起菜单，浮起完整一行的液态玻璃卡片（位于 `PageBlurHost(paneBackdrop)` 内，直接采样侧栏列表做毛玻璃透射），原槽位隐身留空、其余行实时平滑让位。支持同组换位与跨组拖进置顶/拖回对话（原本无置顶时拖过「对话」标题上方自动现出「置顶」组），松手先乐观更新本地列表与置顶状态，再经中枢 `move` 写入文件；读屏用户可通过会话行的无障碍自定义操作「上移 / 下移」完成调序。
- 被选中的那一行用透明玻璃底加主色字（`ui/pane/SessionRowGlass.kt`，和顶栏玻璃圆钮同一种材质）：平时是正看着的对话，多选时换成勾上的那些，正看着的不再单独标出。玻璃取样的是列表下面单独录的一层侧栏底色（`RowGlassHost`），列表本身在侧栏毛玻璃的录制范围里，不能拿它取样，否则会自己采自己；毛玻璃关着时退回 `paneCardColor()` 实底。
- 长按会话行弹出精简菜单：第一组为「置顶 / 取消置顶」「选择」「结束」（仅运行中显示）和「归档 / 取消归档」，分隔线下为「更多」二级菜单（含「重命名」「复制链接」「导出」「分享」及分隔线下的红色「删除」）。「复制链接」复用中枢生成的侧栏会话链接（`session_link`）。

## 聊天页的图片

- 回答内图片分组由核心与中枢拆解下发（见 `docs/core.md`），Android 端将其排在正文下方；对话内查找使用去除图片标记的正文，复制与朗读使用原文。
- 一组只有一张时照原样铺开（`ChatImage`）。两张及以上是图片组（`ImageGallery`，`ui/chat/ImageGallery.kt`）：和思考与工具调用的一组（`WorkGroup`）是同一张卡片（`WorkCard`），标题写「N 张图片」，点了收起或展开，默认展开。展开后横向翻页，一次一张，高度跟着当前这张的比例，最高 360dp，更高的等比缩进去；右下角标「2 / 6」。组按第一张图认，流式输出时组里多了图，翻到的页和展开与否都留着。
- 点图全屏看（`ImageViewer`，`ui/chat/ImageViewer.kt`，单张、图片组和用户消息里的缩略图共用）：Miuix 没有现成的看图页，用 Compose 的 Dialog 搭。黑底铺满整屏，铺进刘海区域，状态栏和导航栏透明、图标浅色；里面固定用 Miuix 的深色配色（`darkColorScheme`，主色跟着外面），不随外面的深浅色变。图片层是毛玻璃的录制范围（`pageBlurSource`），上面两条栏包在 `PageBlurHost` 里，后面都是往图片中间渐渐淡掉的毛玻璃，没有分明的边：顶栏是和聊天页一样的玻璃顶栏（渐进模糊），底栏是 `bottomBarGlass`（顶栏那条渐进模糊倒过来，同样的压暗；胶囊透出来的是压暗后的画面，所以浅色的图上也看得清）；毛玻璃关着时（无着色器环境或显式关闭）是从屏幕边往中间淡掉的渐变压暗。顶上是共用的 `PageTopBar`（不折叠），底换成透明，只有返回钮接点按，顶栏后面的图照样能点、能拖：左边玻璃返回钮（`IconActionButton` 加 `MiuixSymbolIcons.ChevronBackward`，和别的页一样），多张时标题是「2 / 6」。底部是「保存到相册」「分享」两个图标（不带文字，名字念给读屏），装在一个玻璃胶囊里（Miuix 的 `GlassFloatingToolbar`），胶囊的中线在导航栏以上 60dp 再加半个导航栏高，底部渐变的毛玻璃和顶栏那条一样高（导航栏以上 62dp），和返回圆钮一套：一样的材质和描边，高 52dp（比返回圆钮大一号），多张时上方是圆点页码（看图页自己画的 `PageDots`）。点一下图，两条栏一起淡出或淡入，打开时露着；双指缩放、双击放大、放大后拖动；没放大时左右滑换一张，放大时不翻页。进出都淡入淡出（关掉了系统的窗口动画）。从图片组打开时从点的那张开始，关掉后组停在最后看的那张。
- 保存和分享用的是查看器显示这张图的那份原始字节：`ImageStore` 取图时把解码前的字节和解码后的图按同一个键各缓存一份（`ImageStore.original`），不重新下载或再找主机要。字节拿不到（还没取到、取不到、已被挤出缓存）或按文件头认不出类型时，两项置灰。类型、文件名在 `core/ImageExport.kt`：文件名用原文件名或网络地址里的文件名，扩展名跟着内容走，取不出名字时是 `Zeta_年月日_时分秒`。保存写进系统相册的 Pictures/Zeta（MediaStore，自己建的条目不用存储权限），成没成都弹一句 Toast；分享把图写到缓存的 `shared_images/`，经本包的 FileProvider（authority `<包名>.images`，只开放这一个目录）交给系统分享面板。
- 网络图片在未开启「自动加载网络图片」时，单张和组内各页显示「加载图片」按钮，点击后加载；加载失败且无回退图时显示「图片无法显示」。

## 回答的流式 Markdown

Android 端每次更新在 `Dispatchers.Default` 上解析回答（`StreamingGfmParserSession.parse`，`ui/markdown/ParserSession.kt`），通过 `CONFLATED` 通道合并积压更新避免阻塞主线程；顶层块为按起始偏移标识的 `@Immutable` 对象，未变化块直接复用以跳过重组。

## 补上游缺口

下面几处是 Miuix 的缺口，Zeta 在本地补着。`MiuixGapsTest` 断言缺口还在：升级 Miuix 后它哪条失败，说明上游已经补上，删掉对应的补丁和那条断言。

- 图标按钮不能点时不变灰，也没有按钮角色（`IconButtonContainer` 不给内容提供 `LocalContentColor`，禁用时不加 `clickable`）。补在 `IconActionButton`：自己换 tint，补上按钮角色和「已停用」。
- 分段标签 `TabRowWithContour` 没有 `enabled`，也不认调用方给的宽度（先 `fillMaxWidth()` 再接 `modifier`，给的宽度不起作用）。补在 `SegmentedTabs`：外面套一层 `Box` 承接 `modifier`，不能点时忽略点击，文字和选中块换成 Miuix 不可用的颜色（`disabledOnSecondaryVariant`、`disabledSecondaryVariant`）。应用代码里的分段标签都用它。`MiuixGapsTest` 只测得出宽度这一条。
- 输入框 `TextField` 的 String 版本把光标初始化在开头，文字从外面改了（清除按钮、调用方重设）以后光标也不跟到末尾：自动聚焦的输入框里打的字插到原有内容前面，点清除后打完第一个字光标又跳回开头。补在 `TextField`（`TextFields.kt`）：用 Miuix 的 TextFieldValue 版本，光标自己管；`TextInputDialog`、`DialogTextField`、`FieldGroup` 里的输入框都用它。应用代码不直接用 Miuix 的 `TextField`（`TextFieldSourcesTest` 断言）。`MiuixGapsTest` 只测得出第一个现象；第二个现象要真的输入法才出现，在设备上验：打开「外观与主题 › 界面缩放」，点清除，依次输入 9、5，应是 95（有缺口时是 59）。
- `GlassShape.createOutline()` 始终返回固定圆弧 `Outline.Rounded`：在 `ClearGlass.kt`（`glassOutlineShape`）、`Dialogs.kt` 与 `Sheets.kt` 回退态改用 `ContinuousRoundedShape`，保证液态玻璃的外描边、内容裁切与无着色器回退都和 `supercircleSdf` 轮廓重合（`MiuixGapsTest` 守护）。
- `GlassDialogButton` 内部硬编码固定圆弧 `RoundedCornerShape(16.dp)`：补在 `ButtonBar.kt`（`GlassBarButton`），复用 `GlassDialogButtonDefaults` 的配色、高度与按压反馈，表面改用 `ContinuousRoundedShape` 与玻璃外壳曲率同源，并按 `LocalPanelButtonCorner` 跟随所在面板同心圆角（`MiuixGapsTest` 与 `ShapeSourcesTest` 守护）。`GlassPopupItem` 按压高亮上游同样为固定圆弧，待上游统一后同步清理。

## 图标

- 先用 Miuix 自带的符号图标（`miuix-icons-symbol`，全部样子见 Miuix 仓库的 `miuix-icons-symbol` 源码和 `docs/guide/icons.md`），从 `MiuixSymbolIcons`（`ui/components/miuix/MiuixSymbolIcons.kt`）取。按意思选，不按名字：`ExpandMore1` 是全屏的四个角，向下的折角用 `ZetaIcons.ChevronDown`。玻璃顶栏里的返回键用 `MiuixSymbolIcons.ChevronBackward`。新图标加进 `MiuixSymbolIcons`，不在界面代码里直接调 `toImageVector()`（它每次都重新解码、新建一个 `ImageVector`）。不用 Material 图标，依赖里没有它。
- Miuix 没有、或者它的是实心而旁边都是线条的，在 `ui/components/miuix/ZetaIcons.kt` 里画，规格写在那个文件开头。画完看 `tools/shots Icons` 出的 `zeta-icons` 总览图，和开头几个 Miuix 图标比粗细、大小；图形出界由同一个测试拦下。

## 常见的选法

| 要做的 | 用 |
| --- | --- |
| 设置页 | `MiuixPage(title, onBack, dialogs = { 对话框 }) { item { PreferenceGroup(title, footer) { item { 行 } } } }`，首页和子页的分别见上面「设置页」 |
| 点了进别的页 | `ArrowPreference` |
| 点了执行操作、开对话框 | `BasicComponent(onClick = …)`（不带箭头），右侧值 `endActions = { PreferenceValue(…) }` |
| 点了弹出选值、改值的对话框（时间、日期、间隔、设备名），或进下一页改这一项 | `ValuePickerRow`（`ui/settings/SettingsRows.kt`：右侧值加箭头；值的颜色和只读的一样，光靠它看不出能点） |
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
| 跨多个列表项的长卡片分组（文件列表、应用清单、开源库等） | `LazyListScope.cardListGroup(key, title, footer, footerModifier) { item(...); items(...) }`，容器自动汇总头尾圆角并给带底注的末行留 `CardFooterGap`（8dp），不再手算 `offset`/`count`/`footerBelow` |
| 顶栏、底栏与页面边缘安全区 | 不随键盘抬起的位置统一用 `barSafeInsets()`（`displayCutout.union(systemBars)`），仅随键盘抬起的输入底栏显式用 `barSafeWithImeInsets()`；顶栏主行高与底留白复用 `PageTopBarRowHeight` / `PageTopBarBottomPadding` / `PageTopBarTotalHeight`，底栏垂直留白复用 `BottomBarVerticalPadding` |
| 卡片分组与列表条目共享缩进 | 卡片外边距 `CardGroupHorizontalPadding`（12dp）、行内边距 `CardRowHorizontalPadding`（16dp）、底板文字缩进 `CardTextInset`（28dp）；聊天页、子代理页与数字助理浮窗复用 `LocalChatItemInsets` 传递正文/卡片缩进，不在调用点逐个手传 `inset` |
| 确认、告知、单行输入 | `ConfirmDialog`（危险操作 `destructive = true`，确认键画成红色；支持 `options` + `content` 槽）、`NoticeDialog`（支持 `content` 槽）、`TextInputDialog`；业务对话框优先使用这些封装，不直接裸调 `PageDialog` 手写边距 |
| 底部弹层（如聊天页 MCP、Prompt、设置选择面板） | 统一用 `PageBottomSheet(show, onDismissRequest, title, bottomBar)`（由容器统一控制区块与底栏间距，置于页面 `Scaffold` 内；保留顶部拖拽条下滑/点暗幕关闭，不自动渲染右上角关闭钮；纯查看类面板底栏不放纯「关闭/取消」键）；选项组包进 `GlassSectionCard` 自动下发标准 16dp `LocalOptionRowPadding` 与嵌套按钮同心圆角，选项指示器与首行文字由 `DialogOptionRow` 按字号行高自动居中 |
| 「更多」菜单 | 顶栏 `TopBarMoreMenu(entries)`，列表行 `RowMoreMenu(说明, entries)`；别的图标点开菜单用 `IconMenuButton(图标, 说明, entries)` |
| 长按菜单 | `LongPressMenu(entries) { 内容 }` |
| 菜单项、挂在别的元素上的菜单 | `MenuItem(文字, 图标, onClick)`，删除这类 `alert = true`；`Box { 元素; AnchoredMenu(show, entries, onDismiss) }`，元素和菜单同在一个 `Box` 里；对齐由锚定、调用方不选：图标按钮（`IconMenuButton`、`RowMoreMenu`）和比菜单宽的锚（整行、整段内容）和它右边对齐、向左展开，其余（胶囊、底栏按钮）和它水平居中 |
| 二级菜单（如模型菜单的「更多模型」） | 那一项写 `MenuItem(文字, summary = 选中的子项, children = 子项)`，点它在旁边弹出下一层（`GlassSecondaryPopup`，头一行点了回到上一层）；两层的选择菜单用 `choiceEntries` |

## 坑

- Overlay 组件（对话框、菜单、弹窗）只在 Miuix 的 `Scaffold` 之内才显示。悬浮层窗口和应用最外层（比如「放进哪个对话」）不在任何 Scaffold 里，用 `Window*` 版本，而且不给页面毛玻璃。对话框放在 `MiuixPage` 的 `dialogs` 里，不放进列表项：列表项滚出屏幕时对话框跟着没了。
- 对话框的自定义内容放 `customContent`，不和按钮栏一起放进 `content`：否则内容不会在面板不够高时自己滚动，按钮栏会被挤出去。
- `PreferenceGroup` 的花括号里不是 composable，`remember`、取字这类调用要写进 `item { }`。
- 浮层（对话框、胶囊、弹窗这类面板）上不用卡片配色 `surfaceContainer`：深色下它和面板底色一样，分不出层次。玻璃面板里的分组卡统一用 `GlassSectionCard`（底色取 `ClearGlass.panelCardColor()`），输入框占位提示统一用 `fieldPlaceholder`，输入框底由 `TextField` 按在不在玻璃面板上自己取（见上面 `TextField`）。
- 换主题时 Miuix 就地改同一个配色对象，`remember(colorScheme)` 会拿到旧颜色；要按具体的颜色值做键。
- 截图测试默认开启 `windowBackdrop = true`（可渲染真实液态玻璃与毛玻璃）；画不出的是平滑圆角（着色器裁剪，块会整块空白，截图里可以临时关掉 `LocalSquircleEnabled`）与公式，这些装到设备上看。`ScheduleStore`、`NotifyRuleStore` 是进程级单例，同一个 JVM 里前面测试留下的数据会串到后面，用到的测试先清空。
- 一直循环的提示动画（转圈、呼吸、闪烁的点）用 `ui/components/IndicatorClock.kt` 的 `rememberIndicatorClock(pace)`，配 `turn`、`pingPong` 换算（「进行中」的呼吸直接用 `Modifier.breathing`，转圈统一用 `LoadingSpinner`），值只在绘制阶段读；呼吸、跳点与边缘流光用默认 `IndicatorPace.Slow`（10 fps / 100 ms 一步），绕圈小点（`LoadingSpinner`、`StatusMark`）用 `IndicatorPace.Fast`（20 fps / 50 ms 一步）；同一窗口内共用唯一一条时钟协程，仅存在慢提示时按 100 ms 唤醒，快慢同屏时按 50 ms 唤醒并在偶数格上 2:1 同相更新慢提示，同屏几处提示不管何时出现都同一相位（`IndicatorClockPhaseTest`）；逐字显现（`RevealCoordinator`）共用 50 ms 格对齐函数，保持 20 fps 同相；不用 `rememberInfiniteTransition`、`infiniteRepeatable` 与 Miuix `InfiniteProgressIndicator`（`IndicatorClockTest` 拦着）：它们每帧要一次新画面，回答进行中整窗按刷新率一直重画，耗电。
