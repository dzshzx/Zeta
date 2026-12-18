# 待办

只记「要做什么」+ 句末括号 1 个起点，禁写做法与现状展开；做完同次合入删掉。`docs/task/` 仅开工或专题调研按需建（活跃 ≤ 4，见 [docs/task/README.md](docs/task/README.md)），1 文档占本文件 1 条。外部 GitHub issue 确认后转入并附 `#编号`（修完提交写 `Closes #编号`）。

- **接下来做**（维护者排期，≤ 5）｜**先核实**（须实测复现）｜**排队**（已确认、先去重）｜**延后**（须写触发条件）

## 接下来做

- [ ] **加固 `zeta-peers` 投递台账与 `waiting` 守卫完成三家主会话互通验证，并落地单层只读跨工具子代理委派与六向验收。** [docs/task/26-12-13-agent-coordination.md](docs/task/26-12-13-agent-coordination.md)

## 先核实

### Android 平台行为

- [ ] **在 Android 15 核实个人热点的开关和状态查询能否使用系统共享网络接口。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/phone/tools/HotspotHelper.kt`）
- [ ] **查清数字助理答完后按返回键偶尔不收起浮窗（`AssistantTest` 在模拟器上偶发失败）。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/assistant/AssistantActivity.kt`）

### 语音识别

- [ ] **用真实的百炼账号和转写接口实测云端语音识别（回环测试只覆盖协议）。**（起点 `hub/speech/dashscope.go`）

### 在真实 Claude Code 上取样

- [ ] **实测取消 `!` 命令且无后续回答时的事件序列，修正对话保持忙碌的问题。**（起点 `helper/conv/events.go`）
- [ ] **重新测试 `/clear` 后记录的会话 ID 与实际记录文件是否稳定不一致并确定切换时机。**（起点 `helper/conv/events.go`）
- [ ] **在真实 Claude Code 会话中带缓存实测订阅缓存读权重（验证约 0.031 vs 官方 API 0.05），并更新计价系数表。** [docs/usage-pricing.md](docs/usage-pricing.md)
- [ ] **在 WSL 镜像网络下实测 MCP 服务器 OAuth 回调直接到达本机时，登录面板是否停在「粘贴网址」、服务器是否要手动重连。**（起点 `helper/conv/mcp.go`）

### 在真实 Antigravity 上取样

- [ ] **实测以工具结果收尾的一轮，实时结果的分叉锚点与重开历史算出的锚点是否一致，不一致时统一取法。**（起点 `helper/agystore/transcript.go` 的 `bumpForkAnchor`）
- [ ] **确认是否重新开放 Antigravity 的上下文自动压缩阈值设置（已实测 1.5.32 与 1.6.0 的 `agy acp` 都按 `AGY_CLI_AUTO_COMPACT_OVERRIDE` 生效）。**（起点 `helper/agybridge/compactwindow.go`）
- [ ] **实测 Antigravity 里 Claude 模型的默认自动压缩窗口是不是 512000（agy 下发的配置里写的是 256000 与 840000 两档），不是时按模型区分。**（起点 `helper/agybridge/compactwindow.go`）

### 设备连接

- [ ] **实测 CLI 更新途中断开连接会不会留下装到一半的工具，据此决定断线时是否仍中止更新。**（起点 `helper/internal/sysops/cli.go`）

## 排队

### 会话、桥接与工具链

- [ ] **换 Antigravity 账号后重启共享 server 改到释放账号锁之后再做：现在在 `OnAuthChanged` 里同步执行，空闲时约 4 秒、最长 30 秒，期间改模型等账号操作都被挡住。**（起点 `helper/accounts/agy/server.go` 的 `restartSharedServer`、`helper/accounts/slotstore/store.go` 调 `OnAuthChanged` 处）
- [ ] **实测 Codex 托管 daemon 正持有会话时从 Zeta 恢复会怎样，必要时与 agy 共享 server 一样作为不能单独结束的占用者（`Holder.Shared`），不再只走 writers 旁路。**（起点 `helper/occupancy/scan.go` 的 `collectCodexWriters`）
- [ ] **统一 Antigravity 与 Claude Code 在实时与历史中的 hook 附加上下文显示、指纹去重与 `!` 首条提示位置。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **为工作流页在中枢拆分独立的扩展订阅目标，避免执行树看板与工作流页互拖 `watched_rev` 刷新。**（起点 `hub/chat/watch.go`）
- [ ] **在 `codexstore` 内维护内存级父子路径索引以省去删会话时的磁盘回溯，并让 `Env.ForgetSession` 同步清理 Agy 与 Claude 缓存。**（起点 `helper/internal/harness/env.go`）
- [ ] **为 `codexstore` 已缓存的 `.jsonl.zst` 子线程读取补充直返解析结果路径，避免命中缓存时仍做全文拷贝与二次校验。**（起点 `helper/codexstore/subagent.go`）
- [ ] **`codexbridge` 在开轮时透出原生 `turn_id` 生命周期事件，由 `conv` 直接绑定用户消息轮次标识并移除经 `usage.Tracker` 反向回传。**（起点 `helper/codexbridge/stream.go`）

### 跨端界面、侧栏与交互

- [ ] **缩短 Android 长篇 PDF 首屏等待时间，确保混合纸张尺寸的文档滚动时不跳页。**（起点 `PdfPreviewPage.kt` 的 `openPdfSession`）
- [ ] **「登录已记下新号」从额度推送拆成独立的账号推送，中枢的额度对象不再替账号服务转发。**（起点 `helper/internal/acctrpc/quotawatch.go`）
- [ ] **Antigravity 在用账号套餐未知时自动补问套餐名，覆盖非网页登录路径。**（起点 `helper/accounts/agy/agy.go`）
- [ ] **设备页工具列表的 CLI 版本与「版本 · 额度」摘要收进中枢按设备与工具缓存，两端只渲染。**（起点 `hub/harnesses.go`）
- [ ] **Android 设备页改按远端设备下发的工具描述列工具，与桌面版一致。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`）
- [ ] **在聊天中显示 MCP 工具返回结果里的图片（开工前按 agy 1.5.32+ 复核）。**（起点 `helper/agystore/transcript.go`）
- [ ] **启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/schedule/UnattendedRun.kt`）
- [ ] **连接层和设置里给用户看的报错统一纳入文字表。**（起点 `hub/locales/literals_test.go`）
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。**（起点 `helper/conv/`）
- [ ] **统一跨对话侧栏后台任务总入口与 `SessionTitle`、Android 侧栏切 `pinKey` 及导出迁中枢，并收敛两端侧栏与后台任务文案表。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **默认配置写入统一经中枢返回最新 `EffortConfig` 投影，移除 `claudecfg.effort` 与移动端二次同步状态机。**（起点 `hub/mobile/claudecfg.go`）
- [ ] **Android 助手设置的思考强度改为只认中枢 `BuildEffortConfig` 投影，移除本地回退推算。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/AssistantSettings.kt` 的 `assistantAllowedEfforts`）
- [ ] **将思考步骤折叠摘要（单行预览与多行节选）的 Markdown 清洗与截断统一收进核心/中枢管线，删除 Android 端重复解析。**（起点 `helper/sessionproto/preview.go`）
- [ ] **将执行树节点活跃态（`Ongoing`）及失活分支展示态收敛进中枢投影，移除双端界面层残留的原始状态码解析与色码降级逻辑。**（起点 `hub/chat/agent_tree.go`）
- [ ] **将 Android 端重复实现的本地文件链接解析、嵌入标记、轮播拆页、CSV 解析、压缩包目录树、扩展名 MIME 映射与 HTML 片段外壳收口至 Go 核心 `hub/mobile` 统一提供。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/FileUrlPath.kt`）
- [ ] **将 Windows 端嵌入与音视频卡片从源文本改写合成代码块迁移为 `mygo/ui/markdown` 原生块渲染，避免选中复制泄露内部围栏标记。**（起点 `windows/internal/ui/chatview/richblocks.go`）
- [ ] **为 Android `ImageStore` 补充本地文件直读路径并优化 `HtmlPreviewPage` 主题切换复用现有 WebView，避免大图 Base64 内存放大与切主题重读磁盘。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/ArchivePreviewPage.kt`）
- [ ] **合并 Android 各文件预览页重复的加载、失败与重试流程。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/FilePreviewHost.kt`）
- [ ] **将 Windows 产物文档图片缓存 `docImageCache` 统一收口到 `chatview.ImageStore`。**（起点 `windows/internal/ui/chatpage/filepreview.go`）
- [ ] **将 `HubHost` 的亮息屏解锁广播与解锁提示收口到 `ScreenLock` 统一派发，消除双轨监听与监听出口重复。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/ScreenLock.kt`）

### 安全、配置与远端连接

- [ ] **钩子保存补齐多命令保留、重命名碰撞校验与并发保护。**（起点 `helper/claudecfg/`）
- [ ] **两端添加远程主机统一改为先确认指纹再认证的两步 TOFU。**（起点 `hub/mobile/devices.go`）
- [ ] **将 `slotstore` 与 `accounts/relays` 的裸 `flock` 文件锁迁移复用 `fsutil.WithFileLock`。**（起点 `helper/accounts/slotstore/store.go`）
- [ ] **将 `claudecfg` 的 Claude/Codex/Agy 配置写入统一迁至按路径 `fsutil.WithFileLock`，并将 Antigravity `settings.json` 加锁写盘收口至 `agycfg`。**（起点 `helper/claudecfg/settings.go`）

### CI、测试与文档

- [ ] **发版时校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份构建产物。**（起点 `.github/workflows/release.yml`）
- [ ] **只为定位控件或核对固定提示的测试改为调用取字函数断言，测试里的中文字面量只留给协议录音、格式拼装和文字表对照，并加检查防回退。**（起点 `windows/internal/locales/literals_test.go`）
- [ ] **更新 `README.md` 与 `docs/screenshots/` 截图，待界面改造告一段落后补充多工具及桌面端画面。**

## 延后

- [ ] **定位对话结束后“正在思考”胶囊偶尔残留的原始原因。** 触发条件：`LocalChatTest` 或真机上再次出现残留，届时先看运行日志分清是窗口没收走还是焦点没清（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/overlay/OverlayHost.kt`）。
- [ ] **Skills 页支持识别带版本子目录的 Antigravity 技能。** 触发条件：手头出现 `<包>/<版本>/SKILL.md` 这类目录结构的技能时再做。
- [ ] **Android 端将手机自动化（`phone/`）、数字助理（`assistant/`）与 LSPosed（`xposed/`）拆出 Gradle 内部子模块。** 触发条件：先解除 `phone/`、`assistant/`、`xposed/` 对 `ui/` 的反向依赖并稳定与 `core/` 的接口边界后再拆。
- [ ] **Codex 敏感提问（`isSecret`）支持两端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做。
- [ ] **Windows 端连续圆角切回 mygo 原生 D3D11 着色器路径（含 `mygo/ui/markdown` 内部元素）。** 触发条件：上游 `github.com/egoist/mygo` 为 Windows D3D11 后端补齐连续圆角 SDF 后再做。
- [ ] **桌面端 Markdown 行内代码补齐真实排版水平留白、禁用字距透传、对称垂直包络，并将行内留白纳入点击与无障碍热区。** 触发条件：上游 `github.com/egoist/mygo` 的 `ui/markdown` 与 `ui/inline` 支持后再跟进升级。
