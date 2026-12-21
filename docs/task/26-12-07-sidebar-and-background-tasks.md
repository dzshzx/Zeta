# 侧栏统一、后台任务状态同步与两端文案收敛

目标：统一核心与中枢的后台任务入口汇总口径，补齐两端侧栏投影、复合键操作、导出 RPC 与扩展状态版本号同步，并收敛侧栏和后台任务文字表。

> 本文档处于排队阶段，开工前按当前源码复核并补充具体做法。

## 进度

- [ ] 跨对话侧栏后台任务总入口汇总下沉至 `hub`/`hub/mobile`，并统一 `SessionTitle`（见「后台任务入口统一」）
- [ ] Android 侧栏会话操作全面切复合键 `pinKey` 并迁移导出至中枢 RPC（见「Android 侧栏切 pinKey 与导出迁中枢」）
- [x] 清理 Android 端后台扩展状态盲刷、字段嗅探与 1 秒延迟兜底（见「清理 Android 后台扩展状态兜底」）
- [ ] 两端侧栏与后台任务文案表收敛（见「侧栏与后台任务文案表收敛」）

## 后台任务入口统一

- **现状**：单对话的 `BackgroundStatus`（含 `Extra`、`Order` 与 `swarmBoards` 汇总）已在 `hub/chat/background.go` 统一并经 `hub/mobile/state.go` 下发；桌面端侧栏顶部入口已拆分为与主窗口所选对话无关的全局「进行中」对话入口（`hub.ActiveChats` + `windows/internal/ui/chatpage/alltasks.go`），单对话任务统一归右侧摘要与工作区；剩余缺口聚焦 `hub/mobile` 与 Android 侧栏入口汇总（Android `BackgroundTasksScreen.kt`），且 `hub/mobile/state.go`、`hub/mobile/sessions.go` 仍调用 `hub.SessionLabel` 未统一改用 `SessionTitle`。
- **验收**：中枢与双端单元测试覆盖跨对话入口计数和显隐，两端均消费统一字段。

## Android 侧栏切 pinKey 与导出迁中枢

- **现状**：Android 端 `app/src/main/kotlin/com/dzshzx/zeta/ui/pane/SessionPane.kt`、`SessionList.kt` 与 `HubSessionOps.kt` 中部分会话操作仍以裸 `id` 索引，保留了 `hubPinnedKeys`/`mergeActivities` 本地镜像且删除会话时会提前 `closeSessions`；`SessionExporter.kt` 尚未迁移至 `hub/mobile` 的 `export` RPC；另有删除弹窗摘要兜底、重命名在线 40 字截断与结束确认框透传 `occupant` 三处侧栏口径待补齐。
- **验收**：同 ID 跨设备/跨工具会话在侧栏置顶、重命名、删除、导出互不串扰，Robolectric 单元测试覆盖上述全部交互与口径细节。

## 清理 Android 后台扩展状态兜底

- **现状**：已完成（`3e4011d62`），现已按目标拆分为 `taskOutputRev`、`subagentRev`、`swarmBoardRev`、`agentTreeBoardRev` 与 `workflowRev`，统一由全量快照或对应序号变化触发刷新。
- **验收**：`hub/chat`、`hub/mobile` 与 Android `HubWatchedExtrasRefreshTest` 单元测试全部通过。

## 侧栏与后台任务文案表收敛

- **现状**：`helper/locales/`、`app/src/main/locales/` 与 `windows/` 中存在重复的 `tasks*` 条目及 Android 内部重复键；Windows 侧栏存在 `searchStatus*` 命名、`Monitor` 文案与英文复数形式问题。
- **验收**：中文字面量扫描与文字表完整性测试全部通过，两端中英文界面无缺词、无重复键。
