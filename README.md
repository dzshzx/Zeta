# Zeta

Zeta 是面向 [Claude Code](https://github.com/anthropics/claude-code)、[Antigravity CLI](https://antigravity.google) 与 [Codex CLI](https://github.com/openai/codex) 的跨平台原生客户端。多端共用 Go 核心，主力场景是经 SSH 连接远程 Linux 主机开发。

| 平台 | 界面框架 | 系统与连接 | 状态 |
|---|---|---|---|
| **Windows** | Go + mygo | Windows x64，复用本机 OpenSSH 配置与 `~/.ssh` 密钥 | 正式发布（MSI） |
| **Android** | Kotlin + Jetpack Compose + Miuix | Android 15+（arm64）；SSH 直连无需 root，本机 Debian 与手机操作需 root | 正式发布（APK） |

## 核心能力

- **远程开发与多端同步**：经 SSH 连接一台或多台 Linux 主机（arm64 / x86-64，需 `bash`、coreutils 及至少一款 CLI），桌面与手机可同时附着同一会话，断线重连不丢进度。
- **多工具统一管理**：同一设备共存多款 CLI，统一管理会话、原生 Markdown / 数学公式排版、思考与工具调用、子代理与后台任务，直接读写真实配置并管理账号、额度与中转。
- **与终端来回交接**：同一会话可在远程终端与 Zeta 之间接力，配好 `SessionStart` hook 后终端接回时 Zeta 自动让出。
- **Android 扩展能力**（仅 Android，按需开启）：后台虚拟屏手机操作、通知/日程/文件/健康数据读取、语音与数字助理（HyperOS + LSPosed 支持长按电源键唤起与超级岛）、定时/通知触发任务及可选的本机 Debian 环境。

## 截图

来自 Android 模拟器测试版（假数据生成，`tools/phone-probes/readme-shots.sh`）：

<p>
  <img src="docs/screenshots/chat.png" width="24%" alt="对话与代码排版">
  <img src="docs/screenshots/steps.png" width="24%" alt="思考与工具调用步骤">
  <img src="docs/screenshots/phone-tool.png" width="24%" alt="后台虚拟屏操作手机">
  <img src="docs/screenshots/settings.png" width="24%" alt="设置首页">
</p>

## 安装与上手

所有正式安装包均发布在 [GitHub Releases](https://github.com/dzshzx/Zeta/releases)。

- **Windows**：下载 `Zeta-vX.Y.Z.msi` 双击安装（装于 `%LOCALAPPDATA%\Programs\Zeta`，无需管理员；配置存 `%APPDATA%\Zeta`；未做代码签名会有 SmartScreen 提示），添加远程主机即可，后续在 设置 › 关于 中应用内更新。
- **Android**：下载 `Zeta-vX.Y.Z.apk`（也可经 [Obtainium](https://github.com/ImranR98/Obtainium) 跟踪 `https://github.com/dzshzx/Zeta`）。SSH 直连直接添加设备；若用本机 Debian 与手机操作，在 root 管理器授权后按引导初始化。安装前建议核对校验与签名证书（`Signer #1 certificate SHA-256 digest` 应为 `1b89b1ab1d2274b98847c466b19bbf51f9ef997cb08956d9ed4b4caa7fba2403`，支持直接覆盖升级）：

  ```bash
  sha256sum -c Zeta-vX.Y.Z.apk.sha256
  apksigner verify --print-certs Zeta-vX.Y.Z.apk
  ```

- **主机命令行入口**：Zeta 连过主机后自动部署 `~/.cache/<ZETA_NAME>/bin/zeta-helper`，提供 `zeta-helper switch`（三家工具多账号与中转冷切换）与 `zeta-helper usage`（用量统计、订阅等值美元折算与跨机同步，计价见 [docs/usage-pricing.md](docs/usage-pricing.md)）。

<details>
<summary>终端接回时自动让出会话（可选 hook 配置）</summary>

Zeta 连过远程主机后即自动安装 `zeta-helper`。可在应用内配置，或手动将以下公共 hook 条目加入对应工具的 `SessionStart`：

```json
{"type": "command", "command": "h=~/.cache/\"${ZETA_NAME:-zeta}\"/bin/zeta-helper; [ -x \"$h\" ] || h=~/.cache/zeta-dev/bin/zeta-helper; [ -x \"$h\" ] && exec \"$h\" session-start; exit 0", "timeout": 30}
```

- **Claude Code**（`~/.claude/settings.json` 的 `hooks` 内）：`"SessionStart": [{"hooks": [<上述条目>]}]`
- **Codex CLI**（`~/.codex/hooks.json`）：`{"hooks": {"SessionStart": [{"hooks": [<上述条目>]}]}}`
- **Antigravity CLI**（`~/.gemini/config/hooks.json`）：加入 `"zeta-handoff": {"enabled": true, "SessionStart": [<上述条目>]}`

</details>

<details>
<summary>Android 权限说明（仅 Android）</summary>

| 权限 | 用途 |
|---|---|
| root | 本机 Debian 环境、后台虚拟屏及一键授予其余权限（仅连远程主机时不需要） |
| 无障碍服务 | 手机读屏与点按；经无障碍叠加层绘制顶部胶囊、边缘流光与结果卡片 |
| 通知 | 展示对话进度、等待确认与保活；通知上可直接允许/拒绝确认（HyperOS 配合 LSPosed 上超级岛） |
| 通知使用权 / 通知历史 | 通知触发定时任务；查询已划掉的通知（如验证码） |
| 后台运行 / 精确闹钟 / 自启动 | 息屏保活与定时任务准时触发 |
| 麦克风 / 健康数据（只读） | 按住说话；读取步数、睡眠、心率等汇总 |
| 后台弹出界面（HyperOS） | 从顶部胶囊点击回到 Zeta |
| 网络 | 连远程主机、下载本机环境、检查更新 |

</details>

## 隐私

- 无统计、无广告、无崩溃上报，没有 Zeta 自己的服务器；对话与启用的手机工具结果只经所选 CLI 发往对应的模型服务方或你配置的中转。
- Zeta 自身联网仅用于连接你的远程主机、安装 Debian 环境及经 GitHub（连不上时经 `gh-proxy.com`）检查更新。

## 从源码构建

工具链：JDK 25、Android SDK、Go（版本见 [go.mod](go.mod)）；打包 Windows MSI 另需 `wixl`。开发规范与测试细节见 [AGENTS.md](AGENTS.md)。

- **Android**：`tools/gradle :app:assembleDebug`（测试版包名 `com.dzshzx.zeta.dev`，可与正式版共存）。
- **Windows**：在 Linux 执行 `hub/scripts/assets.sh && windows/installer/build.sh` 生成 `Zeta-v<版本>.msi`（见 [docs/desktop.md](docs/desktop.md)）。

## 文档与社区

- **架构与协议**：[核心边界](docs/core.md) · [Claude Code 协议怪癖](docs/claude-protocol.md) · [多语言](docs/i18n.md) · [用量计价](docs/usage-pricing.md)
- **各端与扩展**：[Windows 桌面版](docs/desktop.md) · [Android 界面](docs/ui.md) · [数字助理与超级岛](docs/assistant.md)
- **测试与发版**：[测试与模拟器](docs/testing.md) · [真机手动清单](docs/manual-checks.md) · [发版与签名](docs/release.md)
- **反馈与参与**：Bug / 建议请提 [Issue](https://github.com/dzshzx/Zeta/issues)，安全问题见 [SECURITY.md](SECURITY.md)，参与方式见 [CONTRIBUTING.md](CONTRIBUTING.md)。
- **鸣谢**：[Eta](https://github.com/Mangi-11/Eta)、[Miuix](https://github.com/compose-miuix-ui/miuix)、[mygo](https://github.com/egoist/mygo)、[COUI 2](https://github.com/suqi8/coui)、[Claude Code](https://github.com/anthropics/claude-code)、[Antigravity CLI](https://antigravity.google) 与 [Codex CLI](https://github.com/openai/codex)。
- **许可证**：[Apache License 2.0](LICENSE)（[NOTICE](NOTICE)）；Android 第三方许可见 [THIRD_PARTY.md](THIRD_PARTY.md)，桌面端在应用内 设置 › 关于 › 开源许可 查看。个人维护的非官方项目；Claude、Antigravity、Codex 分别为各自所有者的商标，Zeta 与上述公司没有关联。
