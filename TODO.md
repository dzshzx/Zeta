# 待办

只记「要做什么」+ 句末括号 1 个起点，禁写做法与现状展开；做完同次合入删掉。`docs/task/` 仅开工或专题调研按需建（活跃 ≤ 4，见 [docs/task/README.md](docs/task/README.md)），1 文档占本文件 1 条。外部 GitHub issue 确认后转入并附 `#编号`（修完提交写 `Closes #编号`）。

- **接下来做**（维护者排期，≤ 5）｜**先核实**（须实测复现）｜**排队**（已确认、先去重）｜**延后**（须写触发条件）

## 接下来做

- [ ] **在单层只读跨工具委派跑稳后，引入 Go 核心托管 Git worktree 的受控可写并行委派（里程碑 3）。** [docs/task/26-12-13-agent-coordination.md](docs/task/26-12-13-agent-coordination.md)

## 先核实

### Android 平台行为

- [ ] **在 Android 15 核实个人热点的开关和状态查询能否使用系统共享网络接口。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/phone/tools/HotspotHelper.kt`）
- [ ] **查清数字助理答完后按返回键偶尔不收起浮窗（`AssistantTest` 在模拟器上偶发失败）。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/assistant/AssistantActivity.kt`）
- [ ] **实测核实主线程 Handler 串行注册默认网络回调在真机与 Robolectric 下的兼容性，消除注册后二次读取网络状态的覆写窗口。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/HubHost.kt` 的 `watchNetwork`）
- [ ] **实测数字助理回答区改经 `whileStarted` 订阅流式回复并按条目缓存预备视图后，浮窗在生命周期边界下的收尾贴底与高度表现。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/assistant/AssistantAnswers.kt` 的 `ReplyArea`）

### 语音识别

- [ ] **用真实的百炼账号和转写接口实测云端语音识别（回环测试只覆盖协议）。**（起点 `hub/speech/dashscope.go`）

### 在真实 Antigravity 上取样

- [ ] **实测以工具结果收尾的一轮，实时结果的分叉锚点与重开历史算出的锚点是否一致，不一致时统一取法。**（起点 `helper/agystore/transcript.go` 的 `bumpForkAnchor`）
- [ ] **实测 Antigravity 里 Claude 模型的默认自动压缩窗口是不是 512000。**（起点 `helper/agybridge/compactwindow.go`）

### 设备连接

- [ ] **实测 CLI 更新途中断开连接会不会留下装到一半的工具，据此决定断线时是否仍中止更新。**（起点 `helper/internal/sysops/cli.go`）

## 排队

### 会话、桥接与工具链

- [ ] **确认是否重新开放 Antigravity 的上下文自动压缩阈值设置。**（起点 `helper/agybridge/compactwindow.go`）
- [ ] **补齐 Antigravity 对话进行中实时显示 SessionStart hook 注入内容，并与重开历史一致去重。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **将各工具只读委派启动档与禁用工具清单收口进 `harnessdef.Harness`，并把 `zeta-peers` 工具名常量统一到 `helper/sessionproto`。**（起点 `helper/conv/delegation.go` 的 `prepareReadOnlyProfile`）
- [ ] **合并 `peerhub` 与 `harnesscfg/agyparse` 重复的 `.git` 工作区与 `HEAD` 探测实现为共用内部包。**（起点 `helper/internal/peerhub/scope.go` 的 `findGitDir`）
- [ ] **将 `codexbridge` 与 `agybridge` 重复的禁用工具及 MCP 表单匹配逻辑收口至 `helper/bridgekit`。**（起点 `helper/codexbridge/prompts.go` 的 `isElicitationDenied`）
- [ ] **将 `helper/internal/fsutil` 中的网络回环、子进程清理、环境变量工具及 `helper/internal/phonemcp` 中的纯设备标识校验拆入各自无副作用内部包。**（起点 `helper/internal/fsutil/net.go`）
- [ ] **将 `client/sshlink` 旧测试中剩余的无钉扎 `Links.ProbeWithKey` 调用迁移至 `ProbePinnedKey`，并下线 `ProbeWithKey` 及空主机公钥放行分支。**（起点 `client/sshlink/links.go`）
- [ ] **在 `helper/bridgeproto` 收口权限响应单一裁决入口与无歧义答案选项匹配原语。**（起点 `helper/bridgeproto/frames.go` 的 `PermissionResponseBody`）
- [ ] **为按需唤醒协议的 `WAKE`/`ACK`/`ERR` 帧补齐请求关联标识，防止极端超时后迟到确认串帧。**（起点 `helper/internal/phonewake/proto.go`）
- [ ] **将 `helper/conv` 打开会话时的引擎解析与配置读取移出全局互斥锁临界区。**（起点 `helper/conv/manager.go` 的 `open`）
- [ ] **将 `helper/bridgekit` 子进程 `Pdeathsig` 属性按平台文件拆分并核对其线程绑定语义。**（起点 `helper/bridgekit/rpc.go` 的 `StartClient`）
- [ ] **将中枢 `phone.register` 退避重试状态机收敛为随连接生命周期启停的单一重试循环。**（起点 `hub/chat.go` 的 `syncPhoneProvider`）
- [ ] **远端安装 `zeta-helper` 在构建号未升级时一并检查并补齐缺失的附属软链。**（起点 `client/hostlink/program.go` 的 `installScript`）

### 跨端界面、侧栏与交互

- [ ] **Antigravity 在用账号套餐未知时自动补问套餐名，覆盖非网页登录路径。**（起点 `helper/accounts/agy/agy.go`）
- [ ] **设备页工具列表的 CLI 版本与「版本 · 额度」摘要收进中枢按设备与工具缓存，两端只渲染。**（起点 `hub/harnesses.go`）
- [ ] **Android 设备页改按远端设备下发的工具描述列工具，与桌面版一致。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`）
- [ ] **启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/schedule/UnattendedRun.kt`）
- [ ] **连接层和设置里给用户看的报错统一纳入文字表。**（起点 `hub/locales/literals_test.go`）
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。**（起点 `helper/conv/`）
- [ ] **统一跨对话侧栏后台任务总入口与 `SessionTitle`、Android 侧栏切 `pinKey` 及导出迁中枢，并收敛两端侧栏与后台任务文案表。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **将 Android 端重复实现的本地文件链接解析、嵌入标记、轮播拆页、CSV 解析、压缩包目录树、扩展名 MIME 映射与 HTML 片段外壳收口至 Go 核心 `hub/mobile` 统一提供。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/FileUrlPath.kt`）
- [ ] **将 Windows 端嵌入与音视频卡片从源文本改写合成代码块迁移为 `mygo/ui/markdown` 原生块渲染，避免选中复制泄露内部围栏标记。**（起点 `windows/internal/ui/chatview/richblocks.go`）
- [ ] **将主对话审批与委派代理审批的展示投影统一收口至中枢单轨字段，消除双端 `EffectivePrompts` 分支。**（起点 `hub/chat/state.go` 的 `EffectivePrompts`）
- [ ] **将 `DocumentBuilder`、`MarkdownBlocks`、`ParserSession` 中的重型块语言判定收口至 `MarkdownFences`。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/markdown/MarkdownFences.kt`）
- [ ] **在 `FollowBottom` 内建显式收尾贴底信号取代数字助理 260ms 定时窗口，并将 `CompactionSheet` 双模滚动收敛为单层虚拟化列表。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/FollowBottom.kt`）
- [ ] **在 `hub/androidbridge` 与 `hub/mobile` 补齐在途异步请求的取消路由与 `Context` 透传。**（起点 `hub/androidbridge/bridge.go` 的 `handleCall`）
- [ ] **将设备探测成功后的主机元数据合并与匹配私钥持久化收口至中枢供双端共用。**（起点 `hub/mobile/devices.go` 的 `refreshHostMetadata`）
- [ ] **将 `ZetaHubClient` 子进程终态迁移与多层异步请求取消收敛为单一终态入口与单层请求句柄。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/hub/ZetaHubClient.kt`）
- [ ] **将 `WatchedSetRefresher` 的状态变更与写通道入队纳入同一串行锁序，消除跨线程退订交错窗口。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/hub/HubConversationOps.kt` 的 `watchSetItem`）

### CI、测试与文档

- [ ] **只为定位控件或核对固定提示的测试改为调用取字函数断言，测试里的中文字面量只留给协议录音、格式拼装和文字表对照，并加检查防回退。**（起点 `windows/internal/locales/literals_test.go`）
- [ ] **更新 `README.md` 与 `docs/screenshots/` 截图，待界面改造告一段落后补充多工具及桌面端画面。**

## 延后

- [ ] **定位对话结束后“正在思考”胶囊偶尔残留的原始原因。** 触发条件：`LocalChatTest` 或真机上再次出现残留，届时先看运行日志分清是窗口没收走还是焦点没清（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/overlay/OverlayHost.kt`）。
- [ ] **Skills 页支持识别带版本子目录的 Antigravity 技能。** 触发条件：手头出现 `<包>/<版本>/SKILL.md` 这类目录结构的技能时再做。
- [ ] **Android 端将手机自动化（`phone/`）、数字助理（`assistant/`）与 LSPosed（`xposed/`）拆出 Gradle 内部子模块。** 触发条件：先解除 `phone/`、`assistant/`、`xposed/` 对 `ui/` 的反向依赖并稳定与 `core/` 的接口边界后再拆。
- [ ] **Codex 敏感提问（`isSecret`）支持两端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做。
- [ ] **Windows 端连续圆角切回 mygo 原生 D3D11 着色器路径（含 `mygo/ui/markdown` 内部元素）。** 触发条件：上游 `github.com/egoist/mygo` 为 Windows D3D11 后端补齐连续圆角 SDF 后再做。
- [ ] **桌面端 Markdown 行内代码补齐真实排版水平留白、禁用字距透传、对称垂直包络，并将行内留白纳入点击与无障碍热区。** 触发条件：上游 `github.com/egoist/mygo` 的 `ui/markdown` 与 `ui/inline` 支持后再跟进升级。
