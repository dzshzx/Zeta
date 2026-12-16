# Zeta

面向 Claude Code、Antigravity CLI 与 Codex CLI 的原生客户端，共用 Go 核心，主攻 SSH 远程开发。

| 平台 | 界面框架 | 系统与连接 | 状态 |
|---|---|---|---|
| **Windows** | Go + mygo | x64，复用 OpenSSH 密钥 | 正式（MSI） |
| **Android** | Compose + Miuix | 15+ arm64；SSH 免 root，扩展需 root | 正式（APK） |

## 核心能力

- **远程开发**：经 SSH 连 Linux 主机，桌面与手机可同时附着同一会话，断线不丢进度。
- **多工具管理**：原生排版、思考/工具步骤与子代理，直接读写真实配置、账号与额度。
- **终端交接**：配好 `SessionStart` hook 后终端接回时自动让出（[配置](docs/session-handoff.md)）。
- **Android 扩展**：后台虚拟屏操作、个人数据、语音助理（超级岛）、定时任务与 Debian。

## 截图

模拟器假数据截图（`tools/phone-probes/readme-shots.sh`）：

<p>
<img src="docs/screenshots/chat.png" width="24%" alt="对话">
<img src="docs/screenshots/steps.png" width="24%" alt="步骤">
<img src="docs/screenshots/phone-tool.png" width="24%" alt="手机工具">
<img src="docs/screenshots/settings.png" width="24%" alt="设置">
</p>

## 安装与上手

安装包见 [Releases](https://github.com/dzshzx/Zeta/releases)。

- **Windows**：装 MSI（未签名有 SmartScreen 提示），添主机即可应用内更新。
- **Android**：装 APK（支持 Obtainium），装前核对 [证书](release/signing-certs.txt) 与 sha256。
- **权限**：SSH 免 root；本机 Debian 与手机操作需授权，见 [Android 权限](docs/android-permissions.md)。
- **主机 CLI**：连机后自动部署 `zeta-helper`，提供 `switch`、`usage` 与 `session-start`。

## 隐私与构建

- **隐私**：无统计与自有服务；仅连主机、装 Debian 及经 GitHub（或 `gh-proxy.com`）查更新联网。
- **构建**：JDK 25、Android SDK、Go（见 `go.mod`），MSI 需 `wixl`；规范见 [AGENTS.md](AGENTS.md)。
- **Android 构建**：`tools/gradle :app:assembleDebug`（测试版可与正式版共存）。
- **Windows 构建**：Linux 跑 `hub/scripts/assets.sh && windows/installer/build.sh`。

## 文档与协议

- [核心](docs/core.md) · [终端交接](docs/session-handoff.md) · [计价](docs/usage-pricing.md)
- [Claude 怪癖](docs/claude-protocol.md) · [桌面版](docs/desktop.md) · [多语言](docs/i18n.md)
- [界面](docs/ui.md) · [数字助理](docs/assistant.md) · [权限](docs/android-permissions.md)
- [测试](docs/testing.md) · [真机清单](docs/manual-checks.md) · [发版](docs/release.md)
- **参与鸣谢**：[参与](CONTRIBUTING.md) · [安全](SECURITY.md)；谢 Eta、Miuix、mygo、COUI 2 与各 CLI。
- **协议**：[Apache-2.0](LICENSE)（[NOTICE](NOTICE)）· [第三方](THIRD_PARTY.md)；个人非官方项目。
