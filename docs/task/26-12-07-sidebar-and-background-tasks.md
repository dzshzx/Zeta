# 侧栏统一、后台任务状态同步与两端文案收敛

目标：统一核心与中枢的后台任务入口汇总口径，补齐两端侧栏投影、复合键操作、导出 RPC 与扩展状态版本号同步，并收敛侧栏和后台任务文字表。

## 进度

- [ ] 后台任务入口汇总统一到 `helper`/`hub/mobile`（见「后台任务入口统一」）
- [ ] Android 侧栏会话操作全面切复合键 `pinKey` 并迁移导出至中枢 RPC（见「Android 侧栏切 pinKey 与导出迁中枢」）
- [ ] 中枢 `StateDelta` 暴露 `watched` 扩展状态版本号，取代 Android 端字段嗅探与延迟轮询（见「StateDelta 暴露 watched 版本号」）
- [ ] 两端侧栏与后台任务文案表收敛（见「侧栏与后台任务文案表收敛」）

## 后台任务入口统一

- **现状**：后台任务入口计数与显隐口径目前分散在各端统计，`helper/tasks/labels.go` 尚未汇总 `swarmBoards`，`hub/mobile/state.go` 未统一改用 `SessionTitle`。哪些任务算「普通后台任务」（不在执行树根节点或工作板成员里）Android 端 `ui/tasks/BackgroundTasksScreen.kt` 的 `extraBackgroundTasks` 与中枢 `hub/chat` 的 `State.ExtraTasks()` 各算一份，「后台与多代理」抽屉的任务卡片读前者、卡片顺序 `background.order` 按后者算。
- **做法**：在 `helper/tasks/labels.go` 补齐 `swarmBoards` 汇总并经 `hub/mobile` 统一下发后台入口计数与显隐口径，各端不再各自统计；`hub/mobile/state.go` 改用 `SessionTitle`；中枢给每个任务标出是否算普通后台任务，Android 删掉 `extraBackgroundTasks` 的去重。
- **验收**：核心与中枢单元测试覆盖含 `swarmBoards` 的入口计数和显隐，各端消费统一字段。

## Android 侧栏切 pinKey 与导出迁中枢

- **现状**：Android 端 `app/src/main/kotlin/com/dzshzx/zeta/ui/pane/SessionPane.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/SessionList.kt` 与 `app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubSessionOps.kt` 中部分会话操作仍以裸 `id` 索引，保留了 `hubPinnedKeys`/`mergeActivities` 本地镜像且删除会话时会提前 `closeSessions`；`app/src/main/kotlin/com/dzshzx/zeta/ui/pane/SessionExporter.kt` 尚未迁移至 `hub/mobile` 的 `export` RPC；另有三处依赖中枢投影的侧栏细节待补齐。
- **做法**：
  - 将上述会话操作全面切换为复合键 `pinKey`，删除会话不再提前 `closeSessions`，移除 `hubPinnedKeys`/`mergeActivities` 本地镜像。
  - 将 `SessionExporter.kt` 迁移至 `hub/mobile` 的 `export` RPC。
  - 补齐三处侧栏口径细节：删除弹窗摘要无标题兜底、重命名默认草稿在线模式 40 字截断、结束确认框透传 `occupant`。
- **验收**：同 ID 跨设备/跨工具会话在侧栏置顶、重命名、删除、导出互不串扰，Robolectric 单元测试覆盖上述全部交互与口径细节。

## StateDelta 暴露 watched 版本号

- **现状**：`hub/chat/conv.go` 的 `Revs` 与 `hub/mobile/delta.go` 的 `StateDelta` 未导出 `taskoutput`/`subagent`/`swarm` 变更版本号，导致 Android 端 `app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubConversationOps.kt` 需依赖无对话变化盲刷、`touchesWatchedExtras` 字段嗅探与 1 秒延迟定时器兜底补拉。
- **做法**：在 `hub/chat/conv.go` 的 `Revs` 中增加 `Watched` 版本号并在 `applyTaskOutput`/`applySubagent`/`applySwarm` 变化时递增，经 `StateDelta` 下发变更信号；Android 端据此精确触发刷新，移除字段嗅探与兜底定时器。
- **验收**：中枢单元测试验证三类扩展状态变化准确递增 `Watched` 并随 `StateDelta` 下发，Android 端移除盲刷与定时器后单元测试全部通过。

## 侧栏与后台任务文案表收敛

- **现状**：`helper/locales/`、`app/src/main/locales/` 与 `windows/` 中存在重复的 `tasks*` 条目及 Android 内部重复键；Windows 侧栏存在 `searchStatus*` 命名、`Monitor` 文案与英文复数形式问题。
- **做法**：合并两端与核心重复的 `tasks*` 条目和 Android 内部重复键；修正 Windows 侧栏 `searchStatus*` 命名、`Monitor` 文案与英文复数形式。
- **验收**：中文字面量扫描与文字表完整性测试全部通过，两端中英文界面无缺词、无重复键。
