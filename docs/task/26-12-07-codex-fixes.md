# Codex 权限模型重整与桥接缺陷修复

目标：将 Codex 权限适配拆清为「设置页原生三项 + 聊天页审批三档」，消除有损归约导致关闭审批的问题，并修补已核实的 Codex 桥接、记录解析与远程设备码 OAuth 登录缺陷（`codex-cli 0.174.0`）。敏感提问（`isSecret`）遮罩输入已由 `TODO.md`「延后」独立跟踪，不在此重复。

## 进度

- [ ] 权限模型按沙箱与审批分离适配（见「权限模型分离」）
- [ ] 修正控制应答错误吞没与跨会话错误通知隔离（见「控制应答与通知隔离」）
- [ ] 修正 `/review`、`/compact`、图片失败处理、用量复用与模型分页（见「命令、输入与模型列表」）
- [ ] 补齐历史用户图片恢复（见「历史用户图片恢复」）
- [ ] 补齐 Codex 远程 OAuth（`--device-auth`）设备码登录协议与两端弹窗（见「远程设备码 OAuth 登录」）

## 权限模型分离

- **现状**：`helper/harnessdef/codex_modes.go` 将 `approval_policy` 与 `sandbox_mode` 有损归约为 4 个快捷档，导致 `on-request + danger-full-access` 被归约为 `danger-full-access`、再展开为 `never + danger-full-access` 并关闭用户要求的审批；`helper/codexbridge/bridge.go` 与 `modes.go` 在未显式切换模式时也会用默认档覆盖 `config.toml` 的沙箱配置；Codex 协议的 `approvals_reviewer`（`user` / `auto_review`，对应 `--approve-for-me`）目前只在桥接层接了一半：`helper/codexbridge/modes.go` 的 `loadApprovalsReviewer` 启动时经 `config/read` 读生效配置，`thread/start|resume|fork` 与 `turn/start` 显式带上，配置没设时按 `user` 发（`codex-cli 0.175.0` 起没设时符合条件的 OpenAI 会话默认 `auto_review`）；设置页与聊天页还没有入口。
- **做法**：
  - **设置页**：独立暴露 Codex 原生 3 项配置，直接读写 `~/.codex/config.toml` 原值——`sandbox_mode`（`read-only` / `workspace-write` / `danger-full-access`）、`approval_policy`（`on-request` / `never`，兼容 `untrusted`）、`approvals_reviewer`（`user` / `auto_review`）。
  - **聊天页**：只保留 1 个 3 档模式选择器，**只切换审批方式、不改动沙箱范围**，移除只读档：
    1. **按需询问**：`approvalPolicy = on-request`、`approvalsReviewer = user`
    2. **自动审批**：`approvalPolicy = on-request`、`approvalsReviewer = auto_review`
    3. **完全放行**：`approvalPolicy = never`
  - **桥接与会话层**：`helper/codexbridge` 以 `config.toml` 的 `sandbox_mode` 为基线（再叠加 `--sandbox` 收紧与 `--add-dir` 可写目录），仅按聊天页审批模式覆盖 `approvalPolicy` / `approvalsReviewer`；旧会话或外部传入的 `read-only` / `plan` / `full-auto` / `danger-full-access` 等旧模式名在桥接层做兼容映射，不再出现在界面选项中；后台运行切回用户默认时恢复配置基线，不再经有损快捷档展开。
- **验收**：单元测试覆盖 `danger-full-access + on-request + auto_review`、`danger-full-access + never`、`danger-full-access + on-request + user`、后台运行切回用户默认以及 `--sandbox` / `--add-dir` 叠加，均不篡改沙箱或审批策略；设置页两端可独立读写三项，聊天页只展示 3 档并正确下发。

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

## 远程设备码 OAuth 登录

- **现状**：`helper/accounts/codex/login.go` 的 `defaultLoginCommand` 启动 `codex login --device-auth` 并在后台轮询授权，不从 `stdin` 读回调 URL；目前 `helper/clilogin/flow.go` 仅提取验证网址而丢弃一次性设备码，且 `helper/harnessdef/info.go` 标为 `code_or_url`，两端引导粘贴授权码无法完成 OAuth 登录（当前仅 `sk-` API Key 登录与本机已有登录态可用）。
- **做法**：实测确认 `codex login --device-auth` 的设备码输出格式与退出行为，扩展核心登录协议返回设备码并在后台等待轮询结束，两端登录弹窗同步支持展示设备码与打开验证链接。
- **验收**：单元测试覆盖设备码解析、轮询成功/失败/取消路径；两端登录弹窗可完整走通 Codex 设备码远程 OAuth 登录。
