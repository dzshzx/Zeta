# 侧栏统一、后台任务状态同步与两端文案收敛

目标：统一中枢对侧栏跨对话入口与会话标题的汇总口径，补齐 Android 侧栏复合键操作、导出 RPC 与弹窗口径细节，并收敛两端侧栏与后台任务文字表。

> 本文档处于排队阶段，开工前按当前源码复核并补充具体做法。

## 进度

- [ ] 补齐 `hub/mobile` 与 Android 侧栏跨对话入口汇总，并统一 `hub/mobile` 的 `SessionTitle`（见「后台任务入口统一」）
- [ ] Android 侧栏会话操作全面切复合键 `pinKey`、清理本地镜像与提前关闭，并迁移导出至 `hub/mobile` `export` RPC（见「Android 侧栏切 pinKey 与导出迁中枢」）
- [x] 清理 Android 端后台扩展状态盲刷、字段嗅探与 1 秒延迟兜底（见「清理 Android 后台扩展状态兜底」）
- [ ] 两端侧栏与后台任务文案表收敛（见「侧栏与后台任务文案表收敛」）

## 后台任务入口统一

- **现状**：
  - 单对话的 `BackgroundStatus`（含 `Extra`、`Order` 与 `swarmBoards` 汇总）已在 `hub/chat/background.go` 统一并经 `hub/mobile/state.go` 下发。
  - 桌面端侧栏顶部入口已改为与主窗口所选对话无关的全局「进行中」对话入口（`hub/status.go` 的 `ActiveChats` / `ActiveChatCounts` + `windows/internal/ui/chatpage/alltasks.go`，提交 `7b70ef91a`～`7c0deda4c`），单对话任务统一归右侧摘要与工作区。
  - 剩余缺口聚焦 `hub/mobile` 与 Android：`hub/mobile/sessions.go` 的 `Side.Background` 仍调用 `h.BackgroundChats()`，Android `app/src/main/kotlin/com/dzshzx/zeta/ui/tasks/BackgroundTasksScreen.kt`（`hasBackgroundTasksEntry` / `BackgroundTasksEntry`）仍在端侧自行汇总 `parkedConversations`、`liveConversations` 的任务与看板计数；此外 `hub/mobile/sessions.go`（`sideSince`）、`hub/mobile/state.go`（`buildChat`）与 `hub/sessionrow.go`（`SessionRow`）仍调用 `hub.SessionLabel` 而非 `hub.SessionTitle`。
- **验收**：中枢与双端单元测试覆盖跨对话入口计数、显隐与标题兜底，Android 端直接消费中枢统一字段。

## Android 侧栏切 pinKey 与导出迁中枢

- **现状**：
  - **裸 `id` 索引残留**：Android 端 `app/src/main/kotlin/com/dzshzx/zeta/ui/pane/SessionPane.kt`、`SessionPaneState.kt`（`Selecting.selectedIds`）、`SessionSelection.kt`（`allSelected`/`toggleAll`/`chosenSessions`/`inProgress`）、`SessionRow.kt`、`SessionPaneList.kt`（`hits[it.id]`）、`app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubSessionDecoder.kt`（`snippets[summary.id]`）以及 `app/src/main/kotlin/com/dzshzx/zeta/core/SessionList.kt`（`activityOf`/`sessionStatus`/`isActive` 与 `applyArchivedLocally` 的 `currentSessionId() in ids`）仍多处以裸 `id` 索引（`app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubSessionOps.kt` 现有 `move`/`togglePin`/`rename`/`archive`/`delete`/`end`/`lookup` 已按 `(backend, id)` 或 `SessionRef` 传参，仅缺 `export` RPC 封装）。
  - **本地镜像与提前关闭**：`SessionList.kt` 仍保留 `hubPinnedKeys` 与 `mergeActivities` 本地镜像，且 `delete` 会在发 `delete` RPC 前提前调用 `onCloseSessions(refs)`。
  - **导出未迁中枢**：`hub/mobile/sessions.go` 已提供 `export` RPC，但 `app/src/main/kotlin/com/dzshzx/zeta/ui/pane/SessionExporter.kt` 仍以裸 `id` 列表（`savingSessions`）加单一 `savingBackend = sessions[0].backend` 保存待导出目标（跨设备多选会串设备），并经 `SessionTools.kt` 直调核心 `sessions.export`。
  - **侧栏弹窗口径**：`SessionPaneDialogs.kt` 的 `deletingName` 在标题与预览均为空时缺少 `Strings.sidebarUntitled()` 兜底；`SessionPaneState.kt` 的 `openRename` 虽对 `shownPreview` 做 `clipChars(40)`，但在线模式下 `hub/mobile/state.go` 将已回退完整预览的 `SessionRow.Title` 写入 `title`，导致 40 字截断未生效。（原记「结束确认框透传 `occupant`」已随 `42d72005d`、`16833ca39` 下沉至 `hub/session_actions.go` 的 `RequestEndSessions` / `occupantOfSession`，双端统一消费中枢确认文案，已无独立端侧缺口。）
- **验收**：同 ID 跨设备/跨工具会话在侧栏多选、状态展示、置顶、重命名、删除、导出互不串扰，Robolectric 单元测试覆盖上述全部交互与弹窗口径细节。

## 清理 Android 后台扩展状态兜底

- **现状**：已完成（`5427161a2`、`6bede50c2`、`dfc507a02`），中枢已按订阅目标拆分为 `taskOutputRev`、`subagentRev`、`swarmBoardRev`、`agentTreeBoardRev` 与 `workflowRev`，Android 端统一由全量快照或对应序号变化触发刷新，已移除无对话变化盲刷、字段嗅探与 1 秒延迟兜底。
- **验收**：`hub/chat`、`hub/mobile` 与 Android `HubWatchedExtrasRefreshTest` 单元测试全部通过。

## 侧栏与后台任务文案表收敛

- **现状**：
  - **跨目录重复**：`helper/locales/`、`app/src/main/locales/` 与 `windows/internal/locales/` 三处重复定义 `tasksKind*`（`tasksKindAgent`、`tasksKindAgentType`、`tasksKindCommand`、`tasksKindMonitor`、`tasksKindOther`），且 `app/src/main/locales/` 与 `windows/internal/locales/` 之间存在二十余项重复的 `tasks*` / `sidebar*` 键。
  - **Android 内部重复键**：`app/src/main/locales/` 内存在 `tasksConvWaiting`/`sidebarStatusWaiting`、`tasksStateEnded`/`sidebarEnded`、`tasksUntitled`/`sidebarNewConversation` 等同义重复键（另 `@tasksKindMonitor` 注释仍残留已退场的 Claude Code 描述）。
  - **Windows 命名与英文文案**：`windows/internal/locales/` 仍沿用 `searchStatus*` 键名（实际用于侧栏与搜索会话状态）；`en.json` 中 `tasksNoneSummary` 的 `Monitor` 大小写及单复数与前后 `commands`/`subagents` 不一致（`"Background commands, Monitor and background subagents appear here"`），且 `activeChatsSummary*`、`tasksFailedCount` 存在 `one`/`other` 完全相同的冗余 ICU `plural` 模板（当前 `windows/internal/locales/en.json` 侧栏与任务词条已无漏写单复数变形的错误）。
- **验收**：中文字面量扫描与文字表完整性测试全部通过，两端中英文界面无缺词、无重复键且术语与英文形式一致。
