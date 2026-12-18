# Antigravity CLI 1.6.0 共享 server 适配

目标：实测 agy 1.6.0 新开放的共享 server（`agy server`），决定要不要脱离 ACP 直连它，并消除它带来的误判与误杀。

## 进度

- [x] 实测直连可行性并定下接入方式（见「接入方式」）
- [x] 查清锁与进程模型（见「锁与进程模型」）
- [x] 占用判定与换号适配（见「改动」）
- [x] 核对自动压缩变量与发图落盘（见「压缩窗口」「发图落盘」）

全部实测在隔离的 PID 与挂载命名空间、独立 `HOME` 里用官方清单下载的 agy 1.6.0（linux-x64）完成。

## 接入方式

**结论：保留 `agy acp --process-per-session`，不直连共享 server。**

共享 server 在回环地址随机端口上提供 Connect 协议（JSON 与二进制都收），端口与令牌写在 `~/.gemini/antigravity-cli/daemon/cli-server.json`（权限 600），请求须带 `x-codeium-csrf-token`。最小原型逐项调通了流式思考与回复、工具调用与改动、权限审批、提问、换模型、逐轮分叉、插话、取消、发图、子代理与额度，所以不是做不到，而是不该做：

- **接口私有且庞大**：全部走未公开的 `exa.language_server_pb.LanguageServerService`（429 个方法、约 1790 个消息，从二进制内嵌的描述符里抽出）。1.5.32 到 1.6.0 新增 5 个方法、28 个字段、1 个字段改名。版本偏差只由官方客户端比对发现文件里的版本号与二进制标识，server 自己不校验客户端。
- **产品语义在客户端层**：权限策略、计划模式的提示、Orchestrator 的模型配对、自动压缩阈值都由官方客户端拼进每条消息，直连就要自己重做并逐版跟进；ACP 层已经做好。
- **出错时放行**：漏传或写错权限字段时 server 不报错（不认识的枚举名被静默丢弃），直接执行命令。
- **故障面变大**：一个进程托管所有会话，它重启或崩溃时所有会话一起中断；`--process-per-session` 各会话互不影响。

## 锁与进程模型

| 进程 | `daemon/cli-server.lock` | `presence/<id>.lock` |
|---|---|---|
| `agy … --log-file=… server run`（后台）或 `agy server`（前台） | 持有 | 只持有正有终端或 Agent View 附着的会话的 |
| `agy --server`（附着的终端）、`agy agentview` | 无 | 无 |
| `agy`、`agy --no-server`（独立终端） | 无 | 持有自己的 |
| `agy acp` 及其 `--worker`（1.5.32 与 1.6.0） | 无 | 无，一轮进行中也不持有 |

- 裸 `agy` 默认仍是独立终端；`--server`、`agentview` 或设置 `sharedServer` 才附着或拉起共享 server。1.5.32 要设 `AGY_ENABLE_SHARED_SERVER=1` 才有 `server` 子命令。
- 附着的终端退出会话后，server 约 0.2 秒内放开那把会话锁，**哪怕这一轮还在后台跑**。没人附着时 server 只开着 `conversations/<id>.db`，跑完闲下来约 30 秒后才关；在 Agent View 里浏览或搜索不会打开它。所以判断共享 server 占着哪些会话，要看会话锁，再加上「会话库开着且摘要里在跑」。
- server 执行命令时派生一个沙箱进程，命令行只有裸 `agy`，与独立终端一样，靠环境变量 `_EXEBOX_SBOXSERVE` 区分。`agy acp`（两个版本）与 `agy --no-server --dangerously-skip-permissions` 执行命令时没有见到它。
- **`agy acp` 不看会话锁**：恢复一个正开在共享 server 里的会话会成功，两边随后各写各的，历史分叉。所以共享 server 里的会话必须继续报「被占用」。
- **共享 server 会一直用内存里的旧上下文**：会话在终端退出、到 Zeta 续聊几轮，再附着回同一个 server，看不到也不知道 Zeta 续的内容，会话库已经关掉也一样；重启 server 后恢复正常。独立终端没有这个问题。会话记录文件里各轮都在，不丢。
- `agy server restart`：空闲时约 4 秒，进程号、端口与令牌都换；有会话在回答时拒绝（退出码 1，server 不动）；`--wait` 等各轮结束再重启，但转入后台的命令仍会被取消；`--force` 立即中断。重启不保留原来的全局参数（如 `--add-dir`）与环境变量，它们取自执行 `restart` 的那个进程。
- 换掉登录文件后，正在跑的 server 会先继续用内存里的旧登录答话，之后才失效。登录无效或不在时 `restart` 会停掉旧 server 又起不来新的。

## 改动

- `helper/agystore/proc.go`：`SharedServerCommand` 跳过全局参数认出共享 server；`IsAgySessionCmdline` 排除它与其余短命令；`IsCommandSandbox` 认出它的命令沙箱，换号扫描进程时不当成终端。
- `helper/occupancy/`：占着会话的是共享 server 时标 `Shared`，没人附着但还在跑的会话也算（`agystore.SharedServerSessions`），同一会话另有占用者时除外（server 还没关会话库，跑的是别人）。会话仍报被占用，但接管不可用、结束时报错说明，任何路径都不向它发信号；此前接管其中一个闲着的会话会连带结束所有会话。
- `helper/accounts/agy/server.go`：换登录后带着原来的参数与环境重启正在跑的共享 server，不带 `--force`。它托管的会话还在回答时算作换号的阻碍。

## 压缩窗口

`AGY_CLI_AUTO_COMPACT_OVERRIDE` 在 1.5.32 与 1.6.0 的 `agy acp` 下都生效：60K 时上下文到 88K 压缩，没设时到 164K 仍不压缩。对共享 server 本身设它无效，由客户端换算后随消息带上。超过模型窗口的写法（`2M`、`150%`）agy 不认、按默认 512000 走（150% 实测在 554K 压缩），此前按封顶到模型窗口显示，已照实测改正 `helper/agybridge/compactwindow.go`。

## 发图落盘

1.5.32 与 1.6.0 的 `agy acp` 都把用户发的图存到 `brain/<id>/.user_uploaded/uploaded_media_<毫秒>.<扩展名>`，`ArtifactReader.List` 本来就不列以 `.` 开头的项，产物面板不受影响，只补了回归单测。1.6.0 新建的 `media_cas/` 在默认配置下是空的，不在会话目录里。

## 未覆盖

- 远程控制的常驻进程（`agy remote-control start`）也是共享 server，启动它会向外部登记这台机器，没有实测。占用判定按它持有的 `cli-server.lock` 认；换号时不重启它，而是当作还在运行的 agy 挡住，提示先退出。
- 换号后的 server 用两份真实账号往返切换没有测，测的是同一账号重新登录与换成无效登录。
