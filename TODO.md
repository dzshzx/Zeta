# 待办

只记「要做什么」，确有必要时在句末括号附 1 个起点路径或符号，不写做法、现状展开与分析过程；做完在同一次合入里删掉。登记前先读当前源码核实问题仍在，并确认值得单独排期解决（能顺手改完的小事直接做，无实际收益的局部清理直接丢弃）。仅在准备开工或完成专题调研、需要多阶段拆解或跨会话接力时按需建在 `docs/task/`（活跃不超过 4 份，见 [docs/task/README.md](docs/task/README.md)），1 份任务文档在本文件只占 1 条主条目并附相对路径链接。GitHub issue 仅用于接收外部反馈，确认要做的转入本文件并附编号（修完在提交说明里写 `Closes #编号`）。

- **接下来做**：已排好先后顺序，从上往下认领，由维护者决定，不超过 5 条。
- **先核实**：需先在真实环境取样或复现再定改法的项。
- **排队**：确认要做、暂未排上的项（新加前先搜一遍，避免重复）。
- **延后**：等前提条件成立后再做的项，写明触发条件。

## 接下来做

- [ ] **对齐对话与产物的多格式文件交付与跨端预览（代码跳行、SVG/音视频、Mermaid/轮播、小网页卡片、CSV/压缩包/外部打开）。** [docs/task/26-12-15-multi-format-file-delivery.md](docs/task/26-12-15-multi-format-file-delivery.md)
- [ ] **加固 `zeta-peers` 投递台账与 `waiting` 守卫完成三家主会话互通验证，并落地单层只读跨工具子代理委派与六向验收。** [docs/task/26-12-13-agent-coordination.md](docs/task/26-12-13-agent-coordination.md)

## 先核实

### Android 平台行为

- [ ] **在 Android 15 核实个人热点的开关和状态查询能否使用系统共享网络接口。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/phone/tools/HotspotHelper.kt`）
- [ ] **真机核实内置浏览器退出和闲置后是否释放界面引用。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/phone/browser/AgentBrowser.kt`）

### 在真实 Claude Code 上取样

- [ ] **实测取消 `!` 命令且无后续回答时的事件序列，修正对话保持忙碌的问题。**（起点 `helper/conv/events.go`）
- [ ] **重新测试 `/clear` 后记录的会话 ID 与实际记录文件是否稳定不一致并确定切换时机。**（起点 `helper/conv/events.go`）
- [ ] **在真实 Claude Code 会话中带缓存实测订阅缓存读权重（验证约 0.031 vs 官方 API 0.05），并更新计价系数表。** [docs/usage-pricing.md](docs/usage-pricing.md)
- [ ] **在 WSL 镜像网络下实测 MCP 服务器 OAuth 回调直接到达本机时，登录面板是否停在「粘贴网址」、服务器是否要手动重连。**（起点 `helper/conv/mcp.go`）

### 在真实 Antigravity 上取样

- [ ] **实测以工具结果收尾的一轮，实时结果的分叉锚点与重开历史算出的锚点是否一致，不一致时统一取法。**（起点 `helper/agystore/transcript.go` 的 `bumpForkAnchor`）
- [ ] **实测 Antigravity 1.5.32+ 发图后保存的用户媒体是否落在 `brain/<id>/` 根目录导致出现在产物面板，必要时过滤。**（起点 `helper/agystore/artifacts.go` 的 `ArtifactReader.List`）
- [ ] **实测 Antigravity 1.5.32+ `agy acp` 是否按 `AGY_CLI_AUTO_COMPACT_OVERRIDE` 生效，并确认是否重新开放上下文自动压缩阈值设置。**（起点 `helper/agybridge/compactwindow.go`）

## 排队

### 会话、桥接与工具链

- [ ] **统一 Antigravity 与 Claude Code 在实时与历史中的 hook 附加上下文显示、指纹去重与 `!` 首条提示位置。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **将 Codex 子线程增量与 `.zst` 缓存的生命周期从包级全局收进 `harness.Env`，会话删除或测试隔离时不再残留全局缓存。**（起点 `helper/codexstore/subagent_cache.go`）
- [ ] **将 `agystore` 与 `codexstore` 共用的文件头尾内容锚点读写与校验抽至 `helper/internal/fsutil`。**（起点 `helper/codexstore/subagent_cache.go`）

### 跨端界面、侧栏与交互

- [ ] **缩短 Android 长篇 PDF 首屏等待时间，确保混合纸张尺寸的文档滚动时不跳页。**（起点 `PdfPreviewPage.kt` 的 `openPdfSession`）
- [ ] **查清对话调用手机工具、下一轮报错结束后，切到空白新对话仍偶尔显示“正在思考”胶囊的原因并修复。**（起点 `LocalChatTest.threeTurnsFollowTheScenario`）
- [ ] **桌面版添加账号因登录完成而结束时说明登录成功（如「已登录 X」），与手机版一致。**（起点 `windows/internal/ui/accounts/accounts.go`）
- [ ] **「登录已记下新号」从额度推送拆成独立的账号推送，中枢的额度对象不再替账号服务转发。**（起点 `helper/internal/acctrpc/quotawatch.go`）
- [ ] **开始登录尚未拿到授权网址时点击取消须真正中止登录，不再在网址到达后重新弹出「添加账号」对话框。**（起点 `hub/accounts/login.go`）
- [ ] **Antigravity 在用账号套餐未知时自动补问套餐名，覆盖非网页登录路径。**（起点 `helper/accounts/agy/agy.go`）
- [ ] **设备页工具列表的 CLI 版本与「版本 · 额度」摘要收进中枢按设备与工具缓存，两端只渲染。**（起点 `hub/harnesses.go`）
- [ ] **Android 设备页改按远端设备下发的工具描述列工具，与桌面版一致。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`）
- [ ] **在聊天中显示 MCP 工具返回结果里的图片（开工前按 agy 1.5.32+ 复核）。**（起点 `helper/agystore/transcript.go`）
- [ ] **收敛 Windows 桌面端控件禁用态传入时机，避免禁用控件仍显手型光标与悬停高亮。**（起点 `windows/internal/ui/widget/`）
- [ ] **启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/schedule/UnattendedRun.kt`）
- [ ] **连接层和设置里给用户看的报错统一纳入文字表。**（起点 `hub/locales/literals_test.go`）
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。**（起点 `helper/conv/`）
- [ ] **统一跨对话侧栏后台任务总入口与 `SessionTitle`、Android 侧栏切 `pinKey` 及导出迁中枢，并收敛两端侧栏与后台任务文案表。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **默认配置写入统一经中枢返回最新 `EffortConfig` 投影，移除 `claudecfg.effort` 与移动端二次同步状态机。**（起点 `hub/mobile/claudecfg.go`）
- [ ] **Android 助手设置的思考强度改为只认中枢 `BuildEffortConfig` 投影，移除本地回退推算。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/AssistantSettings.kt` 的 `assistantAllowedEfforts`）
- [ ] **将思考步骤折叠摘要（单行预览与多行节选）的 Markdown 清洗与截断统一收进核心/中枢管线，删除 Android 端重复解析。**（起点 `helper/sessionproto/preview.go`）
- [ ] **在 `Look` 下发显式实时尾日志能力标志，替代两端按 `icon == "terminal"` 且非手机工具再扫后台任务的启发式判断。**（起点 `helper/transcript/present.go` 的 `Look`）

### 安全、配置与远端连接

- [ ] **钩子保存补齐多命令保留、重命名碰撞校验与并发保护。**（起点 `helper/claudecfg/`）
- [ ] **Antigravity 的 `accounts/agy` 与 `claudecfg` 写 `settings.json` 接入共享文件锁（`WithModelLock`），避免并发写覆盖。**（起点 `helper/internal/harness/agy.go`）
- [ ] **两端添加远程主机统一改为先确认指纹再认证的两步 TOFU。**（起点 `hub/mobile/devices.go`）

### CI、测试与文档

- [ ] **发版时校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份构建产物。**（起点 `.github/workflows/release.yml`）
- [ ] **只为定位控件或核对固定提示的测试改为调用取字函数断言，测试里的中文字面量只留给协议录音、格式拼装和文字表对照，并加检查防回退。**（起点 `windows/internal/locales/literals_test.go`）
- [ ] **更新 `README.md` 与 `docs/screenshots/` 截图，待界面改造告一段落后补充多工具及桌面端画面。**

## 延后

- [ ] **Skills 页支持识别带版本子目录的 Antigravity 技能。** 触发条件：手头出现 `<包>/<版本>/SKILL.md` 这类目录结构的技能时再做。
- [ ] **Android 端将手机自动化（`phone/`）、数字助理（`assistant/`）与 LSPosed（`xposed/`）拆出 Gradle 内部子模块。** 触发条件：先解除 `phone/`、`assistant/`、`xposed/` 对 `ui/` 的反向依赖并稳定与 `core/` 的接口边界后再拆。
- [ ] **Codex 敏感提问（`isSecret`）支持两端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做。
- [ ] **Windows 端连续圆角切回 mygo 原生 D3D11 着色器路径（含 `mygo/ui/markdown` 内部元素）。** 触发条件：上游 `github.com/egoist/mygo` 为 Windows D3D11 后端补齐连续圆角 SDF 后再做。
- [ ] **桌面端 Markdown 行内代码补齐真实排版水平留白、禁用字距透传、对称垂直包络，并将行内留白纳入点击与无障碍热区。** 触发条件：上游 `github.com/egoist/mygo` 的 `ui/markdown` 与 `ui/inline` 支持后再跟进升级。
