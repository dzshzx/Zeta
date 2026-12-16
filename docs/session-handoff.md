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
