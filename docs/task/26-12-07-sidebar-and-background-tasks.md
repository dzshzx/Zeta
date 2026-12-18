# 侧栏统一、后台任务状态同步与两端文案收敛

目标：统一核心与中枢的后台任务入口汇总口径，补齐两端侧栏投影、复合键操作、导出 RPC 与扩展状态版本号同步，并收敛侧栏和后台任务文字表。

## 进度

- [ ] 跨对话侧栏后台任务总入口汇总下沉至 `hub`/`hub/mobile`，并统一 `SessionTitle`（见「后台任务入口统一」）
- [ ] Android 侧栏会话操作全面切复合键 `pinKey` 并迁移导出至中枢 RPC（见「Android 侧栏切 pinKey 与导出迁中枢」）
- [ ] 清理 Android 端后台扩展状态盲刷、字段嗅探与 1 秒延迟兜底（见「清理 Android 后台扩展状态兜底」）
- [ ] 两端侧栏与后台任务文案表收敛（见「侧栏与后台任务文案表收敛」）

## 后台任务入口统一

- **现状**：单对话的 `BackgroundStatus`（含 `Extra`、`Order` 与 `swarmBoards` 汇总）已在 `hub/chat/background.go` 统一并经 `hub/mobile/state.go` 下发，Android 端 `extraBackgroundTasks` 已直接消费中枢字段；剩余缺口为侧栏顶部的跨对话「后台任务」全局入口汇总仍分散在各端统计（Android `BackgroundTasksScreen.kt` 的 `hasBackgroundTasksEntry`/`BackgroundTasksEntry` 与 Windows `windows/internal/ui/chatpage/alltasks.go` 的 `TasksEntry`），且 `hub/mobile/state.go`、`hub/mobile/sessions.go` 仍调用 `hub.SessionLabel` 未统一改用 `SessionTitle`。
- **做法**：在 `hub`/`hub/mobile` 统一计算并下发跨对话后台任务全局入口计数与显隐口径，两端只渲染不再各自汇总；`hub/mobile/state.go` 与 `hub/mobile/sessions.go` 统一改用 `SessionTitle`。
- **验收**：中枢与双端单元测试覆盖跨对话入口计数和显隐，两端均消费统一字段。

## Android 侧栏切 pinKey 与导出迁中枢

- **现状**：Android 端 `app/src/main/kotlin/com/dzshzx/zeta/ui/pane/SessionPane.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/SessionList.kt` 与 `app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubSessionOps.kt` 中部分会话操作仍以裸 `id` 索引，保留了 `hubPinnedKeys`/`mergeActivities` 本地镜像且删除会话时会提前 `closeSessions`；`app/src/main/kotlin/com/dzshzx/zeta/ui/pane/SessionExporter.kt` 尚未迁移至 `hub/mobile` 的 `export` RPC；另有三处依赖中枢投影的侧栏细节待补齐。
- **做法**：
  - 将上述会话操作全面切换为复合键 `pinKey`，删除会话不再提前 `closeSessions`，移除 `hubPinnedKeys`/`mergeActivities` 本地镜像。
  - 将 `SessionExporter.kt` 迁移至 `hub/mobile` 的 `export` RPC。
  - 补齐三处侧栏口径细节：删除弹窗摘要无标题兜底、重命名默认草稿在线模式 40 字截断、结束确认框透传 `occupant`。
- **验收**：同 ID 跨设备/跨工具会话在侧栏置顶、重命名、删除、导出互不串扰，Robolectric 单元测试覆盖上述全部交互与口径细节。

## 清理 Android 后台扩展状态兜底

- **现状**：`hub/chat/conv.go` 的 `Revs.Watched` 与 `hub/mobile/delta.go` 的 `watched_rev` 已落地并下发，Android 端 `app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubConversationOps.kt` 也已比对 `watchedRev`；但 Android 仍残留 `refreshExtrasWhenNoChatChanges` 无对话变化盲刷、`touchesWatchedExtras` 字段嗅探与 `scheduleWatchedExtrasFallback` 1 秒兜底定时器。
- **做法**：移除 Android 端 `refreshExtrasWhenNoChatChanges` 盲刷、`touchesWatchedExtras` 字段嗅探与 `scheduleWatchedExtrasFallback` 兜底定时器，统一只由 `watched_rev` 精确驱动刷新。
- **验收**：Android 端移除盲刷与定时器后，扩展状态（`taskoutput`/`subagent`/`swarm`/`agent_tree`）变更刷新与单元测试全部通过。

## 侧栏与后台任务文案表收敛

- **现状**：`helper/locales/`、`app/src/main/locales/` 与 `windows/` 中存在重复的 `tasks*` 条目及 Android 内部重复键；Windows 侧栏存在 `searchStatus*` 命名、`Monitor` 文案与英文复数形式问题。
- **做法**：合并两端与核心重复的 `tasks*` 条目和 Android 内部重复键；修正 Windows 侧栏 `searchStatus*` 命名、`Monitor` 文案与英文复数形式。
- **验收**：中文字面量扫描与文字表完整性测试全部通过，两端中英文界面无缺词、无重复键。
