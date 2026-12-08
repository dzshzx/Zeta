# 侧栏统一、后台任务状态同步与三端文案收敛

目标：将后台任务状态收敛至核心与中枢统一维护，补齐三端侧栏投影、复合键操作、导出 RPC 与扩展状态版本号同步，并收敛侧栏和后台任务文字表。

## 进度

- [ ] 对话进程退出时自动将名下运行中的后台任务标为已终止（见「进程退出同步结束后台任务」）
- [ ] 后台任务入口汇总统一到 `helper`/`hub/mobile` 并补齐 iOS 侧栏缺口（见「后台任务入口统一与 iOS 侧栏补齐」）
- [ ] Android 侧栏会话操作全面切复合键 `pinKey` 并迁移导出至中枢 RPC（见「Android 侧栏切 pinKey 与导出迁中枢」）
- [ ] 中枢 `StateDelta` 暴露 `watched` 扩展状态版本号，取代 Android 端字段嗅探与延迟轮询（见「StateDelta 暴露 watched 版本号」）
- [ ] 三端侧栏与后台任务文案表收敛（见「侧栏与后台任务文案表收敛」）

## 进程退出同步结束后台任务

- **现状**：对话的 Claude Code 进程结束（闲置收起、崩溃、被结束）后，它名下的后台任务在任务列表和详情里仍显示「运行中」、用时持续递增。原因在于 `helper/tasks/board.go` 的 `Board` 在进程结束时未更新任务状态，界面只能凭进程不在把停止键置灰并提示「对话的进程已结束」。
- **做法**：核心在对话进程退出时，将其名下仍在运行的后台任务标记为已终止（结局记为已结束，结束时间取进程退出时刻）并推送给各端；三端直接按推送状态展示，不再各自猜测进程是否存在。
- **验收**：对话进程异常退出或闲置回收后，其名下后台任务状态立即转为已结束、计时停止，核心单元测试与三端展示均通过验证。

## 后台任务入口统一与 iOS 侧栏补齐

- **现状**：后台任务入口计数与显隐口径目前分散在各端统计，`helper/tasks/labels.go` 尚未汇总 `swarmBoards`，`hub/mobile/state.go` 未统一改用 `SessionTitle`，`ios/Zeta/` 侧栏缺少分组、行尾状态与归档前结束运行中会话的校验。
- **做法**：在 `helper/tasks/labels.go` 补齐 `swarmBoards` 汇总并经 `hub/mobile` 统一下发后台入口计数与显隐口径，四端不再各自统计；`hub/mobile/state.go` 改用 `SessionTitle`；同步补齐 `ios/Zeta/` 侧栏分组、行尾状态与归档前结束运行中会话的校验。
- **验收**：核心与中枢单元测试覆盖含 `swarmBoards` 的入口计数和显隐，四端消费统一字段，iOS 侧栏代码同步并通过 SwiftLint。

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

- **现状**：`helper/locales/`、`app/src/main/locales/` 与 `windows/` 中存在重复的 `tasks*` 条目及 Android 内部重复键；Windows 侧栏存在 `searchStatus*` 命名、`Monitor` 文案与英文复数形式问题；`ios/Zeta/` 的 `Localizable.xcstrings` 存在缺项且「置顶」英文动词不统一。
- **做法**：合并三端与核心重复的 `tasks*` 条目和 Android 内部重复键；修正 Windows 侧栏 `searchStatus*` 命名、`Monitor` 文案与英文复数形式；补齐 `ios/Zeta/` 的 `Localizable.xcstrings` 缺项并统一「置顶」英文动词。
- **验收**：中文字面量扫描与文字表完整性测试全部通过，三端中英文界面无缺词、无重复键。
