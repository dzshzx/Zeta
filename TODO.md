# 待办

只记「要做什么」+ 句末括号 1 个起点，禁写做法与现状展开；做完同次合入删掉。`docs/task/` 仅开工或专题调研按需建（活跃 ≤ 4，见 [docs/task/README.md](docs/task/README.md)），1 文档占本文件 1 条。外部 GitHub issue 确认后转入并附 `#编号`（修完提交写 `Closes #编号`）。

- **接下来做**（维护者排期，≤ 5）｜**先核实**（须实测复现）｜**排队**（已确认、先去重）｜**延后**（须写触发条件）

## 接下来做

- [ ] **在单层只读跨工具委派跑稳后，为 Antigravity 与 Codex 引入 Go 核心托管 Git worktree 的受控可写并行委派（里程碑 3）。** [docs/task/26-12-13-agent-coordination.md](docs/task/26-12-13-agent-coordination.md)
- [ ] **为跨端思维链翻译补齐手动思考强度调节，并将展开态升级为默认段级流式分段翻译（与 FastGUI 共享 `Protocol = 11`）。** [docs/task/26-12-26-thinking-translation-streaming.md](docs/task/26-12-26-thinking-translation-streaming.md)
- [ ] **将 `hub/fastgui` 视觉小模型执行引擎下沉并接入 `zeta-phone-use` 主链路，补齐长程抗遗忘合成、可观测进度与跨端请求级取消。** [docs/task/26-12-26-fastgui-phone-use.md](docs/task/26-12-26-fastgui-phone-use.md)

## 先核实

### Android 平台行为

- [ ] **在 Android 15 真机实测个人热点的 `TetheringManager` 开关与状态查询是否可用。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/phone/tools/HotspotHelper.kt`）
- [ ] **实测主线程 `Handler` 串行注册默认网络回调在真机与 Robolectric 下的兼容性，消除注册后二次读取网络状态的覆写窗口。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/HubHost.kt` 的 `watchNetwork`）

### 在真实 Antigravity 上取样

- [ ] **实测以工具结果收尾的一轮，实时结果的分叉锚点与重开历史算出的锚点是否一致，不一致时统一取法。**（起点 `helper/agystore/transcript.go` 的 `bumpForkAnchor`）
- [ ] **实测 Antigravity 里 Claude 模型的默认自动压缩窗口是不是 512000。**（起点 `helper/agybridge/compactwindow.go`）

### 设备连接

- [ ] **实测 CLI 更新途中断开连接会不会留下装到一半的工具，据此决定断线时是否仍中止更新。**（起点 `helper/internal/sysops/cli.go` 的 `Update`）

## 排队

### 会话、桥接与工具链

- [ ] **补齐 Antigravity 对话进行中实时显示 SessionStart hook 注入内容，并与重开历史一致去重。**（起点 `helper/conv/hookcontext.go`）
- [ ] **将 `codexbridge` 与 `agybridge` 的禁用工具及 MCP 表单匹配逻辑收口至 `helper/bridgekit`，补齐 `codexbridge` 对 `mcp(<server>)` 规则与局部参数模式的正确拦截。**（起点 `helper/codexbridge/prompts.go` 的 `isElicitationDenied`）
- [ ] **将 `client/sshlink` 旧测试中剩余的无钉扎 `Links.ProbeWithKey` 调用迁移至 `ProbePinnedKey`，并下线 `ProbeWithKey` 及空主机公钥放行分支。**（起点 `client/sshlink/links.go` 的 `ProbeWithKey`）
- [ ] **在 `helper/bridgeproto` 收口双桥权限响应裁决与无歧义 fail-closed 答案匹配，消除 `agybridge` 同名冲突盲选与 `allow` 命中拒绝项误触发 `SetMode`。**（起点 `helper/bridgeproto/frames.go` 的 `PermissionResponseBody`）
- [ ] **将 `helper/conv` 打开会话时的引擎解析与配置读取移出全局互斥锁临界区。**（起点 `helper/conv/manager.go` 的 `open`）

### 跨端界面、侧栏与交互

- [ ] **设备页工具列表的 CLI 版本与「版本 · 额度」摘要收进中枢按设备与工具缓存，两端只渲染。**（起点 `hub/harnesses.go`）
- [ ] **两端启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/LaunchOptions.kt`）
- [ ] **将 `client/hostlink`、`hub/settings` 与 `client/drafts` 中面向用户的报错和摘要纳入文字表并加入扫描门禁。**（起点 `hub/locales/literals_test.go`）
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。**（起点 `helper/conv/events.go` 的 `addTurnFailure`）
- [ ] **补齐 `hub/mobile` 跨对话侧栏后台任务汇总与 `SessionTitle` 统一、Android 侧栏剩余会话操作切 `pinKey` 及导出迁中枢，并收敛两端侧栏与后台任务文案表。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **将 Windows 端独占一行的本地音视频卡片迁入 `mygo/ui/markdown` 的 `Options.Block` 原生块渲染，消除 `zeta-media` 合成围栏。**（起点 `windows/internal/ui/chatview/richblocks.go` 的 `rewriteMediaImages`）
- [ ] **将主对话审批与委派代理审批的展示投影统一收口至中枢单轨字段，消除 `hub/chat` 与桌面端漏看 `DelegatedPrompts` 的分支漂移。**（起点 `hub/chat/state.go` 的 `EffectivePrompts`）
- [ ] **在 `hub/androidbridge` 与 `hub/mobile` 补齐在途异步请求的取消路由与 `Context` 透传。**（起点 `hub/androidbridge/bridge.go` 的 `handleCall`）
- [ ] **收口 `ZetaHubClient` 剩余子进程终态迁移路径，并将冷启动与异步调用的多层 `CompletableFuture` 收敛为单层请求句柄。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/hub/ZetaHubClient.kt`）

### CI、测试与文档

- [ ] **待界面改造告一段落后重拍 `docs/screenshots/` 截图并同步 `README.md`，替换含旧字样画面并补充多工具及桌面端截图。**（起点 `tools/phone-probes/readme-shots.sh`）

## 延后

- [ ] **定位对话结束后“正在思考”胶囊偶尔残留的原始原因。** 触发条件：`LocalChatTest` 或真机上再次出现残留时排查（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/overlay/OverlayHost.kt`）。
- [ ] **Codex 敏感提问（`isSecret`）支持两端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做（起点 `helper/codexbridge/prompts.go` 的 `onRequestUserInput`）。
- [ ] **确认是否重新开放 Antigravity 的上下文自动压缩阈值设置。** 触发条件：完成 Antigravity Claude 模型默认压缩窗口实测且确有界面调节需求后再拍板（起点 `helper/agybridge/compactwindow.go`）。
- [ ] **UI 定位测试中用于匹配固定标签的中文字面量改为调用取字函数断言。** 触发条件：需要在非中文界面语言下运行 UI 回归测试，或文案批量调整导致测试大面积返工时再分批迁移（起点 `windows/internal/locales/literals_test.go`）。
- [ ] **Windows 端连续圆角切回 mygo 原生 D3D11 着色器路径（含 `mygo/ui/markdown` 内部元素）。** 触发条件：上游 `github.com/egoist/mygo` 为 Windows D3D11 后端补齐连续圆角 SDF 后再做（起点 `windows/internal/ui/widget/shape.go`）。
- [ ] **桌面端 Markdown 行内代码补齐真实排版水平留白、禁用字距透传、对称垂直包络，并将行内留白纳入点击与无障碍热区。** 触发条件：上游 `github.com/egoist/mygo` 的 `ui/markdown`、`ui/richtext` 与 `ui/textranges.go` 支持后再跟进升级（起点 `windows/internal/ui/widget/theme.go` 的 `MarkdownBaseTheme`）。
