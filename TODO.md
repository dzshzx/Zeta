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
- [ ] **在 WSL 镜像网络下实测 MCP 服务器 OAuth 回调直接到达本机时，登录面板是否停在「粘贴网址」、服务器是否要手动重连。**（起点 `helper/conv/mcp.go`）

## 排队

### 会话、桥接与工具链

- [ ] **Antigravity 对话进行中也实时显示 SessionStart hook 注入的内容。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **超过一万字的 hook 附加上下文统一实时与历史视图的显示和指纹。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **修正进程启动后首条消息为 `!` 命令时 hook 附加上下文提示的位置不一致。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **Codex 权限模型按沙箱与审批分离适配（设置页原生三项 + 聊天页审批三档）。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修正 Codex 桥接控制应答错误吞没与跨会话错误通知隔离。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **修正 Codex `/review`、`/compact`、图片失败处理、用量复用与模型分页。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **补齐 Codex 历史用户图片恢复。** [docs/task/26-12-07-codex-fixes.md](docs/task/26-12-07-codex-fixes.md)
- [ ] **统一核心慢变执行树状态在 `/swarm` 共存与派生非 swarm 后代时的非 swarm 计数与入口口径。**（起点 `helper/sessionproto/agent_tree.go`）

### 跨端界面、侧栏与交互

- [ ] **桌面版添加账号因登录完成而结束时说明登录成功（如「已登录 X」），与手机版一致。**（起点 `windows/internal/ui/accounts/accounts.go`）
- [ ] **「登录已记下新号」从额度推送拆成独立的账号推送，中枢的额度对象不再替账号服务转发。**（起点 `helper/internal/acctrpc/quotawatch.go`）
- [ ] **开始登录还没拿到授权网址时点取消要真正取消：现在中枢不发取消，网址到了「添加账号」对话框又弹回来。**（起点 `hub/accounts/login.go`）
- [ ] **Antigravity 在用的号套餐未知时自己补问套餐名，不只靠网页登录收尾问一次（终端存档、主机上直接登录、换到从没开过会话的旧号、收尾时没问到）。**（起点 `helper/accounts/agy/agy.go`）
- [ ] **设备页工具列表的 CLI 版本与「版本 · 额度」摘要收进中枢按设备与工具缓存，两端只渲染（现为 Android、桌面各读各拼）。**（起点 `hub/harnesses.go`）
- [ ] **Android 设备页按那台设备下发的工具描述列工具（现按编进包的 `Harnesses.DISPLAY` 列，那台的 Zeta 服务较旧时会多列它不认的工具，桌面版已按设备列；改用状态里的 `devices[].harnesses`，还没有设备时调中枢 `harnesses` 路由、不带 `backend` 取中枢编进去的那份）。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`）
- [ ] **正常渲染产物文档中嵌入的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **在聊天中显示 MCP 工具返回结果里的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **收敛 Windows 桌面端侧栏色阶、固定尾槽与状态记号，消除选中/悬停混淆与行尾横跳。** [docs/task/26-12-09-windows-ui-consolidation.md](docs/task/26-12-09-windows-ui-consolidation.md)
- [ ] **桌面版消息流工作组单步扁平化、展开态整行吸顶替代浮动「收起」按钮，并去除运行状态条三类重复播报。** [docs/task/26-12-09-windows-ui-consolidation.md](docs/task/26-12-09-windows-ui-consolidation.md)
- [ ] **重构桌面版聊天底部为单底座与单一附着托盘，收口多层堆叠条带并统一箭头语义。** [docs/task/26-12-09-windows-ui-consolidation.md](docs/task/26-12-09-windows-ui-consolidation.md)
- [ ] **清债桌面端三套菜单、按钮高度覆写、低对比色板、散装标签与弹窗嵌套分组，并补齐 AST/色彩/几何防回潮门禁。** [docs/task/26-12-09-windows-ui-consolidation.md](docs/task/26-12-09-windows-ui-consolidation.md)
- [ ] **收敛 Windows 桌面端控件禁用态传入时机，避免禁用控件仍显手型光标与悬停高亮。**（起点 `windows/internal/ui/widget/`）
- [ ] **启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **消除远程目录选择器编辑路径与切换目录的并发覆盖，并修正 Android 同步失败后不再重发。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **连接层和设置里给用户看的报错统一纳入文字表。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **在核心与中枢统一后台任务入口汇总口径。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **将 `/swarm` 与执行树看板的筛选芯片、控制消息投影与节点语义色收口到中枢。**（起点 `hub/chat/swarm.go`）
- [ ] **消除 Android 侧栏会话操作跨端同 ID 串扰，并将导出统一迁至中枢。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **由中枢精确推送后台扩展状态变更，消除 Android 端盲刷与延迟兜底。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **两端侧栏与后台任务文案表收敛。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **默认配置写入统一经中枢返回最新 `EffortConfig` 投影，移除 `claudecfg.effort` 与移动端二次同步状态机。**（起点 `hub/mobile/claudecfg.go`）
- [ ] **Android 助手设置的思考强度改为只认中枢 `BuildEffortConfig` 投影，删掉投影未到时按自己的规则推算的回退（现不看 `model_efforts`，换模型时据此清掉已选档位）。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/AssistantSettings.kt` 的 `assistantAllowedEfforts`）
- [ ] **核实 Codex 子代理实际接受的思考强度档位并写进工具描述（现在工具级菜单 `effort_menu` 按全集给 6 档，含 max、ultra）。**（起点 `helper/harnessdef/info.go`）

### 安全、配置与远端连接

- [ ] **核心按单客户端拆分亮屏退后台与息屏静默推送，并收紧 Swarm 空闲轮询。** [docs/task/26-12-09-screen-off-power.md](docs/task/26-12-09-screen-off-power.md)
- [ ] **收口 `phone.reply_started` 跨会话广播与额度推送级联唤醒。** [docs/task/26-12-09-screen-off-power.md](docs/task/26-12-09-screen-off-power.md)
- [ ] **Android 息屏冻结超级岛进度并停掉 5 秒轮询，详情页改用保缓存的生命周期订阅。** [docs/task/26-12-09-screen-off-power.md](docs/task/26-12-09-screen-off-power.md)
- [ ] **修复后台对话幽灵滞留、选项覆写竞态、`retireWhenIdle` 误杀并收紧 SSH 保活。** [docs/task/26-12-09-screen-off-power.md](docs/task/26-12-09-screen-off-power.md)
- [ ] **消除 Debian 磁盘镜像维护卸载时的重连竞争窗口。**（起点 `app/src/main/assets/zeta_image_android.sh`）
- [ ] **钩子保存补齐多命令保留、重命名碰撞校验与并发保护。**（起点 `helper/claudecfg/`）
- [ ] **两端添加远程主机统一改为先确认指纹再认证的两步 TOFU，并退掉 Debian 多候选私钥试探旁路。** [docs/task/26-12-07-remote-host-tofu.md](docs/task/26-12-07-remote-host-tofu.md)

### CI、测试与文档

- [ ] **发版时校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份构建产物。**（起点 `.github/workflows/release.yml`）
- [ ] **只为定位控件或核对固定提示的测试改为调用取字函数断言，测试里的中文字面量只留给协议录音、格式拼装和文字表对照，并加检查防回退。**（起点 `windows/internal/locales/literals_test.go`）
- [ ] **更新 `README.md` 与 `docs/screenshots/` 截图，待界面改造告一段落后补充多工具及桌面端画面。**

## 延后

- [ ] **Skills 页支持识别带版本子目录的 Antigravity 技能。** 触发条件：手头出现 `<包>/<版本>/SKILL.md` 这类目录结构的技能时再做。
- [ ] **Android 端将手机自动化（`phone/`）、数字助理（`assistant/`）与 LSPosed（`xposed/`）拆出 Gradle 内部子模块。** 触发条件：核心逻辑向 Go 中枢收敛告一段落、模块边界稳定后再拆。
- [ ] **Codex 敏感提问（`isSecret`）支持两端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做。
- [ ] **Windows 端连续圆角切回 mygo 原生 D3D11 着色器路径（含 `mygo/ui/markdown` 内部元素）。** 触发条件：上游 `github.com/egoist/mygo` 为 Windows D3D11 后端补齐连续圆角 SDF 后再做。
