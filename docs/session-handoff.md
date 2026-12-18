# 终端交接与主机 CLI

Zeta 连接远程 Linux 主机后自动部署 `~/.cache/<ZETA_NAME>/bin/zeta-helper`（正式版为 `zeta`，测试版为 `zeta-dev`）。

## 命令行子入口

- `zeta-helper switch`：切换 Claude Code、Antigravity CLI 与 Codex CLI 的账号与中转配置。
- `zeta-helper usage`：统计各工具 token 用量、按订阅等值美元折算并跨机同步，计价口径见 [用量计价](usage-pricing.md)。
- `zeta-helper session-start`：供 CLI 的 `SessionStart` hook 调用，登记终端接管并在终端接回会话时通知 Zeta 自动让出。

## SessionStart hook 配置

可在应用内自动写入，也可手动将以下公共 hook 条目加入对应 CLI 的配置（进程归属与协议边界见 [Claude Code 协议怪癖](claude-protocol.md)）：

```json
{"type": "command", "command": "h=~/.cache/\"${ZETA_NAME:-zeta}\"/bin/zeta-helper; [ -x \"$h\" ] || h=~/.cache/zeta-dev/bin/zeta-helper; [ -x \"$h\" ] && exec \"$h\" session-start; exit 0", "timeout": 30}
```

- **Claude Code**（`~/.claude/settings.json` 的 `hooks` 内）：`"SessionStart": [{"hooks": [<上述条目>]}]`
- **Codex CLI**（`~/.codex/hooks.json`）：`{"hooks": {"SessionStart": [{"hooks": [<上述条目>]}]}}`
- **Antigravity CLI**（`~/.gemini/config/hooks.json`）：加入 `"zeta-handoff": {"enabled": true, "SessionStart": [<上述条目>]}`

## Antigravity 的共享 server

agy 1.6.0 起，`agy --server` 终端和 `agy agentview` 打开的对话都由同一个 `agy server` 进程托管，会话锁也在它手里。这类对话在 Zeta 里照样显示「别处运行」，但不能接管或结束：向那个进程发信号会中断它托管的所有对话。等它回答结束，并在终端或 Agent View 里退出这个对话后，就能在 Zeta 继续。裸 `agy` 与 `agy --no-server` 不受影响，照旧可以接管。

在 Zeta 续过的对话，再用 `agy --server` 或 Agent View 打开前，先运行 `agy server restart`：正在跑的共享 server 会一直用内存里的旧上下文，看不到 Zeta 续的内容（agy 1.6.0 实测）。

切换 Antigravity 账号时，Zeta 会重启正在运行的共享 server，让它改用新登录；它还有对话在回答时不能切换。实测依据见 [任务记录](task/archive/26-12-18-agy-160-shared-server.md)。

## Codex 的后台服务

Codex 的 app-server 一个进程托管多个对话：连着常驻后台服务（`codex app-server daemon`）的 `codex` 终端、远程控制和 IDE 打开的对话都在它里面，对话的写锁（`thread-writer-locks/<id>.lock`）也在它手里。有进程持着写锁时，Codex 拒绝别的进程恢复这个对话。Zeta 把这类对话显示为「别处运行」，但不能接管或结束；在终端里退出对话约 1 分钟后，服务放开写锁，就能在 Zeta 继续。经远程控制打开的对话，客户端断开后服务仍持着写锁（Codex 0.179.0 实测超过 7 分钟）。
