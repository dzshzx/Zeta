# 待办

只记「要做什么」+ 句末括号 1 个起点，禁写做法与现状展开；做完同次合入删掉。`docs/task/` 仅开工或专题调研按需建（活跃 ≤ 4，见 [docs/task/README.md](docs/task/README.md)），1 文档占本文件 1 条。外部 GitHub issue 确认后转入并附 `#编号`（修完提交写 `Closes #编号`）。

- **接下来做**（维护者排期，≤ 5）｜**先核实**（须实测复现）｜**排队**（已确认、先去重）｜**延后**（须写触发条件）

## 接下来做

- [ ] **在单层只读跨工具委派跑稳后，引入 Go 核心托管 Git worktree 的受控可写并行委派（里程碑 3）。** [docs/task/26-12-13-agent-coordination.md](docs/task/26-12-13-agent-coordination.md)

## 先核实

### Android 平台行为

- [ ] **在 Android 15 核实个人热点的开关和状态查询能否使用系统共享网络接口。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/phone/tools/HotspotHelper.kt`）
- [ ] **查清数字助理答完后按返回键偶尔不收起浮窗（`AssistantTest` 在模拟器上偶发失败）。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/assistant/AssistantActivity.kt`）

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
- [ ] **统一 Codex `turn/plan/updated` 实时流与 `codexstore` 重载后的计划步骤及 `explanation` 口径。**（起点 `helper/codexbridge/stream.go` 的 `onTurnPlanUpdated`）
- [ ] **优化 `helper/bridgeproto` 总线帧编解码为单遍零多余拷贝并复用缓冲池。**（起点 `helper/bridgeproto/frames.go` 的 `MarshalFrame`）
- [ ] **为 `helper/filelock` 补齐 `TryLock` 与带取消上下文锁并迁入剩余 `syscall.Flock` 及 `fakeagy` 锁调用。**（起点 `helper/filelock/filelock.go`）
- [ ] **将 `mutateAgySettings` 锁内回退的模型目录探测移至锁外执行以缩短 `settings.lock` 持锁时间。**（起点 `helper/harnesscfg/agysettings.go` 的 `mutateAgySettings`）
- [ ] **合并 `phonewake`、`phonemcp`、`phonehub`、`phoneuse`、`peeruse`、`sysops` 与 `accounts/codex` 重复的包名与设备标识校验、有界行读、回环判断、环境变量替换与进程组清理实现。**（起点 `helper/internal/phonewake/proto.go`）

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
- [ ] **将 `DocumentBuilder`、`MarkdownBlocks`、`ParserSession` 中的重型块语言判定收口至 `MarkdownFences`，并减少 `ThinkingTailWindow` 单行重复引用前缀扫描。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/markdown/MarkdownFences.kt`）
- [ ] **在 `FollowBottom` 内建显式收尾贴底信号取代数字助理 260ms 定时窗口，并将 `CompactionSheet` 双模滚动收敛为单层虚拟化列表。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/chat/FollowBottom.kt`）
- [ ] **将 Android 历史归档定时任务与通知规则从活跃模型拆分为独立只读类型，并接通两端 `settings.archived_automations` 展示。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/notify/NotifyRules.kt`）

### 安全、配置与远端连接

- [ ] **两端添加远程主机统一改为先确认指纹再认证的两步 TOFU。**（起点 `hub/mobile/devices.go`）
- [ ] **统一宿主、中枢与 Android 三端 v1→v2 迁移对默认引擎与空白自动化列表的处理策略，并优化 Host 稳态快检与 `commands.json` 显式归档结构。**（起点 `hub/settings/legacy.go`）
- [ ] **将 `PhoneKeepAliveController` 的默认网络 WiFi 监听并入 `HubHost.watchNetwork`，并补齐 Go/Kotlin 跨端唤醒广播契约测试。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/core/PhoneKeepAliveController.kt`）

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
