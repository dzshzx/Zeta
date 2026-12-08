# 待办

只记「要做什么」，不写具体做法，做完在同一次合入里删掉（能顺手做完的小事直接做，不进看板）。详细方案与进度按需建在 `docs/task/`（见 `docs/task/README.md`），对应条目末尾附相对路径链接。GitHub issue 仅用于接收外部反馈，确认要做的转入本文件并附编号（修完在提交说明里写 `Closes #编号`）。

- **接下来做**：已排好先后顺序，从上往下认领，由维护者决定，不超过 10 条。
- **先核实**：需先在真实环境取样或复现再定改法的项。
- **排队**：确认要做、暂未排上的项（新加前先搜一遍，避免重复）。
- **延后**：等前提条件成立后再做的项，写明触发条件。

## 接下来做

## 先核实

### 在真实 Claude Code 上取样

- [ ] **实测取消 `!` 命令且无后续回答时的事件序列，修正对话保持忙碌的问题。** [docs/task/26-12-07-claude-session-events.md](docs/task/26-12-07-claude-session-events.md)
- [ ] **复测 `/clear` 后记录的会话 ID 与实际记录文件是否稳定不一致并确定切换时机。** [docs/task/26-12-07-claude-session-events.md](docs/task/26-12-07-claude-session-events.md)
- [ ] **在真实 Claude Code 会话中带缓存实测订阅缓存读权重（验证约 0.031 vs 官方 API 0.05），并更新计价系数表。** [docs/usage-pricing.md](docs/usage-pricing.md)

## 排队

### 会话、桥接与工具链

- [ ] **Antigravity 对话进行中也实时显示 SessionStart hook 注入的内容。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **超过一万字的 hook 附加上下文统一实时与历史视图的显示和指纹。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **修正进程启动后首条消息为 `!` 命令时 hook 附加上下文提示的位置不一致。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **补齐 Codex 远程 OAuth（`--device-auth`）设备码登录协议与三端弹窗。** [docs/task/26-12-07-codex-device-auth.md](docs/task/26-12-07-codex-device-auth.md)
- [ ] **Codex 权限模型按沙箱与审批分离适配（设置页原生三项 + 聊天页审批三档）。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修正 Codex 桥接控制应答错误吞没与跨会话错误通知隔离。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修正 Codex `/review`、`/compact`、图片失败处理、用量复用与模型分页。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **补齐 Codex 历史用户图片恢复。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **补齐 Codex 会话分支（`Fork`）能力位，并适配 `~/.codex/agents/` 与 `.codex/agents/` 的 TOML 格式 Subagent。** [docs/task/26-12-08-agent-adaptation-gaps.md](docs/task/26-12-08-agent-adaptation-gaps.md)
- [ ] **补齐 Codex 0.174.0 原生插件、钩子、自动压缩阈值与 Skills 启停适配。** [docs/task/26-12-08-agent-adaptation-gaps.md](docs/task/26-12-08-agent-adaptation-gaps.md)
- [ ] **建立 Antigravity `AgentTreeReader` 缓存底座，替换 `agybridge` 无缓存轮询并泛化 `conv.subagent` 后代直开。** [docs/task/26-12-08-agy-boost-agent-tree.md](docs/task/26-12-08-agy-boost-agent-tree.md)
- [ ] **新增通用 `conv.agent_tree` 订阅、去重活跃计数与中枢 `/boost` 流水线语义投影。** [docs/task/26-12-08-agy-boost-agent-tree.md](docs/task/26-12-08-agy-boost-agent-tree.md)
- [ ] **收编 `agystore` 存量遍历与状态判定，并为 Claude Code 与 Codex 接入同一 `AgentTree` 读口。** [docs/task/26-12-08-agy-boost-agent-tree.md](docs/task/26-12-08-agy-boost-agent-tree.md)

### 跨端界面、侧栏与交互

- [ ] **正常渲染产物文档中嵌入的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **在聊天中显示 MCP 工具返回结果里的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **修复桌面版展开的长工具组滚动时悬浮「收起」按钮遮挡右侧状态且高度多 8 DIP 的问题。** [docs/task/26-12-07-windows-ui-polish.md](docs/task/26-12-07-windows-ui-polish.md)
- [ ] **启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **消除远程目录选择器编辑路径与切换目录的并发覆盖，并修正 Android 同步失败后不再重发。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **连接层和设置里给用户看的报错收口进文字表。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **对话进程退出时自动将名下运行中的后台任务标为已终止。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **在核心与中枢统一后台任务入口汇总口径并补齐 iOS 侧栏缺口。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **消除 Android 侧栏会话操作跨端同 ID 串扰，并将导出统一迁至中枢。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **由中枢精确推送后台扩展状态变更，消除 Android 端盲刷与延迟兜底。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **三端侧栏与后台任务文案表收敛。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **三端落地多代理执行树与 Antigravity `/boost` 流水线看板、阶段汇报流与历史复盘入口。** [docs/task/26-12-08-agy-boost-agent-tree.md](docs/task/26-12-08-agy-boost-agent-tree.md)

### 安全、配置与远端连接

- [ ] **消除 Debian 磁盘镜像维护卸载时的重连竞争窗口。** [docs/task/26-12-07-debian-image-lock.md](docs/task/26-12-07-debian-image-lock.md)
- [ ] **钩子保存补齐多命令保留、重命名碰撞校验与并发保护。** [docs/task/26-12-07-hooks-save-safety.md](docs/task/26-12-07-hooks-save-safety.md)
- [ ] **三端接通 Claude Code 插件与钩子管理页，按工具下发钩子事件并适配 Claude 全局开关。** [docs/task/26-12-08-agent-adaptation-gaps.md](docs/task/26-12-08-agent-adaptation-gaps.md)
- [ ] **三端接入 Claude Code `autoMode`、额外目录、禁用跳过权限与自动整理记忆配置。** [docs/task/26-12-08-agent-adaptation-gaps.md](docs/task/26-12-08-agent-adaptation-gaps.md)
- [ ] **修复 Antigravity 与 Codex 账号行未显示邮箱的问题（补齐凭据邮箱提取与无槽位/对话内回写）。** [docs/task/26-12-08-agent-adaptation-gaps.md](docs/task/26-12-08-agent-adaptation-gaps.md)
- [ ] **清理 Windows 桌面端自动压缩设置绕过统一本机写入的冗余路径。** [docs/task/26-12-07-windows-compact-rows-cleanup.md](docs/task/26-12-07-windows-compact-rows-cleanup.md)
- [ ] **Windows 与 Android 自更新清单增加数字签名并收紧正式包下载源。** [docs/task/26-12-07-update-manifest-signing.md](docs/task/26-12-07-update-manifest-signing.md)
- [ ] **三端添加远程主机统一改为先确认指纹再认证的两步 TOFU，并退掉 Debian 多候选私钥试探旁路。** [docs/task/26-12-07-remote-host-tofu.md](docs/task/26-12-07-remote-host-tofu.md)

### CI、测试与文档

- [ ] **发版时校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份构建产物。** [docs/task/26-12-07-release-helper-consistency.md](docs/task/26-12-07-release-helper-consistency.md)
- [ ] **分批合并各处重复的测试辅助代码。** [docs/task/26-12-07-consolidate-test-helpers.md](docs/task/26-12-07-consolidate-test-helpers.md)
- [ ] **更新 `README.md` 与 `docs/screenshots/` 截图，待界面改造告一段落后补充多工具及桌面端画面。**

## 延后

- [ ] **Skills 页支持识别带版本子目录的 Antigravity 技能。** 触发条件：手头出现 `<包>/<版本>/SKILL.md` 这类目录结构的技能时再做。
- [ ] **给 iOS 补界面和状态模型测试、共用 testdata 与文字表检查。** 触发条件：iOS 版结束试验阶段、`ios-ci.yml` 进入日常流程后再做。
- [ ] **Android 端将手机自动化（`phone/`）、数字助理（`assistant/`）与 LSPosed（`xposed/`）拆出 Gradle 内部子模块。** 触发条件：核心逻辑向 Go 中枢收敛告一段落、模块边界稳定后再拆。
- [ ] **Codex 敏感提问（`isSecret`）支持三端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做。
