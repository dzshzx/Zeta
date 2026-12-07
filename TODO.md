# 待办

只记「要做什么」，不写具体做法，做完在同一次合入里删掉（能顺手做完的小事直接做，不进看板）。详细方案与进度按需建在 `docs/task/`（见 `docs/task/README.md`），对应条目末尾附相对路径链接。GitHub issue 仅用于接收外部反馈，确认要做的转入本文件并附编号（修完在提交说明里写 `Closes #编号`）。

- **接下来做**：已排好先后顺序，从上往下认领，由维护者决定，不超过 10 条。
- **先核实**：需先在真实环境取样或复现再定改法的项。
- **排队**：确认要做、暂未排上的项（新加前先搜一遍，避免重复）。
- **延后**：等前提条件成立后再做的项，写明触发条件。

## 接下来做

## 先核实

### 在真实 agy 上取样

- [ ] **核实并统一同一次 `call_mcp_tool` 调用实时与历史的工具名。** [docs/task/26-12-07-tool-steps-mcp-and-payload.md](docs/task/26-12-07-tool-steps-mcp-and-payload.md)
- [ ] **核实经 `call_mcp_tool` 调用手机工具时 `Arguments` 的实际类型并在必要时提前解析。** [docs/task/26-12-07-tool-steps-mcp-and-payload.md](docs/task/26-12-07-tool-steps-mcp-and-payload.md)
- [ ] **核实 Antigravity 协同工具完成通知先于记录落盘的现象并补上延迟补读。** [docs/task/26-12-07-agy-subagent-and-swarm-sync.md](docs/task/26-12-07-agy-subagent-and-swarm-sync.md)
- [ ] **核实子代理报错或答完后被重新唤醒时的唤醒事件并恢复后台任务跟踪。** [docs/task/26-12-07-agy-subagent-and-swarm-sync.md](docs/task/26-12-07-agy-subagent-and-swarm-sync.md)
- [ ] **核实同一步骤多次终止子代理的记录样本并改为按调用 ID 配对。** [docs/task/26-12-07-agy-subagent-and-swarm-sync.md](docs/task/26-12-07-agy-subagent-and-swarm-sync.md)
- [ ] **核实协同工作板成员停止状态在父会话与摘要库的写入并合并公共停止判定。** [docs/task/26-12-07-agy-subagent-and-swarm-sync.md](docs/task/26-12-07-agy-subagent-and-swarm-sync.md)
- [ ] **取样 `conversation://` 回答链接并支持三端点击直接打开对应会话。** [docs/task/26-12-07-conversation-links.md](docs/task/26-12-07-conversation-links.md)

### 在真实 Claude Code 上取样

- [ ] **实测取消 `!` 命令且无后续回答时的事件序列，修正对话保持忙碌的问题。** [docs/task/26-12-07-hook-context-and-claude-events.md](docs/task/26-12-07-hook-context-and-claude-events.md)
- [ ] **复测 `/clear` 后记录的会话 ID 与实际记录文件是否稳定不一致并确定切换时机。** [docs/task/26-12-07-hook-context-and-claude-events.md](docs/task/26-12-07-hook-context-and-claude-events.md)

### 在设备上看

- [ ] **复查桌面版深色模式预览图与实机大块圆角背景的 1 像素竖向暗缝。** [docs/task/26-12-07-windows-ui-polish.md](docs/task/26-12-07-windows-ui-polish.md)
- [ ] **真机核实产物页裁切铺满的长条形缩略图清晰度并优化取图尺寸。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **真机排查 `vd text` 在手机后台虚拟屏上丢失开头字符的原因并修复。** [docs/task/26-12-07-android-vdisplay-and-emu.md](docs/task/26-12-07-android-vdisplay-and-emu.md)
- [ ] **真机核实手机控制悬浮胶囊展开收起动画是否改为全应用统一时长。** [docs/task/26-12-07-status-capsule-animation.md](docs/task/26-12-07-status-capsule-animation.md)

### 其他

- [ ] **排查模拟器重启后 SukiSU root 授权名单被清空的原因，并在 `tools/emu start` 增加授权预检。** [docs/task/26-12-07-android-vdisplay-and-emu.md](docs/task/26-12-07-android-vdisplay-and-emu.md)
- [ ] **经维护者同意后实测切换 Antigravity 账号时 `agy` 是否残留旧账号缓存并按需清理。** [docs/task/26-12-07-accounts-login-and-switch.md](docs/task/26-12-07-accounts-login-and-switch.md)
- [ ] **排查完整验收 `local-chat` 偶发后台虚拟屏辅助进程 10 秒超时并隔离测试回退。** [docs/task/26-12-07-android-vdisplay-and-emu.md](docs/task/26-12-07-android-vdisplay-and-emu.md)
- [ ] **评估 `ci.yml` 中安装上游 `claude` 的每日契约测试迁至 GitHub 托管 runner 的可行性与耗时。** [docs/task/26-12-07-ci-and-release-workflows.md](docs/task/26-12-07-ci-and-release-workflows.md)
- [ ] **在设备上确认读取配置失败后的表现，并统一收口自动重试或恢复机制。** [docs/task/26-12-07-config-and-hooks-safety.md](docs/task/26-12-07-config-and-hooks-safety.md)

## 排队

- [ ] **正常渲染产物文档中嵌入的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **在聊天中显示 MCP 工具返回结果里的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **Antigravity 对话进行中也实时显示 SessionStart hook 注入的内容。** [docs/task/26-12-07-hook-context-and-claude-events.md](docs/task/26-12-07-hook-context-and-claude-events.md)
- [ ] **超过一万字的 hook 附加上下文统一实时与历史视图的显示和指纹。** [docs/task/26-12-07-hook-context-and-claude-events.md](docs/task/26-12-07-hook-context-and-claude-events.md)
- [ ] **修正进程启动后首条消息为 `!` 命令时 hook 附加上下文提示的位置不一致。** [docs/task/26-12-07-hook-context-and-claude-events.md](docs/task/26-12-07-hook-context-and-claude-events.md)
- [ ] **插件和工作区配置的 MCP 服务器纳入工具名切分清单。** [docs/task/26-12-07-tool-steps-mcp-and-payload.md](docs/task/26-12-07-tool-steps-mcp-and-payload.md)
- [ ] **精简工具步骤的推送数据量并改为单步推送与按需拉取详情。** [docs/task/26-12-07-tool-steps-mcp-and-payload.md](docs/task/26-12-07-tool-steps-mcp-and-payload.md)
- [ ] **进 Debian 的入口改为持有磁盘镜像锁，消除维护卸载时的竞争窗口。** [docs/task/26-12-07-debian-image-lock.md](docs/task/26-12-07-debian-image-lock.md)
- [ ] **修复桌面版展开的长工具组滚动时悬浮「收起」按钮遮挡右侧状态且高度多 8 DIP 的问题。** [docs/task/26-12-07-windows-ui-polish.md](docs/task/26-12-07-windows-ui-polish.md)
- [ ] **发版时校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份构建产物。** [docs/task/26-12-07-ci-and-release-workflows.md](docs/task/26-12-07-ci-and-release-workflows.md)
- [ ] **分批合并各处重复的测试辅助代码。** [docs/task/26-12-07-consolidate-test-helpers.md](docs/task/26-12-07-consolidate-test-helpers.md)
- [ ] **启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **目录选择器 `dirpicker.set` 与 `dirpicker.go` 增加顺序隔离，并修正 Android 同步失败后不再重发。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **钩子保存补齐多命令保留、重命名碰撞校验与并发保护。** [docs/task/26-12-07-config-and-hooks-safety.md](docs/task/26-12-07-config-and-hooks-safety.md)
- [ ] **移除 Windows 桌面端 `compactRows` 绕过 `cfg.SetLocal` 的 UI 线程写本机路径。** [docs/task/26-12-07-config-and-hooks-safety.md](docs/task/26-12-07-config-and-hooks-safety.md)
- [ ] **连接层和设置里给用户看的报错收口进文字表。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **Windows 与 Android 自更新清单增加数字签名并收紧正式包下载源。** [docs/task/26-12-07-update-manifest-signing.md](docs/task/26-12-07-update-manifest-signing.md)
- [ ] **三端添加远程主机统一改为先确认指纹再认证的两步 TOFU，并退掉 Debian 多候选私钥试探旁路。** [docs/task/26-12-07-remote-host-tofu.md](docs/task/26-12-07-remote-host-tofu.md)
- [ ] **对话进程退出时自动将名下运行中的后台任务标为已终止。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **后台任务入口汇总收口到 `helper`/`hub/mobile` 并补齐 iOS 侧栏缺口。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **Android 侧栏会话操作全面切复合键 `pinKey` 并迁移导出至中枢 RPC。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **中枢 `StateDelta` 暴露 `watched` 扩展状态版本号，取代 Android 端字段嗅探与延迟轮询。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **三端侧栏与后台任务文案表收敛。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **补齐 Codex 远程 OAuth（`--device-auth`）设备码登录协议与三端弹窗。** [docs/task/26-12-07-accounts-login-and-switch.md](docs/task/26-12-07-accounts-login-and-switch.md)
- [ ] **Codex 权限模型按沙箱与审批分离适配（设置页原生三项 + 聊天页审批三档）。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修正 Codex 桥接控制应答错误吞没与跨会话错误通知隔离。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修正 Codex `/review`、`/compact`、图片失败处理、用量复用与模型分页。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **补齐 Codex 历史用户图片恢复。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修复用量与账号底座缺陷（`slotstore` 稳定账号 ID、`reports.go` 估算与精度、`reading` 精确读数与多池、Codex 多桶与实时推送）。** [docs/task/26-12-07-internalize-usage-and-switch.md](docs/task/26-12-07-internalize-usage-and-switch.md)
- [ ] **将 `agent-usage` 与 `claude-switch` 收口进 `zeta-helper` 子命令并统一三家工具命令行切号。** [docs/task/26-12-07-internalize-usage-and-switch.md](docs/task/26-12-07-internalize-usage-and-switch.md)
- [ ] **接入 Codex 与 Antigravity 多工具用量统计、单套订阅等值美元计价及 `syncVersion` 升级。** [docs/task/26-12-07-internalize-usage-and-switch.md](docs/task/26-12-07-internalize-usage-and-switch.md)
- [ ] **切换外部调用方至 `zeta-helper` 并清理独立 `cmd/` 分发入口与文档。** [docs/task/26-12-07-internalize-usage-and-switch.md](docs/task/26-12-07-internalize-usage-and-switch.md)
- [ ] **更新 `README.md` 截图，补充多工具及桌面端画面。**

## 延后

- [ ] **Skills 页支持识别带版本子目录的 Antigravity 技能。** 触发条件：手头出现 `<包>/<版本>/SKILL.md` 这类目录结构的技能时再做。
- [ ] **给 iOS 补界面和状态模型测试、共用 testdata 与文字表检查。** 触发条件：iOS 版结束试验阶段、`ios-ci.yml` 进入日常流程后再做。
- [ ] **Android 端将手机自动化（`phone/`）、数字助理（`assistant/`）与 LSPosed（`xposed/`）拆出 Gradle 内部子模块。** 触发条件：核心逻辑向 Go 中枢收敛告一段落、模块边界稳定后再拆。
- [ ] **Codex 敏感提问（`isSecret`）支持三端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做。
