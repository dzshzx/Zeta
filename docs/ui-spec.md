# Android 端界面规范（现行审计）

本文档记录 Zeta Android 端（`app/` 与 `shared/` 下的 `ui/`、`assistant/`、`ui/overlay/`，不含 `windows/` 与 `ios/`）的现行清单、设计数值、动画、交互与图标。Miuix 自带的组件样式、配色、字号均用 Miuix 默认，本文仅记 Zeta 自行定义或偏离默认的部分；代码里尚未统一的分歧收在文末「六、不一致与待确认」，待产品定夺。

路径简写：

- `app/` = `app/src/main/kotlin/com/dzshzx/zeta/`
- `shared/` = `shared/src/commonMain/kotlin/com/dzshzx/zeta/`
- `shared-android/` = `shared/src/androidMain/kotlin/com/dzshzx/zeta/`

已有规范（本文引用，不重复）：

- 视觉框架、语义色 `ZetaColors`、页面骨架 `MiuixPage`、卡片/弹窗/菜单/按钮/输入框/开关封装、动效与 `IndicatorClock` / `SmoothTextReveal`、图标规则：`docs/ui.md`。
- 截图测试范围、离线渲染限制与验收命令：`AGENTS.md`。
- 以下效果在 JVM 截图测试中无法还原，文中均标 **需真机确认**：毛玻璃与渐进模糊（`MiuixBlur`）、平滑圆角（`SquircleShape` / `squircle*`）、RaTeX 数学公式、无障碍悬浮窗（`TYPE_ACCESSIBILITY_OVERLAY`）与边缘流光、后台虚拟屏帧、MiSans 实机字宽。

---

## 一、清单

### 1.1 顶层 Activity 与根容器

| 入口 | 组成 | 位置 |
|---|---|---|
| `MainActivity` | `ConversationSidePaneScaffold` + `SessionPane`（侧栏）+ `ChatScreen`（主对话）+ `PageStackHost`（滑入子页栈）+ `IntakeChooser`（跨应用分享弹窗） | `app/ui/MainActivity.kt:57,208`、`shared/ui/pane/SessionPane.kt:150`、`shared/ui/chat/ChatScreen.kt:152` |
| `BrowserActivity` | 内置 WebView 浏览器 `BrowserScreen`（透明悬浮顶栏/底栏、前进后退、地址栏、接管帧） | `app/ui/browser/BrowserActivity.kt:103,141` |
| `AssistantActivity` | 透明背景助理浮窗 `AssistantScreen`（边缘流光 + 空闲胶囊/建议问题 + 回复抽屉 + 输入栏）；`ZetaVoiceInteractionSession` 设 `setUiEnabled(false)` 后拉起本 Activity | `app/assistant/AssistantActivity.kt:59`、`app/assistant/AssistantPanel.kt:177`、`app/assistant/ZetaVoiceInteraction.kt:48` |

> `app/phone/browser/OffscreenWindow.kt` 为不可见后台渲染宿主，不计入界面清单。

### 1.2 `PageStack` 各层（`AppPage`，10 层）

定义见 `shared/ui/PageStack.kt:24-53`，分发见 `app/ui/MainActivity.kt:286-342`。

| 层级 | 页面 | 嵌套子页 | 位置 |
|---|---|---|---|
| `Settings` | `SettingsScreen` | 12 个 `SettingsSubPage`（见 1.3）+ 宿主配置页（见 1.4） | `app/ui/settings/SettingsScreen.kt:38` |
| `ClaudeConfig` | `ClaudeConfigPage` | 按需直达 `ToolPermissionsScreen` 或 `HostSettingsScreen` | `app/ui/MainActivity.kt:347` |
| `Linux` | `LinuxScreen` | `LinuxFilesPages`（`LinuxFilesScreen` 含原地预览、`SharedFoldersScreen`）、`LoginScreen(AGY)` | `app/ui/setup/SetupScreens.kt:78`、`app/ui/setup/LinuxFilesScreen.kt:102` |
| `Ssh` | `SshScreen` | — | `app/ui/setup/SshScreen.kt:23` |
| `DiskImage` | `DiskImageScreen` | — | `app/ui/setup/DiskImageScreen.kt:43` |
| `Install` | `EnvInstallScreen` | `LoginScreen(AGY)` | `app/ui/setup/SetupScreens.kt:525` |
| `Login` | `LoginScreen` | — | `app/ui/setup/SetupScreens.kt:735` |
| `RemoteHosts` | `RemoteHostsScreen` | `SshConfigHostsScreen`、`RemoteHostScreen` | `shared/ui/setup/RemoteHostsScreen.kt:65,363,422` |
| `Tasks` | `BackgroundTasksScreen` | `TaskPage`、`SubagentScreen` | `shared/ui/tasks/BackgroundTasksScreen.kt:128,181,260` |
| `Subagent` | `SubagentScreen` | 可递归滑入更深层 `SubagentScreen` | `shared/ui/chat/SubagentScreen.kt:70,130` |

### 1.3 `SettingsSubPage` 各子页（12 页）

定义见 `shared/ui/settings/SettingsSubPages.kt:7-20`。

| 子页 | 组件 | 嵌套子页 | 位置 |
|---|---|---|---|
| `Appearance` | `AppearanceScreen` | — | `app/ui/settings/AppearanceScreen.kt:25` |
| `PermissionHealth` | `PermissionHealthScreen` | — | `app/ui/settings/PermissionHealthScreen.kt:33` |
| `Phone` | `PhoneScreen` | — | `app/ui/settings/PhoneScreen.kt:23` |
| `Diagnostics` | `DiagnosticsScreen` | `DiagLogPage`、`LogTailPage` | `app/ui/settings/DiagnosticsScreen.kt:77,339,458` |
| `Storage` | `StorageScreen` | `ProjectSessionsScreen` | `app/ui/settings/StorageScreen.kt:104,455` |
| `Assistant` | `AssistantSettingsScreen` | — | `app/ui/settings/AssistantSettings.kt:77` |
| `Backup` | `SettingsBackupScreen` | — | `app/ui/settings/SettingsBackupScreen.kt:128` |
| `RemoteHosts` | `RemoteHostsScreen` | `SshConfigHostsScreen`、`RemoteHostScreen` | `shared/ui/setup/RemoteHostsScreen.kt:65,363,422` |
| `License` | `LicenseScreen` | — | `app/ui/settings/AboutScreens.kt:107` |
| `OpenSource` | `OpenSourceScreen` | `ComponentScreen` | `app/ui/settings/AboutScreens.kt:122,177` |
| `Credits` | `CreditsScreen` | — | `app/ui/settings/AboutScreens.kt:251` |
| `Update` | `UpdateScreen` | — | `app/ui/settings/UpdateScreens.kt:95` |

### 1.4 宿主配置页 `HostPage`（13 页）

由 `LocalHostScreen`（`app/ui/settings/HostSettingsScreen.kt:276`）或 `RemoteHostScreen`（`shared/ui/setup/RemoteHostsScreen.kt:422`）承载，`HostPage` 定义见 `app/ui/settings/HostSettingsScreen.kt:44-136`。

| 子页 | 组件 | 嵌套子页 | 位置 |
|---|---|---|---|
| `DefaultEffort` | `DefaultEffortScreen` | — | `app/ui/settings/ClaudeDefaultsPreferences.kt:241` |
| `Accounts` | `AccountsScreen` | `LoginScreen`、`RelayScreen` | `app/ui/settings/AccountsScreen.kt:141`、`app/ui/settings/RelayScreen.kt:143` |
| `Schedules` | `ScheduleScreen` | `TaskEditor` | `app/ui/settings/ScheduleScreen.kt:114,248` |
| `NotifyTriggers` | `NotifyTriggerScreen` | `RuleEditor` → `AppPicker` | `app/ui/settings/NotifyTriggerScreen.kt:167,303,802` |
| `Memory` | `ClaudeMemoryScreen` | `ConfigDocumentEditor` | `app/ui/setup/ClaudeMemoryScreen.kt:61`、`app/ui/setup/ClaudeConfigScreens.kt:152` |
| `Skills` | `ClaudeSkillsScreen` | — | `app/ui/setup/ClaudeSkillsScreen.kt:49` |
| `Mcp` | `ClaudeMcpScreen` | `McpServerDetail` | `app/ui/setup/ClaudeMcpScreen.kt:145,471` |
| `Agents` | `ClaudeAgentsScreen` | `AgentEditor` | `app/ui/setup/ClaudeAgentsScreen.kt:123,356` |
| `ToolPermissions` | `ToolPermissionsScreen` | `McpPermissionDetail` | `app/ui/setup/ToolPermissionsScreen.kt:131,675` |
| `AgySettings` | `AgySettingsScreen` | — | `app/ui/setup/AgySettingsScreen.kt:33` |
| `AgyPlugins` | `AgyPluginsScreen` | — | `app/ui/setup/AgyPluginsScreen.kt:28` |
| `AgyHooks` | `AgyHooksScreen` | — | `app/ui/setup/AgyHooksScreen.kt:41` |
| `AgySidecars` | `AgySidecarsScreen` | — | `app/ui/setup/AgySidecarsScreen.kt:19` |

### 1.5 对话框与全屏弹窗

| 类别 | 组件/场景 | 位置 |
|---|---|---|
| `WindowDialog` | `IntakeChooser`（接收系统分享内容选目标会话） | `shared/ui/chat/IntakeSink.kt:266` |
| 全屏 Compose `Dialog` | `ImageViewer`（图片查看器）、`AgentDisplayViewer`（后台虚拟屏全屏查看） | `shared/ui/chat/ImageViewer.kt:134`、`app/ui/chat/AgentDisplayView.kt:127` |
| 自定义 `PageDialog`（5 个） | `ToolSheet`（工具审批）、`PlanSheet`（计划审批）、`QuestionSheet`（问答表单）、`ElicitationSheet`（MCP 表单）、`ModelPicker`（中转站模型选择） | `shared/ui/chat/PromptSheet.kt:90,165,285`、`shared/ui/chat/ElicitationSheet.kt:63`、`app/ui/settings/RelayScreen.kt:340` |
| 标准 `ConfirmDialog` / `NoticeDialog` / `TextInputDialog` | 覆盖对话（重命名、清空、附件路径、快捷词、分支）、侧栏（删会话、多选删、重命名、导出）、任务页、浏览器、设置/设备（含 `DeviceNameDialog` `shared/ui/settings/SettingsRows.kt:78`）、Linux/配置页（含 12 处复用 `ConfigNoticeDialog` `app/ui/setup/ClaudeConfigScreens.kt:103`） | 封装见 `shared/ui/components/miuix/Dialogs.kt` |

### 1.6 菜单与弹层

| 类别 | 使用处 | 位置 |
|---|---|---|
| 顶栏/底栏/锚点 `GlassMenu`（10 处） | 对话标题/工具模型切换、对话更多菜单、宿主切换、会话排序、输入框附件/常用语、输入框权限模式、用量面板、浏览器更多菜单、Linux 文件快捷跳转与操作 | `shared/ui/chat/ChatScreen.kt:1075,1134,1181`、`shared/ui/pane/HostSwitcher.kt:90`、`shared/ui/pane/SessionSortButton.kt:42`、`shared/ui/chat/Composer.kt:241,829`、`shared/ui/chat/UsageControls.kt:103`、`app/ui/browser/BrowserActivity.kt:260`、`app/ui/setup/LinuxFilesScreen.kt:327,371` |
| 行内更多 `RowMoreMenu`（4 处） | 常用语、Skills、AGY 插件、AGY Hooks | `shared/ui/chat/SavedPromptsUi.kt:319`、`app/ui/setup/ClaudeSkillsScreen.kt:362`、`app/ui/setup/AgyPluginsScreen.kt:154`、`app/ui/setup/AgyHooksScreen.kt:178` |
| 长按菜单 `LongPressMenu`（4 处） | 用户消息、助手消息、侧栏会话行、Linux 文件行 | `shared/ui/chat/ChatItems.kt:154,283`、`shared/ui/pane/SessionPane.kt:1186`、`app/ui/setup/LinuxFilesScreen.kt:613` |
| 设置下拉 | `DropdownPreference` / `DropdownValuePreference`（含 `FollowDropdownPreference`、`AgyDropdown`） | `shared/ui/components/miuix/PreferenceGroup.kt`、`app/ui/settings/FollowPreferences.kt:25`、`app/ui/setup/AgySettingsScreen.kt:259` |
| 浮层提示 / 内联候选 | `BarTooltip`（底栏长按提示）、`SlashSuggestions`（斜杠命令候选） | `shared/ui/chat/BarButtons.kt:145`、`shared/ui/chat/Composer.kt:330` |

### 1.7 悬浮层窗口与助理浮窗

5 个无障碍悬浮窗均以 `TYPE_ACCESSIBILITY_OVERLAY` 挂在 `WindowManager`，全部 **需真机确认**。

| 窗口 | 载体 | 职责 | 位置 |
|---|---|---|---|
| `ZetaCapsule` | Compose（`OverlayWindow`） | 手机控制执行态胶囊、控制按钮、补充输入、`MicroLens`/`AgentDisplayStage` | `app/ui/overlay/OverlayHost.kt:173`、`app/ui/overlay/StatusCapsule.kt:122` |
| 后台屏实体化窗口（无标题） | Compose（`OverlayWindow`） | 从微缩镜放大到全屏的过渡动画层 | `app/ui/overlay/OverlayHost.kt:370`、`app/ui/overlay/AgentDisplayStage.kt:463` |
| `ZetaEdgeGlow` | Compose（`OverlayWindow`） | 手机控制运行时的全屏边缘流光 | `app/ui/overlay/EdgeGlowHost.kt:121`、`app/ui/overlay/EdgeGlow.kt:61` |
| `ZetaResultCard` | Compose（`OverlayWindow`） | 手机控制完成/失败后的底部结果卡片 | `app/ui/overlay/ResultCardHost.kt:110`、`app/ui/overlay/ResultCard.kt:115` |
| `ZetaGestureIndicator` | 原生 `View` | 模拟点击波纹、滑动轨迹与箭头 | `app/ui/overlay/GestureIndicator.kt:99` |
| 助理浮窗 | `AssistantActivity` | `AssistantEdgeGlow` + `EdgeGlow`、空闲胶囊（`ScreenRow` / `ProblemNote` / `AssistantSuggestionRow`）、回复抽屉（`SheetState` + `TopMiuixSheetShape` + `DragHandle` + `ReplyArea`）、`AssistantInputBar` | `app/assistant/AssistantActivity.kt:115`、`app/assistant/AssistantPanel.kt:177`、`app/assistant/AssistantSheet.kt:154`、`app/assistant/AssistantSurface.kt:140`、`app/assistant/AssistantComposer.kt:84` |

### 1.8 `ui/components` 共用件与布局/主题入口

- `shared/ui/components/miuix/`（18 个文件）：除 `FolderPicker.kt`（目录选择器）外，其余 17 个文件职责与约束见 `docs/ui.md`。
- `shared/ui/components/`（11 个文件）：`BackHandler`、`ConversationPaneMotion`、`ConversationPaneState`、`ConversationSidePaneScaffold`、`Fold`、`IndicatorClock`、`LocalHub`、`MonoFont`、`Remembered`、`SlideInPage`、`ZetaColors`。
- `app/ui/components/`（2 个文件）：`AndroidFonts.kt`（MiSans 字体加载，**需真机确认**）、`LiveFrames.kt`（后台虚拟屏实时帧渲染，**需真机确认**）。
- 设计基座：`shared/ui/layout/AdaptivePageLayout.kt`、`app/ui/app/ZetaTheme.kt`、`app/ui/app/Appearance.kt`。

---

## 二、设计

> 经真机（`xiaomi-17` 浅色模式、100% 缩放）实拍确认：卡片嵌套同心圆角（`16.dp` 外框套 `10.dp` 文件改动卡）、主对话用户气泡（`22/22/4/22.dp` 配 `#EEF2FA`）与底部 `24.dp` 输入卡、行内代码底色 `#1F808080`、以及助理浮窗独立视觉子系统均视觉协调，按规范保留。

### 2.1 主题、缩放、宽屏与毛玻璃

Miuix 主题、基础配色与字体按 Miuix 默认；`ZetaColors` 语义色板与明暗适配见 `docs/ui.md`。以下为 Zeta 自行定义或偏离默认的参数：

| 项目 | 现行值 | 说明 | 位置 |
|---|---|---|---|
| 界面缩放（DisplayScale） | `0.8f`–`1.1f`（步进由设置页提供） | 仅作用于 Activity 内 `ZetaTheme`；悬浮窗读取 `LocalPlatformDensity` 不受缩放影响 | `app/ui/app/Appearance.kt:3-8`、`app/ui/app/ZetaTheme.kt:35-91`、`app/ui/app/ZetaTheme.kt:69-72` |
| 宽屏断点 / 内容最大宽度 | `600.dp` / `800.dp` | 大屏居中限宽 | `shared/ui/layout/AdaptivePageLayout.kt:17-18` |
| 空对话胶囊与层级 | 高度 `38.dp`、底色 `colors.fill4`、下拉箭头 `14.dp` | 共用无状态触发件 `DropdownPill`，按 `机器 > Agent·模型 > 目录` 排布：顶栏放 `HostSwitcher`（单设备自动隐藏），中央放 `AgentModelPill`（`✨ Agent · 模型 ⌄`）与底部路径行（末尾 `12.dp` 淡色 `MiuixIcons.Edit`） | `shared/ui/components/miuix/Menus.kt`、`shared/ui/chat/ChatScreen.kt`、`shared/ui/pane/HostSwitcher.kt` |
| 底栏渐进毛玻璃（`bottomBarGlass`） | 混合强度 `20%`、曲线 `0.25f`、渐变遮罩 `0% / 5% / 16% / 32% / 44% / 50%` | **需真机确认**；未开毛玻璃时回退半透明底色 | `shared/ui/components/miuix/MiuixBlur.kt:80-108` |
| 图片查看器底栏回退透明度 | `0.7f`（`70%`） | 无毛玻璃时使用 | `shared/ui/chat/ImageViewer.kt:101` |
| 悬浮窗特性开关 | 强制关闭 `LocalSquircleEnabled` 与 `LocalMiuixBlurEnabled` | 规避无障碍浮窗层渲染与性能问题（**需真机确认**） | `app/ui/overlay/OverlayWindow.kt:65-68` |

### 2.2 圆角：`ZetaCorner` 实际用法与绕过清单

`ZetaCorner` 定义在 `shared/ui/components/miuix/SquircleShape.kt:35-43`（平滑圆角形态 **需真机确认**）。

| 档位 | 数值 | 实际引用次数 | 使用位置 |
|---|---|---|---|
| `ZetaCorner.XS` | `4.dp` | 1 | `app/ui/chat/AgentDisplayView.kt:84` |
| `ZetaCorner.S` | `8.dp` | 0 | 未使用（同类场景多写死 `8.dp`） |
| `ZetaCorner.M` | `12.dp` | 4 | `shared/ui/chat/ChatScreen.kt:1040`、`shared/ui/chat/Composer.kt:353,509`、`shared/ui/chat/PromptSheet.kt:229` |
| `ZetaCorner.L` | `16.dp` | 2 | `app/ui/chat/AgentDisplayView.kt:167,171` |
| `ZetaCorner.XL` | `20.dp` | 5（含 1 别名 `ChatStripCorner`） | `shared/ui/chat/Composer.kt:135`、`app/ui/chat/AgentDisplayView.kt:67`、`shared/ui/chat/MessageActions.kt:275`、`shared/ui/chat/QueueStrip.kt:65`、`shared/ui/chat/TodoStrip.kt:80` |
| `ZetaCorner.XXL` | `24.dp` | 3（含 1 别名 `ChatPanelCorner`） | `shared/ui/chat/Composer.kt:132,190`、`shared/ui/chat/ExternalSessionNotice.kt:125` |
| `ZetaCorner.XXXXL` | `32.dp` | 0 | 未使用（助理抽屉顶角写死 `32.dp`） |

绕过 `ZetaCorner` 直接写死的圆角（Miuix 常量复用见 `CardListSegment.kt:44-45`、`ResultCard.kt:480`、`CompactButton.kt:57,71`，不计入绕过）：

| 圆角数值 | 出现次数 | 位置与用途 |
|---|---|---|
| `1.dp` / `2.dp` / `3.dp` | 6 | Markdown 分割线/引用条/进度条（`shared/ui/markdown/MarkdownContent.kt:692,379-380`、`shared/ui/chat/UsageControls.kt:330,336`）、微缩镜高亮条（`app/ui/overlay/AgentDisplayStage.kt:158`） |
| `5.dp` / `6.dp` | 4 | 行内标签/徽章（`app/assistant/AssistantReply.kt:298`、`shared/ui/pane/SessionPane.kt:1330`）、`LensCorner`（`app/ui/overlay/AgentDisplayStage.kt:523`）、队列项（`shared/ui/chat/QueueStrip.kt:198`） |
| `8.dp` | 5 | 助理附件、代码/差异卡片内块、队列提示、侧栏徽标（`app/assistant/AssistantReply.kt:373`、`shared/ui/chat/ChatItems.kt:742`、`shared/ui/chat/FileChangeCard.kt:103`、`shared/ui/chat/QueueStrip.kt:125`、`shared/ui/pane/SessionPane.kt:793`） |
| `10.dp` | 4 | 工具输出块、文件差异、目录选择器、Markdown 代码块（`shared/ui/chat/ChatItems.kt:809`、`shared/ui/chat/FileChangeCard.kt:187`、`shared/ui/components/miuix/FolderPicker.kt:33`、`shared/ui/markdown/MarkdownContent.kt:381-382`） |
| `12.dp` | 3 | 助理回复内卡片、对话图片缩略图、常用语条（`app/assistant/AssistantReply.kt:271`、`shared/ui/chat/ChatImage.kt:272`、`shared/ui/chat/SavedPromptsUi.kt:285`） |
| `14.dp` | 6 | 助理用户气泡（`14.dp / 14.dp / 4.dp / 14.dp`，`app/assistant/AssistantReply.kt:234`）、胶囊输入区（`app/ui/overlay/StatusCapsule.kt:709`）、图片占位/预览（`shared/ui/chat/ChatImage.kt:62,155`）、消息内块（`shared/ui/chat/ChatItems.kt:489`）、任务卡片（`shared/ui/tasks/BackgroundTasksScreen.kt:603`） |
| `16.dp` | 3 | 助理问题卡（`app/assistant/AssistantPanel.kt:797`）、`WorkCardShape`（`shared/ui/chat/ChatItems.kt:100`）、侧栏选中行（`shared/ui/pane/SessionPane.kt:1176`） |
| `18.dp` | 2 | 虚拟屏预览外框（`app/ui/overlay/AgentDisplayStage.kt:524`）、后台任务悬浮条（`shared/ui/tasks/BackgroundTasksScreen.kt:535`） |
| `22.dp` | 2 | 主对话用户气泡（`22.dp / 22.dp / 4.dp / 22.dp`，`shared/ui/chat/ChatItems.kt:98`）、胶囊展开外框（`app/ui/overlay/StatusCapsule.kt:753`） |
| `28.dp` / `32.dp` | 2 | 胶囊大态外框（`app/ui/overlay/StatusCapsule.kt:754`）、助理抽屉顶角（`app/assistant/AssistantPanel.kt:117`） |

### 2.3 `ZetaColors` 之外写死的 `Color(0x…)`

#### 业务与界面组件写死色（5 处）

| 颜色值（深色 / 浅色） | 用途 | 位置 |
|---|---|---|
| `0xFF202634` / `0xFFEEF2FA` | 主对话用户消息气泡底色 | `shared/ui/chat/ChatItems.kt:315` |
| `0xFF5BC27A` / `0xFF1E8E3E` | Diff 新增行绿色高亮 | `shared/ui/chat/FileChangeCard.kt:543` |
| `0xFF3482FF`、`0x1F808080` | Markdown 链接蓝、行内代码底色 | `shared/ui/markdown/MarkdownInline.kt:36-37` |
| `0xFF2879FB` | 无障碍手势指示器默认蓝 | `app/ui/overlay/GestureIndicator.kt:159` |
| `0xFF17191E` | 助理输入框停止按钮深色态图标色（与 `colors.content` 同值；浅色态切 `Color.White`） | `app/assistant/AssistantComposer.kt:293` |

#### 助理浮窗独立色板（`app/assistant/AssistantSurface.kt:91-129`，15 槽位）

助理浮窗覆在任意第三方应用之上，不直接用 `MiuixTheme.colorScheme`，独立定义了深/浅两套色板：

| 槽位 | 深色值 | 浅色值 | 用途 |
|---|---|---|---|
| `content` | `0xFF17191E` | `0xFFF7F8FA` | 抽屉底色 |
| `input` / `focusedInput` | `0xF023262E` / `0xFA2B2F39` | `0xF2FAFAFC` / `0xFCFFFFFF` | 输入框常态 / 聚焦态底色 |
| `chipBackground` / `controlSurface` | `0xEB22252D` / `0x1CFFFFFF` | `0xEEFAFAFC` / `0x0F11141A` | 建议胶囊 / 控件底色 |
| `inputPrimary` / `inputSecondary` / `inputTertiary` | `0xF2FFFFFF` / `0xB8FFFFFF` / `0x5CFFFFFF` | `0xEB11141A` / `0xA611141A` / `0x5411141A` | 输入栏主/次/占位文字 |
| `tertiary` / `panelSpecular` / `chipStroke` | `0x36FFFFFF` / `0x29FFFFFF` / `0x1EFFFFFF` | `0x2411141A` / `0xEBFFFFFF` / `0x12000000` | 辅助色、面板高光边、胶囊描边 |
| `idleScrim` / `sheetScrim` | `0x18000000` / `0x59000000` | `0x0A000000` / `0x30000000` | 空闲态 / 抽屉态背景遮罩 |
| `textBottomCushion` | `0x880D1017` | `0x7CF3F5F9` | 底部渐隐垫底 |
| `questionBubble` | `0xFF37393D` | `0xFFE5E7EA` | 助理内用户问题气泡 |

#### 边缘流光极光渐变色（**需真机确认**）

- 手机控制边缘流光（`app/ui/overlay/EdgeGlow.kt:35-39`）：`0xFF7AB8FF` → `0xFFB59CFF` → `0xFFFF9EC7` → `0xFFFFC98A` → `0xFF7AB8FF`。
- 助理入场边缘流光（`app/assistant/AssistantEdgeGlow.kt:62-63,77,84-87,96-100,106-111`）：`0xFF93C5FD`、`0xFFC4B5FD`、`0xFFFFF8EB`、`0xFFF472B6`、`0xFF4F8BFF`、`0xFFA78BFA`、`0xFFFF7AC6`、`0xFFFFE4B5`、`0x0060A5FA`、`0xCC60A5FA`、`0xE6A78BFA`、`0xF2F472B6`、`0xE6F472B6`、`0xFFFFF3DC`、`0xCCFBBF24`、`0x00A78BFA`。

### 2.4 间距、尺寸、描边与字号分布

#### 高频间距/尺寸档位（`.dp`）

| 档位 | 出现频次（约） | 典型用途 |
|---|---|---|
| `10.dp` / `8.dp` / `6.dp` / `12.dp` / `4.dp` | 58 / 56 / 55 / 51 / 43 | 卡片内边距、元素间距、图标与文字间隔（主力档位） |
| `14.dp` / `16.dp` | 26 / 24 | 页面水平边距、卡片分组间距、主要图标尺寸 |
| `20.dp` / `18.dp` / `2.dp` / `3.dp` / `24.dp` / `32.dp` | 中高频 | 按钮内图标（`18.dp`–`20.dp`）、微距（`2.dp`–`3.dp`）、工具栏/头像尺寸（`24.dp`–`32.dp`） |

离群 `.dp` 值（非整数或非主流 2/4 步进）：

- 半像素间距：`9.5.dp`、`10.5.dp`、`10.8.dp`、`11.5.dp`、`14.5.dp`（多见于助理浮窗、输入栏与胶囊微调）。
- 奇数间距：`13.dp`、`15.dp`。
- 细描边：`0.6.dp`、`0.75.dp`、`0.85.dp`、`1.15.dp`（与标准 `0.5.dp` / `1.dp` 并存）。

#### 显式字号覆盖（`.sp`）

正文字号、标题字号默认走 Miuix `MiuixTheme.textStyles`（用 Miuix 默认）。显式覆盖分两类：

- Markdown 排版体系（`shared/ui/markdown/MarkdownStyle.kt:146-271`）：按标题层级、正文、代码块、引用与表格独立设定字号与行高。
- 非 Markdown 零散字号覆盖：存在 `10.5.sp`、`11.sp`、`11.5.sp`、`12.sp`、`12.5.sp`、`13.sp`、`13.5.sp`、`14.sp`、`14.5.sp`、`15.5.sp` 等 0.5sp 步进数值，集中于助理浮窗、胶囊状态条、代码差异卡与侧栏标签。

---

## 三、动画

### 3.1 循环指示动画与 `IndicatorClock` 核对

项目禁止在长驻动画里使用 `rememberInfiniteTransition` / `infiniteRepeatable`（由单测 `IndicatorClockTest` 代码规范检查，`docs/ui.md` 已定规则）。核对结果：**代码库中 0 处 `rememberInfiniteTransition` / `infiniteRepeatable`**。

| 组件 | 时钟机制 | 帧率/周期 | 绘制阶段读取 | 位置 |
|---|---|---|---|---|
| `TypingIndicator` | `rememberIndicatorClock()` | `20 fps`（`50 ms` 步进） | 是（`drawWithCache`/`Canvas`） | `shared/ui/chat/ChatItems.kt:465,476` |
| `PulsingText` | `rememberIndicatorClock()` | `20 fps`（`50 ms` 步进） | 是 | `shared/ui/chat/ChatItems.kt:871,880` |
| `SessionStatusLabel.StatusMark` | `rememberIndicatorClock()` | `20 fps`（`50 ms` 步进） | 是 | `shared/ui/pane/SessionStatusLabel.kt:85,106` |
| `BackgroundTaskStrip` | `rememberIndicatorClock()` | `20 fps`（`50 ms` 步进） | 是 | `shared/ui/tasks/BackgroundTasksScreen.kt:529,544` |
| `StatusCapsule.PhaseIndicator` | `rememberIndicatorClock()` | `20 fps`（`50 ms` 步进） | 是 | `app/ui/overlay/StatusCapsule.kt:561,564,577` |
| `EdgeGlow`（手机控制流光） | `rememberIndicatorClock()` | `20 fps`（`50 ms` 步进） | 是（**需真机确认**） | `app/ui/overlay/EdgeGlow.kt:69,154` |
| `SmoothTextRevealCoordinator` | 独立帧步进（仅积压时运行） | `42 ms`（约 `20 fps`） | 是 | `shared/ui/markdown/SmoothTextReveal.kt:159-163,638` |
| 短时加载 `InfiniteProgressIndicator`（12 处） | Miuix 内置 | 用 Miuix 默认 | 用 Miuix 默认；尺寸分 `16.dp`（1 处：`EarlierHistory.kt:91`）、`20.dp`（8 处）、`24.dp`（2 处：`ClaudeConfigScreens.kt:370`、`LinuxFilesScreen.kt:699`）、未传默认（1 处：`InputRows.kt:76`） | 见左侧及 `StorageScreen.kt:343,434,529`、`UpdateScreens.kt:63`、`ClaudeConfigScreens.kt:128`、`ClaudeSkillsScreen.kt:259,394`、`DiskImageScreen.kt:344`、`SharedFoldersScreen.kt:375`、`AttachPathDialogs.kt:387` |

### 3.2 非循环动画全清单（按用途归类）

> 缩写说明：`FO-SI` = `FastOutSlowInEasing`，`LO-SI` = `LinearOutSlowInEasing`，`FO-LI` = `FastOutLinearInEasing`，`MiuixEnter` / `MiuixExit` = Miuix 缓动曲线。Compose `animate*AsState` / `AnimatedVisibility` / `AnimatedContent` / `Animatable` 均支持中途变更目标时平滑接续（可打断）。

#### A. 进出场

| 场景 | 触发条件 | 时长 / 弹簧参数 | 曲线 | 作用属性 | 可打断 | 位置 |
|---|---|---|---|---|---|---|
| 回到最底浮动按钮 | 列表离底状态变化 | 进 `160 ms` + `180 ms`（`0.82×`）；出 `100 ms` + `120 ms`（`0.86×`） | 默认 `FO-SI` | `alpha`、`scale` | 是 | `shared/ui/chat/ChatScreen.kt:645-652` |
| 图片查看器整体 / 顶底栏 | 打开关闭 / 点击切换显隐 | 整体进 `220 ms` 出 `180 ms`；顶底栏进出均 `200 ms` | 默认 `FO-SI` | `alpha` | 是 | `shared/ui/chat/ImageViewer.kt:141,184-196` |
| 浏览器底部工具栏 / 菜单 | 编辑地址栏显隐 | 进 `fade 150 ms + expandHorizontally 180 ms`；出 `fade 110 ms + shrinkHorizontally 150 ms` | 默认 `FO-SI` | `alpha`、宽度 | 是 | `app/ui/browser/BrowserActivity.kt:238-259` |
| 手机控制结果卡片 | 显示 / 关闭 | 进 `spring(0.86, MediumLow)` + `fadeIn(160 ms)`；出 `slideOut(220 ms)` + `fadeOut(200 ms)` | 弹簧 / 默认 `FO-SI` | `offsetY`、`alpha` | 是 | `app/ui/overlay/ResultCard.kt:187-195` |
| 状态胶囊主体 | 显示 / 隐藏 | 进 `spring(LowBouncy, MediumLow)` + `fadeIn(160 ms)`；出 `slideOut(160 ms)` + `fadeOut(140 ms)` | 弹簧 / 默认 `FO-SI` | `offsetY`、`alpha` | 是 | `app/ui/overlay/StatusCapsule.kt:182-188` |
| 状态胶囊思考文字 | `shown` 变化 | `220 ms` | 默认 `FO-SI` | `alpha` | 是 | `app/ui/overlay/StatusCapsule.kt:589` |
| 边缘流光显隐 | `visible` 变化 | 手机控制按 `revealMs` `tween`；助理进 `140 ms` 出 `260 ms` + 入场时钟 `LinearEasing` | `FO-SI` / `Linear` | `alpha`、进度 | 是 | `app/ui/overlay/EdgeGlow.kt:63-66`、`app/assistant/AssistantEdgeGlow.kt:126-140` |
| 助理整体入场 | Activity 启动 | 延迟 `50 ms`：`entryProgress 240 ms`（`LO-SI`）、`entryAlpha 180 ms`（`FO-SI`）、`scrim 210 ms`（`MiuixEnter`） | 见左 | `offsetY`、`alpha` | 是 | `app/assistant/AssistantPanel.kt:123-154` |
| 助理空闲/回复遮罩与内容显隐 | 态切换 / 首次显示 | 空闲退出 `210 ms`（`MiuixExit`）；回复遮罩 `220 ms`（`LO-SI`）；回复内容 `210 ms` 延迟 `45 ms`（`MiuixEnter`） | 见左 | `alpha`、`offsetY` | 是 | `app/assistant/AssistantPanel.kt:201-210,690-692` |
| 助理建议问题行 / 单个胶囊 | 建议到达或清空 | 整行出 `160 ms`（`FO-SI`）+ `fadeOut(120 ms)`；单项进 `250 ms`（`MiuixEnter`）+ `180 ms`（`FO-SI`）交错延迟 | 见左 | `offsetY`、`alpha` | 是 | `app/assistant/AssistantSuggestionRow.kt:52-60,88-99` |
| 虚拟屏实体化过渡 | 点击微缩镜放大 | 放大 `spring(0.88, MediumLow)`，到位后 `fade 220 ms` | 弹簧 / 默认 `FO-SI` | 尺寸、`alpha` | 否（一次性） | `app/ui/overlay/AgentDisplayStage.kt:475-485` |
| 虚拟屏点击脉冲 / 标记 | 模拟触控事件 | 脉冲 `420 ms`（`FO-SI`）；标记 `tween` | `FO-SI` | 半径、`alpha` | 是 | `app/ui/overlay/AgentDisplayStage.kt:97-101,400-404` |
| 原生手势指示器 | 点击/滑动 | `ValueAnimator`（`0→1` / `1→0`）+ `View.animate()` | 原生插值器 | 半径、`alpha`、轨迹 | 是（`cancel()`） | `app/ui/overlay/GestureIndicator.kt:202,254,263` |

#### B. 展开与收起

| 场景 | 触发条件 | 时长 / 弹簧参数 | 曲线 | 作用属性 | 可打断 | 位置 |
|---|---|---|---|---|---|---|
| 通用折叠规范 `FoldEnter` / `FoldExit` / `FoldResize` | 展开/收起思考块、工具块、文件差异、图库、助理工具块 | 进 `fade 150 ms + expand 180 ms`；出 `fade 110 ms + shrink 150 ms`；`animateContentSize` `150 ms` | 默认 `FO-SI` | `alpha`、高度 | 是 | `shared/ui/components/Fold.kt:18-23`（用于 `ChatItems.kt:161,562,626,669,672`、`FileChangeCard.kt:126,216`、`ImageGallery.kt:72`、`AssistantReply.kt:337`） |
| 队列条 / 待办条展开 | 点击条头 | 箭头旋转 `180 ms`（`0°↔180°`）；列表体 `AnimatedVisibility` | 默认 `FO-SI` | `rotationZ`、高度 | 是 | `shared/ui/chat/QueueStrip.kt:93,122`、`shared/ui/chat/TodoStrip.kt:83,141` |
| 通用折叠箭头 `Chevron` | 思考/工具块展开 | `tween(180 ms)`，`-90°↔0°`（卡片列表收起指向右、展开指向下） | 默认 `FO-SI` | `rotationZ` | 是 | `shared/ui/chat/ChatItems.kt:855` |
| 状态胶囊展开/收起控制区与尺寸 | 点击胶囊 / 让位避让 | 进 `spring(NoBouncy, MediumLow)` + `fadeIn(180 ms, delay 40 ms)`；出 `spring(NoBouncy, Medium)` + `fadeOut(90 ms)`；宽高 `spring(0.86, MediumLow)`；让位出 `180 ms`（`FO-LI`）回 `spring(0.82, MediumLow)`；内区淡入 `180 ms`（延迟 `0`/`60 ms`）淡出 `120`/`90 ms` | 见左 | 高度、宽、`alpha`、`offset` | 是 | `app/ui/overlay/StatusCapsule.kt:203-214,272-296,405-421` |
| 配置编辑器保存栏 `SaveBar` | 脏改显隐 | 进 `fade 150 ms + expandVertically 180 ms`（自顶展开）；出 `fade 110 ms + shrinkVertically 150 ms` | 默认 `FO-SI` | `alpha`、高度 | 是 | `app/ui/setup/ClaudeConfigScreens.kt:538-542` |

#### C. 按压与手势反馈

| 场景 | 触发条件 | 时长 / 弹簧参数 | 曲线 | 作用属性 | 可打断 | 位置 |
|---|---|---|---|---|---|---|
| Miuix 组件按压（`SinkFeedback` / `pressable`） | 按下/松手 | 用 Miuix 默认按压下沉反馈 | Miuix 默认 | `scale` | 是 | Miuix 内置 |
| 助理表面按压（`MiuixPressMotion`） | 按下/松手 | `Animatable` + `spring(dampingRatio, stiffness)` | 弹簧 | `scale` | 是 | `app/assistant/AssistantSurface.kt:233-250` |
| 对话发送/语音按钮按压与放大 | 按住说话 / 禁用态 | 按压缩放 `90 ms`；按住放大 `1.12×` `160 ms`；背景色 `160 ms` | 默认 `FO-SI` | `scale`、背景色 | 是 | `shared/ui/chat/Composer.kt:197-199,648-660` |
| 助理输入栏聚焦与按钮反馈 | 聚焦 / 有字可发 | 聚焦底色 `190 ms`（`LO-SI`）；光晕 `210 ms`（`FO-SI`）；发送钮底色/图标色 `180 ms`（`FO-SI`） | 见左 | 背景色、图标色、`alpha` | 是 | `app/assistant/AssistantComposer.kt:103-111,198-206` |
| 助理拖拽手柄指示 | 拖动手柄 | 宽度 `folmeSpring(0.88, 0.26)`；颜色 `160 ms`；透明度 `140 ms` | Folme 弹簧 / `FO-SI` | 宽度、颜色、`alpha` | 是 | `app/assistant/AssistantPanel.kt:619-633` |
| 助理回复抽屉吸附与橡皮筋回弹 | 松手归位 | 档位吸附 `spring(1.0, stiffness(response))`；超拉回弹 `spring(0.94, stiffness(0.30))`；空闲上拉回弹 `220 ms` | 弹簧 / `FO-SI` | 高度、偏移 | 是 | `app/assistant/AssistantSheet.kt:185-186,269,281`、`app/assistant/AssistantPanel.kt:510` |
| 侧栏抽屉松手归位 | 横滑侧栏松手 | `spring`（无弹跳） | 弹簧 | `offsetX` | 是 | `shared/ui/components/ConversationSidePaneScaffold.kt:190` |
| 结果卡片下拉回弹 | 下拉不足阈值松手 | `spring(NoBouncy, Medium)` | 弹簧 | `offsetY` | 是 | `app/ui/overlay/ResultCard.kt:251` |

#### D. 页面与状态切换

| 场景 | 触发条件 | 时长 / 弹簧参数 | 曲线 | 作用属性 | 可打断 | 位置 |
|---|---|---|---|---|---|---|
| 二级页滑入/滑出 `SlideInPage` | `PageStack` / 嵌套子页压栈出栈 | 进 `slideIn(260 ms, it/3) + fadeIn(200 ms)`；出 `slideOut(220 ms, it/3) + fadeOut(160 ms)` | 默认 `FO-SI` | `offsetX`、`alpha` | 是 | `shared/ui/components/SlideInPage.kt:56-65` |
| 对话发送/停止/语音图标切换 | 输入空/非空/运行中 | 进 `fadeIn(130 ms) + scaleIn(160 ms, 0.72×)`；出 `fadeOut(90 ms) + scaleOut(110 ms, 0.72×)` | 默认 `FO-SI` | `alpha`、`scale` | 是 | `shared/ui/chat/Composer.kt:699-703` |
| 助理发送/停止图标切换 | 输入空/非空/运行中 | 进 `fadeIn(140 ms) + scaleIn(170 ms, MiuixEnter, 0.72×)`；出 `fadeOut(90 ms) + scaleOut(110 ms, 0.72×)` | 进 `MiuixEnter` / 其余默认 | `alpha`、`scale` | 是 | `app/assistant/AssistantComposer.kt:228-233` |
| 状态胶囊文案与阶段色切换 | 执行阶段变化 | 色值 `240 ms`；文案进 `slideIn(220 ms, it/2) + fadeIn(220 ms)`，出 `slideOut(180 ms, -it/2) + fadeOut(160 ms)` | 默认 `FO-SI` | 颜色、`offsetY`、`alpha` | 是 | `app/ui/overlay/StatusCapsule.kt:176,435-439` |
| 待办条进度条 | 完成数变化 | `300 ms` | 默认 `FO-SI` | 进度比例 | 是 | `shared/ui/chat/TodoStrip.kt:247-249` |
| 文档编辑器浏览/源码切换 | 切换模式 | `Crossfade` `tween(180 ms)` | 默认 `FO-SI` | `alpha` | 是 | `app/ui/setup/ClaudeConfigScreens.kt:374-378` |

### 3.3 建议动画档位（供后续统一参考，本次不改代码）

| 类别 | 建议档位 | 说明 |
|---|---|---|
| 进出场 | 进 `200 ms`（`MiuixEnter`），出 `150 ms`（`MiuixExit`）；弹簧场景用 `spring(0.86f, MediumLow)` | 进略慢于出，收拢当前 `140–250 ms` 散落值 |
| 展开收起 | 统一复用 `FoldEnter` / `FoldExit` / `FoldResize`（进 `180 ms`、出 `150 ms`）；箭头旋转统一 `180 ms` | 消除 `ChatItems` 默认弹簧与 `QueueStrip`/`TodoStrip` `180 ms` 分歧 |
| 按压反馈 | 常规控件用 Miuix 默认按压反馈；自定义按钮按压 `100 ms`、色值过渡 `160 ms` | 避免手写多套按压弹簧 |
| 页面与状态切换 | 页面保持 `SlideInPage`（进 `260 ms` / 出 `220 ms`）；小图标切换统一 `Composer` 档（进 `160 ms` / 出 `110 ms`，`0.72×`） | 消除主对话与助理发送钮 `10 ms` 差 |
| 循环指示 | 长驻一律 `rememberIndicatorClock()`（`20 fps` 绘制层）；短时加载 `InfiniteProgressIndicator` 统一两档（行内 `20.dp`、整页 `24.dp`） | 已有单测代码规范检查，仅需收敛加载圈尺寸 |

---

## 四、交互

### 4.1 手势规范

| 手势 | 触发条件与阈值 | 行为与反馈 | 位置 |
|---|---|---|---|
| 侧栏滑动（`ConversationSidePaneScaffold`） | 抽屉宽 `min(84%, 340.dp)`；横滑超过 `50%` 切换开合 | 黑色遮罩最大 `16%`；跨过切换阈值触发 `HapticFeedbackType.GestureEnd`；宽屏并排不遮罩 | `shared/ui/components/ConversationSidePaneScaffold.kt:190-228` |
| 滑动呼出/收起键盘（`SwipeKeyboard`） | 仅 `NestedScrollSource.UserInput`：向上累计 `72.dp` 打开键盘，向下 `24.dp` 收起键盘 | 列表滚动驱动键盘，惯性 fling 不触发 | `shared/ui/chat/SwipeKeyboard.kt` |
| 长按菜单（`LongPressMenu`） | `PointerEventPass.Initial` 监测 `longPressTimeoutMillis`，位移超 `touchSlop` 取消 | 触屏长按触发 `HapticFeedbackType.LongPress` 并弹出 `GlassMenu`；鼠标右键直出菜单不震动 | `shared/ui/components/miuix/LongPressMenu.kt:38-42` |
| 按住说话（`HoldToTalk`） | 按住 `250 ms` 进入录音；上滑 `56.dp` 切为取消态 | 进入录音震 `LongPress`，进入/离开取消区震 `SegmentTick` | `shared/ui/chat/HoldToTalk.kt:112,144`、`app/ui/chat/SpeechTalk.kt` |
| 助理空闲手势 | 上滑 `56.dp` 展开回复区；下滑 `96.dp` 关闭浮窗 | 达阈值触发 `LongPress` 震动，未达阈值 `220 ms` 回弹 | `app/assistant/AssistantPanel.kt:510-518` |
| 助理回复抽屉（`AssistantSheet`） | 4 档停靠：最低、`304.dp`、中档 `58%`、最高；触顶/底超拉 `24.dp` 移交滚动，向下拖 `96.dp` 关闭 | 弹簧吸附与橡皮筋回弹 | `app/assistant/AssistantSheet.kt:70-76,154-281` |
| 手机控制结果卡片下拉 | 下拉 `96.dp` 或速降 `1200.dp/s` 关闭；内嵌 `NestedScrollConnection` | 未达阈值 `spring(NoBouncy, Medium)` 回弹 | `app/ui/overlay/ResultCard.kt:251` |
| 图片查看器（`ImageViewer`） | 双指缩放 `0.5×`–`6×`（靠近 `1×` `±0.05` 自动吸附）；双击 `1×↔2.5×`；单击显隐顶底栏 | 放大后支持平移 | `shared/ui/chat/ImageViewer.kt:134-196` |
| 后台虚拟屏交互 | 点击/滑动坐标透传给后台虚拟屏 | 同步触发脉冲/标记动画 | `app/ui/overlay/AgentDisplayStage.kt`、`app/ui/chat/AgentDisplayView.kt` |
| 浏览器接管 | `TakeOverFrame` 承载手势与 WebView 交互 | — | `app/ui/browser/BrowserActivity.kt` |

### 4.2 返回键处理

| 层级/载体 | 机制 | 行为 | 位置 |
|---|---|---|---|
| `PageStackHost` | `LocalNavigationEventDispatcherOwner(enabled = entry == top)` + `BackHandler(enabled = pages.any)` | 仅栈顶页面响应返回，防止下层页面误拦截 | `shared/ui/PageStack.kt:139`、`app/ui/MainActivity.kt:282` |
| 嵌套子页与内部状态 | `SlideInPage` 内置 `BackHandler`；另在查找栏（`ChatFindBar`）、侧栏多选（`SessionPane`）、文档脏改确认（`ClaudeConfigScreens`）、账号添加态（`AccountsScreen`）、Linux 文件浏览/共享目录拦截 | 按最内层优先顺序逐层回退 | `shared/ui/components/SlideInPage.kt:55`、`shared/ui/chat/ChatFindBar.kt:196`、`shared/ui/pane/SessionPane.kt:184`、`app/ui/setup/ClaudeConfigScreens.kt:215`、`app/ui/settings/AccountsScreen.kt:231`、`app/ui/setup/LinuxFilesScreen.kt:208`、`app/ui/setup/SharedFoldersScreen.kt:211` |
| 阻断式审批弹窗 | `PromptSheet` / `ElicitationSheet` 设 `onDismissRequest = {}` | 禁止点外部或返回键静默关闭，必须选操作 | `shared/ui/chat/PromptSheet.kt`、`shared/ui/chat/ElicitationSheet.kt` |
| 菜单弹层 `GlassMenu` | `enableBackHandler = false` | 依赖宿主层或点击空白关闭 | `shared/ui/components/miuix/Menus.kt:180` |
| 无障碍悬浮窗 | `OnBackInvokedCallback`（`OnBackInvokedDispatcher.PRIORITY_OVERLAY`） | `ResultCard` 与 `StatusCapsule` 补充输入态获焦点后接管返回键关闭/取消 | `app/ui/overlay/ResultCard.kt:286-295`、`app/ui/overlay/StatusCapsule.kt:688-690` |
| 助理浮窗 | `BackHandler(onBack = ::dismiss)` | 播放退场后延迟 `200 ms` 结束 Activity | `app/assistant/AssistantActivity.kt:122` |
| 内置浏览器 | 未注册 `BackHandler` | 面向 Agent 的工具页（非日常独立浏览器），物理返回直接关闭 `BrowserActivity` 为预期行为 | `app/ui/browser/BrowserActivity.kt` |

### 4.3 键盘让位（IME）

- `AndroidManifest.xml`：`MainActivity` 与 `BrowserActivity` 为 `adjustResize`；`AssistantActivity` 为 `adjustResize|stateHidden`。
- 分工规则（经核对各页均无双重留白）：
  - 常规设置/列表页走 `MiuixPageScaffold`（`shared/ui/components/miuix/MiuixPage.kt:95-119`）：按 `windowFocused` 门控 `Modifier.imePadding()`，键盘弹出时底部不再叠导航栏高度。
  - 自定义聊天与侧栏页走 `WindowInsets.safeDrawing`（`shared/ui/chat/ChatScreen.kt:185,522`、`shared/ui/pane/SessionPane.kt:298`）。
  - 浏览器页 `BrowserActivity`（`app/ui/browser/BrowserActivity.kt:184-190`）：顶/水平用 `safeDrawing`，底部 `.imePadding().navigationBarsPadding()`（Compose inset 消费链确保键盘打开时导航栏不再重复计高）。
  - 助理浮窗 `AssistantPanel`（`app/assistant/AssistantPanel.kt:525-532`）：`WindowInsets.ime.union(WindowInsets.navigationBars)`。
  - 菜单弹层 `GlassMenu`（`shared/ui/components/miuix/Menus.kt:199`）：外层补 `imePadding()` 避免被键盘遮挡；无障碍悬浮窗 `OverlayHost` 设 `SOFT_INPUT_ADJUST_NOTHING` 自行定位。

### 4.4 列表跟随到底

| 页面 | 默认跟随 | 脱离与恢复规则 | 位置 |
|---|---|---|---|
| `ChatScreen` | `true` | 由 `FollowBottom` 管理：用户手动上滚脱离跟随并显示「回到底部」浮动按钮；滑到底或点击按钮恢复跟随 | `shared/ui/chat/FollowBottom.kt`、`shared/ui/chat/ChatScreen.kt:645` |
| `SubagentScreen` | `false` | 复用 `FollowBottom`，默认不自动滚底、不设回底浮动按钮（预期行为） | `shared/ui/chat/SubagentScreen.kt` |
| `AssistantPanel.ReplyArea` | `true`（仅在底部时跟底） | 复用 `FollowBottom` 的 `ScrollState` 重载（`rememberFollowBottom(scroll, active = view.busy)`）：用户手动拖动离开底部后暂停自动滚底，拖回/滚停在底部或发出新问题时恢复 | `shared/ui/chat/FollowBottom.kt`、`app/assistant/AssistantPanel.kt` |

### 4.5 加载、空、错误与禁用状态

- 加载态：短时行内/整页用 `InfiniteProgressIndicator`（见 3.1）；长驻运行态用 `IndicatorClock` 驱动的呼吸点、脉冲文字或边缘流光；流式正文用 `SmoothTextReveal`。
- 空态与错误态：Miuix 默认文字色与 `ZetaColors` 语义色（错误/警告/成功见 `docs/ui.md`），设置页错误常内联在卡片行副标题或通过 `NoticeDialog` / `ConfigNoticeDialog` 提示。
- 禁用态：按钮与输入控件遵循 Miuix 默认透明度与禁用色，发送按钮在无输入时置灰且不可点。

### 4.6 Toast 与触感反馈

#### Toast 统一规范

统一规则：普通状态、成功与轻提示用短时（`Toast.LENGTH_SHORT`，`long = false` 默认）；错误、失败、权限拒绝或需细读的说明用长时（`Toast.LENGTH_LONG`，`long = true`）。

| 通道 | 实现与规则 | 位置 |
|---|---|---|
| `HubPlatform.toast(text, long = false)` | `shared/` 全部吐司经此接口，由 `AndroidHubPlatform.toast` 转交 `app.showToast(text, long)` | `shared/core/HubPlatform.kt:43`、`app/core/AndroidHubPlatform.kt:107` |
| `Context.showToast(text, long = false)` | `app/` 全部页面与服务统一调用，不再散落直调 `Toast.makeText` | `app/core/AndroidHubPlatform.kt:442-444` |

#### 触感反馈现行分布

| 通道与类型 | 使用场景 | 位置 |
|---|---|---|
| Compose `HapticFeedbackType.LongPress` | 长按菜单、侧栏长按、底栏按钮长按提示、按住说话启动、助理手势达阈值 | `LongPressMenu.kt:42`、`SessionPane.kt:1200`、`BarButtons.kt:82`、`HoldToTalk.kt:112`、`AssistantPanel.kt:518` |
| Compose `HapticFeedbackType.SegmentTick` | 按住说话进出取消区 | `HoldToTalk.kt:144` |
| Compose `HapticFeedbackType.GestureEnd` | 侧栏抽屉跨阈值开合 | `ConversationSidePaneScaffold.kt:214,228` |
| Compose `HapticFeedbackType.TextHandleMove` | 助理输入框交互 | `AssistantComposer.kt:324` |
| 原生 `View.performHapticFeedback`（`CONTEXT_CLICK` / `CONFIRM`） | 无障碍状态胶囊交互 | `app/ui/overlay/OverlayHost.kt:289` |
| Miuix `scrollEndHaptic()` | 列表滚到边缘震动（由 `MiuixPage` 统一挂载） | `shared/ui/components/miuix/MiuixPage.kt:74` |

---

## 五、图标

`ZetaIcons` 规格见 `shared/ui/components/miuix/ZetaIcons.kt:17-22` 与 `docs/ui.md`：视口 `24×24`，绘制区域落在 `2`–`22` 留白内，线宽 `1.7`（`Brand` 例外为 `2.3`），圆角端点与圆角连接，外框圆角 `2.5`–`3.5`，由 `IconsShots` 回归测试代码规范检查。

### 5.1 `ZetaIcons` 清单（45 项：44 个静态图标 + `gauge()`）

全部 45 项实测绘制边界均在 `[2, 22]`（±`0.05` 容差）内。

| 图标 | 定义行 | 引用数 | 主要使用处 | 规格核对 |
|---|---|---|---|---|
| `Brand` | `ZetaIcons.kt:25` | 1 | `SessionPane.kt:799` | 线宽 `2.3f`（文件头已注明例外） |
| `ArrowUp` / `ArrowDown` | `ZetaIcons.kt:41,48` | 3 / 2 | 发送、常用语排序、回到底部（`Composer.kt:764`、`AssistantComposer.kt:252`、`ChatScreen.kt:654`） | 合规 |
| `ChevronDown` / `ChevronUp` | `ZetaIcons.kt:55,62` | 7 / 1 | 查找上下项、折叠箭头、标题/工具胶囊下拉（`ChatFindBar.kt:222,228`、`ChatItems.kt:856`、`ChatScreen.kt:1066,1127`） | 合规 |
| `Stop` | `ZetaIcons.kt:69` | 4 | 停止生成、停止朗读、胶囊停止（`Composer.kt:763`、`AssistantComposer.kt:239`、`StatusCapsule.kt:534`、`AndroidChatPlatform.kt:126`） | 合规 |
| `Paperclip` | `ZetaIcons.kt:78` | 1 | 附件（`Composer.kt:596`） | 合规 |
| `Archive` / `Unarchive` | `ZetaIcons.kt:87,96` | 3 / 1 | 归档/取消归档会话、备份（`SettingsScreen.kt:218`、`SessionPane.kt:915,1265`） | 合规 |
| `Sparkle` | `ZetaIcons.kt:105` | 4 | 空对话工具胶囊、自动压缩、工具卡片（`ChatScreen.kt:1113`、`AutoCompactRows.kt:40`、`ToolPresentation.kt:103,206`） | 合规 |
| `Bolt` | `ZetaIcons.kt:117` | 2 | 队列条（`QueueStrip.kt:90,227`） | 合规 |
| `ImageOff` | `ZetaIcons.kt:124` | 2 | 图片加载失败占位（`ChatImage.kt:175,240`） | 合规 |
| `Wrench` | `ZetaIcons.kt:133` | 1 | 通用工具图标（`ToolPresentation.kt:339`） | 合规 |
| `Branch` | `ZetaIcons.kt:145` | 2 | 分支对话、关于页（`MessageActions.kt:229`、`AboutScreens.kt:66`） | 合规 |
| `Puzzle` | `ZetaIcons.kt:155` | 4 | MCP / 插件工具（`ToolPresentation.kt:216,237,333,337`） | **不合规格**：外框圆角半径 `1.75` < 规格 `2.5–3.5` |
| `FolderOpen` / `FolderStar` | `ZetaIcons.kt:164,173` | 2 / 1 | 工作目录、常用目录（`ChatScreen.kt:1284`、`LinuxFilesScreen.kt:346,409`） | 合规 |
| `Globe` | `ZetaIcons.kt:185` | 8 | 联网工具、浏览器安全图标、远程主机（`BrowserActivity.kt:436`、`SettingsScreen.kt:159`、`ToolPresentation.kt:84,163` 等） | 合规 |
| `Lightbulb` | `ZetaIcons.kt:194` | 4 | 思考块、Markdown Tip（`ChatItems.kt:648,693`、`AssistantReply.kt:352`、`MarkdownContent.kt:470`） | 合规 |
| `LinkOff` | `ZetaIcons.kt:203` | 1 | 失效符号链接（`LinuxFilesScreen.kt:593`） | 合规 |
| `SearchText` | `ZetaIcons.kt:212` | 4 | Grep/搜索工具（`ToolPresentation.kt:71,77,147,153`） | 合规 |
| `NewChat` / `Exit` | `ZetaIcons.kt:221,230` | 2 / 2 | 新建会话、关闭/退出会话（`ChatScreen.kt:1204,1207`、`SessionPane.kt:813,1268`） | 合规 |
| `Plus` | `ZetaIcons.kt:239` | 1 | 输入框加号（`Composer.kt:246`） | 绘制跨度 `4.5–19.5`，经真机实拍确认与底栏圆钮视觉重量匹配，刻意保留（不换 `MiuixIcons.Add`） |
| `FileAdd` | `ZetaIcons.kt:242` | 1 | 新增文件（`FileChangeCard.kt:312`） | 合规 |
| `ShieldA` / `ShieldP` / `ShieldM` / `ShieldE` / `ShieldAlert` / `ShieldCheck` | `ZetaIcons.kt:251-266` | 1/1/1/1/2/1 | 权限模式切换、权限健康、助理审批（`Composer.kt:810-814`、`SettingsScreen.kt:284`、`AssistantReply.kt:352`） | 合规 |
| `Phone` | `ZetaIcons.kt:276` | 5 | 手机控制设置与工具（`SettingsScreen.kt:145`、`ToolPresentation.kt:355,357`、`SettingsIcon.kt:12`） | 合规 |
| `Storage` / `Server` | `ZetaIcons.kt:285,323` | 2 / 1 | 存储/Linux 根目录（`StorageScreen.kt:65`、`LinuxFilesScreen.kt:351`）、宿主切换与远程设备（`HostSwitcher.kt:152`） | 合规（`Storage` 为三层磁盘圆柱，`Server` 为双层机架方框，轮廓已区分） |
| `Swipe` / `Tap` | `ZetaIcons.kt:297,306` | 1 / 1 | 手机滑动/点击工具（`ToolPresentation.kt:352,353`） | 合规 |
| `Terminal` | `ZetaIcons.kt:315` | 2 | Shell 工具（`ToolPresentation.kt:242,349`） | 合规 |
| `Warning` | `ZetaIcons.kt:337` | 2 | 结果卡片失败、Markdown Caution（`ResultCard.kt:447`、`MarkdownContent.kt:472`） | 合规 |
| `Home` / `Clock` / `Bell` / `Sun` / `Pulse` / `CheckboxBlank` | `ZetaIcons.kt:347-389` | 各 1 | 主目录、定时任务、通知触发、外观、关于诊断、Markdown 未勾选框 | 合规 |
| `gauge(level, steps)` | `ZetaIcons.kt:402` | 2 | 用量环形仪表（`UsageControls.kt:61,115`） | **写法例外**：用 `PathBuilder` 动态构建而非静态 SVG 字符串（外径 `[3.1, 20.9]` 符合边界），未进 `ZetaIcons.all` 与 `IconsShots` |

另有一处脱离 `ZetaIcons` 的手绘图标：`AssistantComposer.kt:256` 的独立 `Canvas` 绘制 `SendArrow`（照 `38.dp` 圆键比例故意画短画粗，经真机实拍确认醒目协调，刻意保留）。

### 5.2 所用 `MiuixIcons` 清单（53 项）

| 类别 | 图标与主要用途 |
|---|---|
| 导航与通用操作 | `Glass.ChevronBackward`（返回，`MiuixPage.kt:204`、`ImageViewer.kt:231`）、`Back`（侧栏返回、`BrowserActivity.kt:281`，且在 `BrowserActivity.kt:290` 经 `scaleX = -1f` 镜像充当前进）、`Forward`（跳转/打开：`BrowserActivity.kt:471`、`ChatItems.kt:784`）、`ChevronForward`（胶囊/任务行右箭头）、`ExpandMore`（收起虚拟屏）、`Close`（12 处关闭）、`More`（3 处更多）、`Add`（8 处新增）、`Clear`（输入框清空）、`Sidebar`（侧栏开关）、`Sort`（排序）、`Search`（查找）、`Settings`（设置） |
| 内容与文件操作 | `Copy`（5 处）、`Edit`（9 处）、`Delete`（6 处）、`Rename`（重命名）、`Share`（2 处）、`Download`（4 处）、`Import`（导入）、`Refresh`（9 处）、`Pin` / `Unpin`（置顶）、`Favorites`（3 处收藏/常用语）、`File` / `Folder` / `Image` / `GridView` / `Link` / `Notes` |
| 媒体、语音与状态 | `Mic`（语音输入）、`VolumeUp`（朗读）、`Play` / `Pause`（胶囊控制）、`Ok`（4 处完成）、`Info` / `Report` / `Community` / `Tasks`（Markdown 提示框与勾选框）、`Show` / `Hide`（密钥显隐） |
| 设置与工具类 | `Theme`、`Translate`、`Tune`、`Backup`、`Update`、`Timer`、`ContactsBook`、`Layers`、`Lock`、`MindMap`、`ReplyAll`、`SelectAll` |

---

## 六、不一致与待确认

以下为经真机（浅色模式）核对与已修项收口后仍待确认的条目：

| # | 议题 | 现状 | 位置 | 建议值 | 理由 |
|---|---|---|---|---|---|
| 1 | `ZetaIcons` 其余两处规格缺口 | `Puzzle` 外圆角 `1.75` 小于文件头规格 `2.5–3.5`；`gauge()` 未进 `ZetaIcons.all` 与 `IconsShots` | `ZetaIcons.kt:155,401` | 调 `Puzzle` 外圆角至 `2.5–3.0`；为 `gauge()` 补截图覆盖 | 维持单套图标规格与回归代码规范检查完整性 |
| 2 | 代码常量与语义色归位（工程卫生） | `ZetaCorner.S (8.dp)` 与 `XXXXL (32.dp)` 零引用；Diff 绿、用户气泡蓝灰、Markdown 链接蓝与行内代码底、手势蓝写死在业务文件（浅色真机观感正常，非视觉问题） | `SquircleShape.kt:35-43`、`ChatItems.kt:315`、`FileChangeCard.kt:543`、`MarkdownInline.kt:36-37`、`GestureIndicator.kt:159` | 将等于 `8.dp`/`32.dp` 的常量归位 `ZetaCorner`，将业务语义色收进 `ZetaColors`（保持现行色值不变） | 集中管理主题色与圆角常量，不改变现有视觉效果 |
| 3 | 尚未真机实拍覆盖的视觉项 | 深色模式全页、无障碍悬浮窗（`StatusCapsule`/`ResultCard`/`EdgeGlow`）、输入卡片上方的 `BackgroundTaskStrip`（`18.dp`）对比 `QueueStrip`/`TodoStrip`（`20.dp`）、`EarlierHistory` `16.dp` 转圈与 `InputRows` 默认加载圈尺寸，尚未在真机实拍核对 | `BackgroundTasksScreen.kt:535`、`EarlierHistory.kt:91`、`InputRows.kt:76` 及 `app/ui/overlay/` | 后续真机实拍覆盖深色模式与运行态后再逐项确认 | 遵循先看真机再判视觉的原则，不做纯数字假设 |
