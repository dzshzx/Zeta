# Codex 权限模型重整与桥接缺陷修复

目标：Codex 权限收成设置页与聊天页同一组两档，并修补已核实的 Codex 桥接与记录解析缺陷（`codex-cli 0.174.0`）。敏感提问（`isSecret`）遮罩输入已由 `TODO.md`「延后」独立跟踪，不在此重复。

## 进度

- [x] 权限收成「自动审批」「完全放行」两档（见「权限模式」）
- [ ] 修正控制应答错误吞没与跨会话错误通知隔离（见「控制应答与通知隔离」）
- [ ] 修正 `/review`、`/compact`、图片失败处理、用量复用与模型分页（见「命令、输入与模型列表」）
- [ ] 补齐历史用户图片恢复（见「历史用户图片恢复」）

## 权限模式

- **两档**：设置页「默认权限模式」与聊天页菜单同一组，都不开沙箱、都让 Codex 来问（`approval_policy=on-request`），差别在由谁答。「完全放行」（默认）把 Codex 内置拦下的高危命令和用户规则里写了要问的命令留给用户，别的确认由 `helper/codexbridge/modes.go` 的 `autoAccept` 当场同意（MCP 服务器自己的表单和模型的提问仍由用户答）；「自动审批」交给 Codex 的自动审核（`approvals_reviewer=auto_review`），可能同意也可能拒绝。
- **不用 `never`**：`codex-cli 0.177.3` 实测，`approval_policy=never`（含 `--yolo`）遇到 `rm -rf` 一类内置高危命令不问就直接拒绝；`on-request` 加不开沙箱时，命令里只有它们会来问，`git reset --hard`、`sudo`、`chmod -R` 等直接执行。`untrusted` 已不支持，写了整个 Codex 起不来。
- **配置**：设置页写 `~/.codex/config.toml` 的 `approval_policy`、`approvals_reviewer`、`sandbox_mode` 三项，终端里的 `codex` 同样生效；设置页说明里写明会关闭沙箱。读的时候见 `harnessdef.CodexConfigMode`：配置里还开着沙箱的（早先设置页的只读、按需询问、自动执行）按自动审批，不变成完全放行；配置读不成也先按自动审批，打开会话前再读一次。`untrusted` 在设置页照原文显示，选一档即写回能用的值。附加目录经 `runtimeWorkspaceRoots` 告诉 Codex。
- **名字**：两档的取值沿用已发布版本的 `full-auto` 与 `danger-full-access`，升级时还在跑的旧桥接、旧客户端与存着的定时任务都认得。其余旧档名与别的工具的模式名由 `harnessdef.NormalizeCodexMode` 换算，同一张表经 `HarnessInfo.ModeAliases` 给手机端：原来就全部放行的换成完全放行，其余换成自动审批。
- **未做**：
  - 项目目录的 `.codex/config.toml` 也能设审批人，桥接按它定默认档，`conv` 的 `DefaultMode` 只读家目录的。后台运行先起的进程切回没选过模式的用户时，可能用了家目录的那一档。做法：桥接在 `initialize` 应答里报配置对应的默认档，`conv` 优先用它。
  - 分支会话没指定模型时，`thread/fork` 用配置默认的模型与思考强度，不沿用原会话的（`thread/resume` 会沿用）。做法：`forkPlan` 把原会话的模型与强度带给桥接。
  - 恢复默认思考强度后 `turn/start` 不带 `effort`，Codex 仍按上一轮的跑，界面却显示默认。做法：恢复后的下一轮显式带上默认强度，当前模型不支持时带模型自己的默认。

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
