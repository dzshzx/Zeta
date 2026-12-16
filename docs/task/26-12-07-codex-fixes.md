# Codex 权限模型重整与桥接缺陷修复

目标：Codex 的审批策略、审批方和沙箱在设置页与聊天页都能逐项选，并修补已核实的 Codex 桥接与记录解析缺陷（`codex-cli 0.174.0`）。敏感提问（`isSecret`）遮罩输入已由 `TODO.md`「延后」独立跟踪，不在此重复。

## 进度

- [x] 审批策略、审批方和沙箱逐项选，设置页定默认、对话里另选（见「权限模式」）
- [x] 项目层权限与思考强度的三处不一致（见「权限模式」）
- [x] 修正控制应答错误吞没与跨会话错误通知隔离（见「控制应答与通知隔离」）
- [x] 修正 `/review`、`/compact`、图片失败处理、用量复用与模型分页（见「命令、输入与模型列表」）
- [x] 补齐历史用户图片恢复（见「历史用户图片恢复」）
- [x] 步骤与消息照 Codex 的真实格式解析，实时与历史一致（见「步骤与消息格式」）

## 权限模式

- **三项**：审批策略、审批方和沙箱逐项选。设置页写 `~/.codex/config.toml` 的 `approval_policy`、`approvals_reviewer`、`sandbox_mode`，与终端里的 `codex` 共用；没设的是从不询问、由我审批、完全访问（`harnessdef.CodexPermissionDefaults`）。桥接在打开会话和每次开轮前经 `config/read` 现读，改完下一轮生效；读不到时沿用上次的，从没读到过就按需询问、只写工作区。
- **对话里另选**：对话的模式是 `config`（照设置）或「键=值,键=值」，没写的项照设置。选中、取消都由 `HarnessInfo.TogglePermission` 算，手机经中枢的 `composer.permission` 只报键和值。`/review`、`/compact` 的请求带不了权限，先经 `thread/settings/update` 写进会话。
- **权限档优先**：`default_permissions` 优先于 `sandbox_mode`（`codex-cli 0.178.0` 实测）。内置的 `:read-only`、`:workspace`、`:danger-full-access` 换成对应的沙箱，且与自定义权限档一样不读取 `[sandbox_workspace_write]` 里的联网和额外可写目录；用户自己定义的把档名经 `permissions` 转给 Codex，不能与 `sandbox`、`sandboxPolicy` 同时传。在设置页改沙箱会连它一起改。审批策略写成按类别细分的表时原样转给 Codex，设置页显示「自定义」。
- **从不询问的代价**：`approval_policy=never` 遇到 `rm -rf` 一类内置高危命令不问就直接拒绝；`on-request` 加完全访问时，命令里只有它们会来问。从不询问或完全访问（`danger-full-access`）时 MCP 工具的确认由桥接当场同意，MCP 服务器自己的表单和模型的提问仍由用户答。`untrusted` 已不支持，写了整个 Codex 起不来，设置页照原文显示，选一项即写回能用的值。
- **旧名字**：已发布版本的 `full-auto`、`danger-full-access` 和别的工具的模式名由 `harnessdef.NormalizeCodexMode` 换算，同一张表经 `HarnessInfo.ModeAliases` 给手机端：原来全部放行的换成从不询问加完全访问，其余换成需要时询问加自动审核，不落到照设置。v0.8.29 在设置页选过「完全放行」的用户，`config.toml` 里落的是 `on-request`、`user`、`danger-full-access`，因完全访问同样会由桥接当场同意 MCP 工具确认，升级后自动同意 MCP 工具确认的行为保持不变。升级时还在跑的旧桥接不认新写法，权限没变就接着用，要换时收掉它、续上会话起新的。
- **自动放行**：对话之间发消息时按实际生效的三项判断（`harnessdef.CodexAutoApproves`）：完全访问，或出沙箱时交给自动审核的，才算自动放行。桥接在 `initialize` 应答与配置变更推送的 `system/status` 中上报包含项目层 `.codex/config.toml` 的实际生效三项（`config_permissions`），`conv` 优先按它判断自动放行，未上报时退回读取 `~/.codex/config.toml`。
- **分叉与思考强度**：Codex 分支会话（`thread/fork`）在用户未另选模型与思考强度前，起进程时沿用原会话实际在用的模型与思考强度，且不改用户显式覆盖语义；分支后启动前若显式改选或恢复默认，按新选择起进程。思考强度恢复默认时，桥接先刷新 `config/read` 的 `model_reasoning_effort`，并在下一轮 `turn/start` 显式带出默认强度（配置未设或超出当前模型支持列表时带模型自己的默认）。

## 控制应答与通知隔离

- `turn/interrupt`、`thread/name/set` 失败时回控制错误，标题只在改成后更新；中断失败时这一轮照常继续。
- 子代理的通知和主对话走同一条连接，`stream.go` 的 `otherThread` 按 `threadId` 滤掉别的会话的全部通知；`error` 通知另核对 `turnId`。
- 轮次编号以开轮请求的应答为准：`/review` 的 `turn/started` 带的是内部子会话的编号，和应答、`turn/completed` 的不同。

## 命令、输入与模型列表

- `/review` 后面没写时审查未提交的改动，`--base <分支>` 审查与那个分支的差异，`--commit <提交>` 审查那次提交，其余文字当作审查要求。
- `/compact` 当成一轮等到 `turn/completed`，压缩标记跟 `contextCompaction` 步骤走。
- 图片解码或存临时文件失败时这条消息不发，把原因报给用户；用量只取本轮的通知，收到 `turn/completed` 后结算；模型清单按 `nextCursor` 读完各页。

## 历史用户图片恢复

- 图片数据在 `response_item` 用户消息的 `input_image` 里，用户写的文字在紧跟的 `UserMessage` 条目里，两边合起来还原；`codexstore.ReadSessionImage` 按「行号.序号」取图。

## 步骤与消息格式

`codex-cli 0.177.3` 用 `gpt-6-luna`、`gpt-6.1-terra`、`gpt-6.2-sol`、`gpt-6.3-astra` 各跑真实会话，并抽查 0.128 到 0.177 的会话记录，结论：

- **同一种步骤两种写法**：实时通知是驼峰字段，会话记录是蛇形字段，命令、改动、路径的写法都不同，统一由 `helper/codexitem` 解析；样本见它的 `testdata`。
- **命令的外壳**：Codex 给的命令是 `/usr/bin/zsh -lc '…'` 拼成的一行，`codexitem.Unwrap` 拆掉。Codex 不给命令说明，标题按它认出的读文件、搜索来写。
- **历史以条目为准**：记录标了 `history_mode: paginated` 时按 `item_completed` 还原。`response_item` 是发给模型的原文，夹着 `AGENTS.md`、环境说明和包着多条命令的 `exec` 脚本。0.149 之前脚本里的命令没有另存条目，只能显示脚本本身。
- **分叉与子代理**：分叉出来的会话只记新增的部分，之前的由 `history_base` 指到原会话；子代理的记录开头是父会话的上下文，`subagent_history_start_ordinal` 之后才是它自己的。分叉会话的累计用量接着原会话的往上加，历史与实时都连原会话的轮次一起算；子代理的从 0 数起。列表预览、搜索和执行树只看分叉之后的。
- **看不到的**：补丁校验不通过时 Codex 不发步骤；MCP 结果太大时记录里被截断，其中的图片重开对话后取不回；派给子代理的正文在记录里是密文。
