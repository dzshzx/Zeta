# Codex 权限模型重整与桥接缺陷修复

目标：将 Codex 权限适配拆清为「设置页原生三项 + 聊天页审批三档」，消除有损归约，并修补已核实的 Codex 桥接与记录解析缺陷（`codex-cli 0.174.0`）。敏感提问（`isSecret`）遮罩输入已由 `TODO.md`「延后」独立跟踪，不在此重复。

## 进度

- [x] 权限模型按沙箱与审批分离适配（见「权限模型分离」）
- [ ] 修正控制应答错误吞没与跨会话错误通知隔离（见「控制应答与通知隔离」）
- [ ] 修正 `/review`、`/compact`、图片失败处理、用量复用与模型分页（见「命令、输入与模型列表」）
- [ ] 补齐历史用户图片恢复（见「历史用户图片恢复」）

## 权限模型分离

- **设置页**：`approval_policy`（`on-request` / `never`）、`approvals_reviewer`（`user` / `auto_review`）、`sandbox_mode` 三项分开设，直接读写 `~/.codex/config.toml`。不提供 `untrusted`：`codex-cli 0.177.3` 已不支持，写了整个 Codex 起不来。审批人没设时 Zeta 按用户本人审批，所以显示「你本人」，不列「内置默认」。
- **聊天页**：一个审批方式选择器，三档「按需询问」「自动审批」「从不询问」，与设置页同词，只定审批策略与审批人，不动沙箱。
- **桥接**：`helper/codexbridge/modes.go` 启动时经 `config/read` 读生效配置作基线，沙箱一直照配置（含 `[sandbox_workspace_write]`，再叠加 `--sandbox` 收紧与 `--add-dir`）；审批方式等于配置对应的那种时审批策略照配置原值，按类别细分的不丢。
- **旧档名**：`harnessdef.NormalizeCodexMode` 把 `read-only`、`full-auto`、`danger-full-access` 换成不比原来宽的审批方式，供接回旧版本起的进程与旧版客户端用。

## 控制应答与通知隔离

- **现状**：
  - `helper/codexbridge/bridge.go` 的 `controlInterrupt`（`turn/interrupt`）与 `controlRename`（`thread/name/set`）丢弃 RPC 错误并无条件向客户端回复成功；改名失败时本地 `b.title` 已被改写。
  - `helper/codexbridge/stream.go` 的 `onErrorNotification` 未解析或校验 `threadId` 与 `turnId`（`ErrorNotification` 协议必填字段），收到其他线程或轮次的非重试错误通知时会错误结束当前活跃轮次。
- **做法**：`controlInterrupt` 与 `controlRename` 在 RPC 返回错误时回复控制错误，改名仅在成功后更新本地标题；`onErrorNotification` 校验 `threadId` 与 `turnId` 匹配当前会话与活跃轮次后再结束轮次，并同步核查 `onTurnStarted` / `onTurnCompleted` 等通知的 `threadId` 过滤。
- **验收**：模拟 Codex 服务拒绝 `turn/interrupt` 与 `thread/name/set` 时桥接返回错误且不污染本地标题；投递其他线程或轮次的 `error` 通知不影响当前轮次。

## 命令、输入与模型列表

- **现状**：
  - `helper/codexbridge/bridge.go` 的 `runReviewTurn` 忽略 `/review` 后的目标参数，始终写死 `target: {type: "uncommittedChanges"}`（协议 `ReviewStartParams.target` 支持 `uncommittedChanges` / `baseBranch` / `commit` / `custom`）。
  - `runCompactTurn` 在 `thread/compact/start` 返回 `{}` 后立即发送 `compact_boundary` 与 `result` 并释放轮次；`codex-cli 0.174.0` 实测压缩会走完整 turn 生命周期（`turn/started` → `item/started(contextCompaction)` → `item/completed(contextCompaction)` → `turn/completed`，不再发旧版 `thread/compacted`），提前释放会导致状态错乱并重复发送 `compact_boundary`。
  - `buildUserInputs` 在图片解码或写临时文件失败时静默跳过图片并继续提交文字，用户收不到失败原因。
  - `finishActiveTurnLocked` 只要 `b.lastUsage != nil` 就写入本轮 `usage`，但 `b.lastUsage` 仅在 `/clear` 清零，后续轮次若无新用量通知会重复上报前一轮用量。
  - `loadModels` 只请求第一页 `model/list`，未读取 `nextCursor` 继续翻页。
- **做法**：
  - `/review` 按以下规则解析参数：无参走 `uncommittedChanges`、`--base <分支>` 走 `baseBranch`、`--commit <sha>` 走 `commit`、其余文字走 `custom`（`instructions`）。
  - `/compact` 复用流式轮次等待 `turn/completed` 收尾，`compact_boundary` 统一在收到 `contextCompaction` 时发一次（旧版 `thread/compacted` 做同轮去重）。
  - 图片准备失败时中止本轮并向用户返回错误；每轮开始或结束时重置 `b.lastUsage`；`loadModels` 按 `nextCursor` 循环拉取全部模型页。
- **验收**：使用模拟 Codex 服务逐项覆盖上述 5 个场景的单元测试全部通过。

## 历史用户图片恢复

- **现状**：`helper/codexstore/transcript.go` 的 `consumeMessage` 与 `extractContentText` 只提取 `text` 字段，图文消息恢复后丢图、纯图片消息被整条跳过；`helper/internal/harness/codex.go` 的 `codexRecord.Image` 直接返回未实现错误。`codex-cli 0.174.0` 实测 rollout 记录的 `response_item`（`role: "user"`）中，图片已通过 `{"type": "input_image", "image_url": "data:image/...;base64,..."}` 内嵌存储，不依赖临时文件，且其前会附带一条 `{"type": "input_text", "text": "<image name=[Image #1] path=\"...\">"}` 占位标签。
- **做法**：在 `helper/codexstore` 解析 `input_image` 块为历史图片块并过滤 Codex 自动插入的 `<image name=... path="...">` 占位文本，同时实现 `codexRecord.Image` 按记录内嵌的 data URL 返回图片数据。
- **验收**：含图与纯图的 Codex 历史会话重开后可正常展示图片，且用户气泡中不出现 `<image ...>` 占位标签。
