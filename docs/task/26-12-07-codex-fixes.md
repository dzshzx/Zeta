# Codex 权限模型重整与桥接缺陷修复

目标：Codex 权限收成设置页与聊天页同一组两档，并修补已核实的 Codex 桥接与记录解析缺陷（`codex-cli 0.174.0`）。敏感提问（`isSecret`）遮罩输入已由 `TODO.md`「延后」独立跟踪，不在此重复。

## 进度

- [x] 权限收成「自动审批」「完全放行」两档（见「权限模式」）
- [ ] 默认档与思考强度的三处不一致（见「权限模式」的「未做」）
- [x] 修正控制应答错误吞没与跨会话错误通知隔离（见「控制应答与通知隔离」）
- [x] 修正 `/review`、`/compact`、图片失败处理、用量复用与模型分页（见「命令、输入与模型列表」）
- [x] 补齐历史用户图片恢复（见「历史用户图片恢复」）
- [x] 步骤与消息照 Codex 的真实格式解析，实时与历史一致（见「步骤与消息格式」）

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
