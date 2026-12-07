# Zeta 架构与模块说明

Zeta 是面向多个 Code Agent（Claude Code 与 Antigravity CLI `agy`）的跨平台原生客户端，主力场景是经 SSH 连接远程 Linux 主机开发，Android 端另提供手机操作与可选的本机 Debian 环境。

## 职责划分

- **多端共有（Go 核心与中枢）**：远程 Linux（或手机本机 Debian）的双工具会话管理、工具配置页、MCP、Swarm、子代理与后台任务、账号额度与中转、诊断、终端交接。逻辑统一写在 Go 核心与中枢（`helper/`、`client/`、`hub/`，详见 `docs/core.md`），各端只保留原生界面。
- **Android 独有（`app/`）**：手机操作与后台虚拟屏、悬浮层、语音与数字助理、定时任务与通知触发、超级岛、存储与备份、本机 Debian 环境。正式版包名 `com.dzshzx.zeta`，测试版 `com.dzshzx.zeta.dev`。
- **Windows（`windows/`）与 iOS（`ios/`）**：覆盖远程主机开发与各自桌面/移动端原生体验。

## 产品定位

产品与版本红线见 `AGENTS.md`「架构与产品红线」。各端按以下边界分工：

- 各端采用原生界面框架：Android 为 Kotlin + Jetpack Compose + Miuix（补充件与用法见 `docs/ui.md`），Windows 为 Go + mygo，iOS 为 Swift + SwiftUI。
- 第三方模型供应商统一作为各工具原生的「中转」接入；工具配置页按 `harness` 直接读写各工具真实配置文件（`~/.claude`、`~/.gemini`、`AGENTS.md`）。
- SSH 直连远程主机无需 root；Android 本机 Debian、手机操作与一键授权以设备已具备 root 为前提。

## 模块与文档导航

| 目录 / 文档 | 职责 |
|---|---|
| `helper/`（Go） | Linux 端守护与工具 `zeta-helper`（`core` / `serve`、`host-run` 托管守护进程、`bridgekit` / `agybridge` / `codexbridge` 进程内桥接、`occupancy`、`claudecfg`、`claudestore` / `agystore` / `codexstore`、`accounts`、`claudeswitch` / `switchcli`、`reading` / `acctlog` / `usagestats`），详见 `docs/core.md` |
| `cmd/`（Go） | `claude-switch` 与 `agent-usage` 的过渡兼容薄壳（调用 `helper/claudeswitch` 与 `helper/usagestats`，不随安装包带程序） |
| `client/`（Go） | 客户端共用的 SSH 直连（`client/sshlink`）、主机命令与 serve 连接（`client/hostlink`）、草稿（`client/drafts`） |
| `hub/`（Go） | 三端共用的 Go 中枢状态机与桥接层（`hub/mobile`、`hub/androidbridge`、`hub/cmd/zeta-hub`、`hub/cmd/zeta-ios`）；Windows 直接链接、iOS 经 XCFramework 链接、Android 以 `libzeta_hub.so` 子进程接入（详见 `docs/core.md`「Android 共用中枢」），设备访问经 `hub.Ports` 按平台注入（必选 `Connector`/`Files`、可选 `SSHConfig`/`LocalEnv`，由 `host.Devices` 实现） |
| `app/`（Kotlin） | Android 客户端与 LSPosed 模块（数字助理与 LSPosed 详见 `docs/assistant.md`）；本机 Debian 单次文件/环境操作由 `EnvShell` 与 `LocalHelper` 承接 |
| `windows/`（Go + mygo） | Windows 桌面端，在 Linux 上开发与测试，详见 `docs/desktop.md` |
| `ios/`（Swift + SwiftUI） | iOS 客户端（仅存在代码，无任何可用性验证；CI 仅手动触发），见 `docs/ios.md` |
| `docs/core.md` | Go 核心协议、`zeta-helper` 方法清单与 `zeta-hub` 接入说明 |
| `docs/usage-pricing.md` | 三家工具官方价格来源、单套订阅等值美元口径与倍率实测依据 |
| `docs/claude-protocol.md` | Claude Code `stream-json` 控制协议与终端交接实测细节 |
| `docs/i18n.md` | 多语言文字表、核心错误码与出字约定 |
| `docs/testing.md` | 模拟器搭建、假 Claude、`tools/vd` 与设备回归细则 |
| `docs/release.md` | 签名（lineage v3）与发版流程 |
