# 待办

只记「要做什么」，确有必要时在句末括号附 1 个起点路径或符号，不写做法与分析过程；做完在同一次合入里删掉。登记前先读当前源码核实问题仍在，并确认值得单独排期解决（能顺手改完的小事直接做，无实际收益的局部清理直接丢弃）。仅在准备开工或完成专题调研、需要多阶段拆解或跨会话接力时建在 `docs/task/`（见 `docs/task/README.md`），对应条目末尾附相对路径链接。GitHub issue 仅用于接收外部反馈，确认要做的转入本文件并附编号（修完在提交说明里写 `Closes #编号`）。

- **接下来做**：已排好先后顺序，从上往下认领，由维护者决定，不超过 10 条。
- **先核实**：需先在真实环境取样或复现再定改法的项。
- **排队**：确认要做、暂未排上的项（新加前先搜一遍，避免重复）。
- **延后**：等前提条件成立后再做的项，写明触发条件。

## 接下来做

## 先核实

### 在真实 Claude Code 上取样

- [ ] **实测取消 `!` 命令且无后续回答时的事件序列，修正对话保持忙碌的问题。**（起点 `helper/conv/events.go`）
- [ ] **重新测试 `/clear` 后记录的会话 ID 与实际记录文件是否稳定不一致并确定切换时机。**（起点 `helper/conv/events.go`）
- [ ] **在真实 Claude Code 会话中带缓存实测订阅缓存读权重（验证约 0.031 vs 官方 API 0.05），并更新计价系数表。** [docs/usage-pricing.md](docs/usage-pricing.md)

## 排队

### 会话、桥接与工具链

- [ ] **托管进程停止时按父子、会话与进程组关系找后代，环境标记只作补充：只读一遍 `environ` 会漏掉正在 exec 或被清空环境的后代。**（起点 `helper/host/proc.go` 的 `signalMarked`）
- [ ] **Antigravity 对话进行中也实时显示 SessionStart hook 注入的内容。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **超过一万字的 hook 附加上下文统一实时与历史视图的显示和指纹。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **修正进程启动后首条消息为 `!` 命令时 hook 附加上下文提示的位置不一致。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **补齐 Codex 远程 OAuth（`--device-auth`）设备码登录协议与三端弹窗。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **Codex 权限模型按沙箱与审批分离适配（设置页原生三项 + 聊天页审批三档）。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修正 Codex 桥接控制应答错误吞没与跨会话错误通知隔离。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修正 Codex `/review`、`/compact`、图片失败处理、用量复用与模型分页。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **补齐 Codex 历史用户图片恢复。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)

### 跨端界面、侧栏与交互

- [ ] **工具没声明思考强度档位时的回退菜单改由中枢按工具与模型算好下发，删掉三端各自的回退清单与对缺档位的再兜底（现为 Android、iOS、桌面各写一份，规则各自实现）。**（起点 `hub/chat/models.go` 的 `FallbackEffortLevels`）
- [ ] **设备页工具列表的 CLI 版本与「版本 · 额度」摘要收进中枢按设备与工具缓存，三端只渲染（现为 Android、桌面各读各拼，iOS 只显示额度）。**（起点 `hub/harnesses.go`）
- [ ] **Android 设备页按那台设备下发的工具描述列工具（现按编进包的 `Harnesses.DISPLAY` 列，那台的 Zeta 服务较旧时会多列它不认的工具，桌面版和 iOS 已按设备列）。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`）
- [ ] **iOS 设备页补「这台设备」一组，把闲置超时从各工具的配置页挪过来（同手机版、桌面版）。**（起点 `ios/Zeta/Views/Settings/DeviceSettingsView.swift`）
- [ ] **正常渲染产物文档中嵌入的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **在聊天中显示 MCP 工具返回结果里的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **修复桌面版展开的长工具组滚动时悬浮「收起」按钮遮挡右侧状态且高度多 8 DIP 的问题。**（起点 `windows/internal/ui/chatview/work.go`）
- [ ] **收敛 Windows 桌面端控件禁用态传入时机，避免禁用控件仍显手型光标与悬停高亮。**（起点 `windows/internal/ui/widget/`）
- [ ] **启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **消除远程目录选择器编辑路径与切换目录的并发覆盖，并修正 Android 同步失败后不再重发。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **连接层和设置里给用户看的报错统一纳入文字表。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **在核心与中枢统一后台任务入口汇总口径并补齐 iOS 侧栏缺口。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **消除 Android 侧栏会话操作跨端同 ID 串扰，并将导出统一迁至中枢。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **由中枢精确推送后台扩展状态变更，消除 Android 端盲刷与延迟兜底。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **三端侧栏与后台任务文案表收敛。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **默认配置写入统一经中枢返回最新 `EffortConfig` 投影，移除 `claudecfg.effort` 与移动端二次同步状态机。**（起点 `hub/mobile/claudecfg.go`）
- [ ] **工具能力描述符补齐子代理思考强度允许档位，消除三端按全集 6 档盲回退。**（起点 `helper/sessionproto/harness.go`）

### 安全、配置与远端连接

- [ ] **消除 Debian 磁盘镜像维护卸载时的重连竞争窗口。**（起点 `app/src/main/assets/zeta_image_android.sh`）
- [ ] **钩子保存补齐多命令保留、重命名碰撞校验与并发保护。**（起点 `helper/claudecfg/`）
- [ ] **Windows 与 Android 自更新清单增加数字签名并收紧正式包下载源。** [docs/task/26-12-07-update-manifest-signing.md](docs/task/26-12-07-update-manifest-signing.md)
- [ ] **三端添加远程主机统一改为先确认指纹再认证的两步 TOFU，并退掉 Debian 多候选私钥试探旁路。** [docs/task/26-12-07-remote-host-tofu.md](docs/task/26-12-07-remote-host-tofu.md)

### CI、测试与文档

- [ ] **发版时校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份构建产物。**（起点 `.github/workflows/release.yml`）
- [ ] **更新 `README.md` 与 `docs/screenshots/` 截图，待界面改造告一段落后补充多工具及桌面端画面。**

## 延后

- [ ] **Skills 页支持识别带版本子目录的 Antigravity 技能。** 触发条件：手头出现 `<包>/<版本>/SKILL.md` 这类目录结构的技能时再做。
- [ ] **给 iOS 补界面和状态模型测试、共用 testdata 与文字表检查。** 触发条件：iOS 版结束试验阶段、`ios-ci.yml` 进入日常流程后再做。
- [ ] **Android 端将手机自动化（`phone/`）、数字助理（`assistant/`）与 LSPosed（`xposed/`）拆出 Gradle 内部子模块。** 触发条件：核心逻辑向 Go 中枢收敛告一段落、模块边界稳定后再拆。
- [ ] **Codex 敏感提问（`isSecret`）支持三端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做。
- [ ] **Windows 端连续圆角切回 mygo 原生 D3D11 着色器路径（含 `mygo/ui/markdown` 内部元素）。** 触发条件：上游 `github.com/egoist/mygo` 为 Windows D3D11 后端补齐连续圆角 SDF 后再做。
