# 待办

只记「要做什么」，确有必要时在句末括号附 1 个起点路径或符号，不写做法与分析过程；做完在同一次合入里删掉。登记前先读当前源码核实问题仍在，并确认值得单独排期解决（能顺手改完的小事直接做，无实际收益的局部清理直接丢弃）。仅在准备开工或完成专题调研、需要多阶段拆解或跨会话接力时建在 `docs/task/`（见 `docs/task/README.md`），对应条目末尾附相对路径链接。GitHub issue 仅用于接收外部反馈，确认要做的转入本文件并附编号（修完在提交说明里写 `Closes #编号`）。

- **接下来做**：已排好先后顺序，从上往下认领，由维护者决定，不超过 10 条。
- **先核实**：需先在真实环境取样或复现再定改法的项。
- **排队**：确认要做、暂未排上的项（新加前先搜一遍，避免重复）。
- **延后**：等前提条件成立后再做的项，写明触发条件。

## 接下来做

- [ ] **代码与文件引用（链接、反引号路径、带 `:行号` 裸路径）在流式、定稿、弹窗与产物文档中全可点击，两端支持目标行范围自动跳转标亮并补齐 Android 行号列与语法高亮。** [docs/task/26-12-15-multi-format-file-delivery.md](docs/task/26-12-15-multi-format-file-delivery.md)
- [ ] **补齐聊天本地 SVG 与产物文档内嵌图片直接渲染，并支持本地音视频在应用内直接播放。** [docs/task/26-12-15-multi-format-file-delivery.md](docs/task/26-12-15-multi-format-file-delivery.md)
- [ ] **对话与文档原生渲染 Mermaid 图表（支持缩放、保存与切源码）及 `carousel` 左右翻页轮播卡片。** [docs/task/26-12-15-multi-format-file-delivery.md](docs/task/26-12-15-multi-format-file-delivery.md)
- [ ] **识别内嵌交互小网页标记展示为预览卡片，并在沙盒网页预览默认白名单放行常用公共前端库 CDN。** [docs/task/26-12-15-multi-format-file-delivery.md](docs/task/26-12-15-multi-format-file-delivery.md)
- [ ] **支持 CSV/TSV 固定表头表格预览、`.zip`/`.tar.gz` 目录树直接浏览，以及 Office 等二进制文件一键用外部默认应用打开。** [docs/task/26-12-15-multi-format-file-delivery.md](docs/task/26-12-15-multi-format-file-delivery.md)
- [ ] **重点研究 Claude Code、Codex、Antigravity 的主会话互通与跨工具子代理委派，验证从派发、跟进到取消和收回结果的全过程。** [研究方案](docs/task/26-12-13-agent-coordination.md)

## 先核实

### Android 平台行为

- [ ] **在 Android 15 核实个人热点的开关和状态查询能否使用系统共享网络接口。**（起点 `phone/tools/HotspotHelper.kt`）
- [ ] **核实内置浏览器退出和闲置后是否释放界面引用，并检查截图编码所在的线程。**（起点 `phone/browser/AgentBrowser.kt`）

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

- [ ] **Antigravity 对话进行中也实时显示 SessionStart hook 注入的内容。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **超过一万字的 hook 附加上下文统一实时与历史视图的显示和指纹。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **修正进程启动后首条消息为 `!` 命令时 hook 附加上下文提示的位置不一致。** [docs/task/26-12-07-hook-context-consistency.md](docs/task/26-12-07-hook-context-consistency.md)
- [ ] **工具参数里的大整数照原样显示，不再经浮点数变成别的数（三家工具都一样）。**（起点 `helper/transcript/present.go` 的 `parseInputObject`）
- [ ] **将 Codex 子线程增量与 `.zst` 缓存的生命周期从包级全局收进 `harness.Env`，会话删除或测试隔离时不再残留全局缓存。**（起点 `helper/codexstore/subagent_cache.go`）
- [ ] **将 `agystore` 与 `codexstore` 共用的文件头尾内容锚点读写与校验抽至 `helper/internal/fsutil`。**（起点 `helper/codexstore/subagent_cache.go`）
- [ ] **将异步请求的按连接取消与排空跟踪下沉到 `helper/core/mux.go`（支持带 `context.Context` 的异步处理器），让 `configrpc` 与 `sessions.OneShotHandler` 共用。**（起点 `helper/core/mux.go` 的 `HandleAsync`）
- [ ] **为 `AgyPlugin` 补充 `Updatable` 能力字段，在两端插件列表页对不可更新的纯本地插件禁用或隐藏更新入口。**（起点 `helper/claudecfg/agyplugins.go` 的 `AgyPlugin`）
- [ ] **Antigravity 插件更新前预检远端可达性或在安装失败时回滚原目录，避免卸载后断网导致插件丢失。**（起点 `helper/claudecfg/agyplugins.go` 的 `agyUpdatePlugin`）

### 跨端界面、侧栏与交互

- [ ] **缩短 Android 长篇 PDF 首屏等待时间，确保混合纸张尺寸的文档滚动时不跳页。**（起点 `PdfPreviewPage.kt` 的 `openPdfSession`）

- [ ] **查清对话调用手机工具、下一轮报错结束后，切到空白新对话仍偶尔显示“正在思考”胶囊的原因并修复。**（起点 `LocalChatTest.threeTurnsFollowTheScenario`）
- [ ] **桌面版添加账号因登录完成而结束时说明登录成功（如「已登录 X」），与手机版一致。**（起点 `windows/internal/ui/accounts/accounts.go`）
- [ ] **「登录已记下新号」从额度推送拆成独立的账号推送，中枢的额度对象不再替账号服务转发。**（起点 `helper/internal/acctrpc/quotawatch.go`）
- [ ] **开始登录还没拿到授权网址时点取消要真正取消：现在中枢不发取消，网址到了「添加账号」对话框又弹回来。**（起点 `hub/accounts/login.go`）
- [ ] **Antigravity 在用的号套餐未知时自己补问套餐名，不只靠网页登录收尾问一次（终端存档、主机上直接登录、换到从没开过会话的旧号、收尾时没问到）。**（起点 `helper/accounts/agy/agy.go`）
- [ ] **设备页工具列表的 CLI 版本与「版本 · 额度」摘要收进中枢按设备与工具缓存，两端只渲染（现为 Android、桌面各读各拼）。**（起点 `hub/harnesses.go`）
- [ ] **Android 设备页按那台设备下发的工具描述列工具（现按编进包的 `Harnesses.DISPLAY` 列，那台的 Zeta 服务较旧时会多列它不认的工具，桌面版已按设备列；改用状态里的 `devices[].harnesses`，还没有设备时调中枢 `harnesses` 路由、不带 `backend` 取中枢编进去的那份）。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/HostSettingsScreen.kt`）
- [ ] **在聊天中显示 MCP 工具返回结果里的图片。** [docs/task/26-12-07-images-and-artifacts-rendering.md](docs/task/26-12-07-images-and-artifacts-rendering.md)
- [ ] **收敛 Windows 桌面端控件禁用态传入时机，避免禁用控件仍显手型光标与悬停高亮。**（起点 `windows/internal/ui/widget/`）
- [ ] **启动项 `--add-dir` 与 Android 定时任务、通知触发器的工作目录改用远程主机目录选择器。** [docs/task/26-12-07-dirpicker-adoption-and-sync.md](docs/task/26-12-07-dirpicker-adoption-and-sync.md)
- [ ] **连接层和设置里给用户看的报错统一纳入文字表。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **将常见模型接口报错分类并翻译为易懂提示与处理建议。** [docs/task/26-12-07-errors-and-i18n.md](docs/task/26-12-07-errors-and-i18n.md)
- [ ] **在核心与中枢统一后台任务入口汇总口径。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **消除 Android 侧栏会话操作跨端同 ID 串扰，并将导出统一迁至中枢。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **由中枢精确推送后台扩展状态变更，消除 Android 端盲刷与延迟兜底。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **两端侧栏与后台任务文案表收敛。** [docs/task/26-12-07-sidebar-and-background-tasks.md](docs/task/26-12-07-sidebar-and-background-tasks.md)
- [ ] **默认配置写入统一经中枢返回最新 `EffortConfig` 投影，移除 `claudecfg.effort` 与移动端二次同步状态机。**（起点 `hub/mobile/claudecfg.go`）
- [ ] **Android 助手设置的思考强度改为只认中枢 `BuildEffortConfig` 投影，删掉投影未到时按自己的规则推算的回退（现不看 `model_efforts`，换模型时据此清掉已选档位）。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/settings/AssistantSettings.kt` 的 `assistantAllowedEfforts`）
- [ ] **Android 页内查找忽略行内代码两端留白，使跨行内代码边界的搜索词也能命中高亮。**（起点 `app/src/main/kotlin/com/dzshzx/zeta/ui/markdown/TextFind.kt`）
- [ ] **桌面端计划审批卡片复用统一文档视图，消除全局状态并补齐数学公式渲染。**（起点 `windows/internal/ui/chatpage/prompts.go`）
- [ ] **将思考步骤折叠摘要（单行预览与多行节选）的 Markdown 清洗与截断统一收进核心/中枢管线，删除 Android 端重复解析。**（起点 `helper/sessionproto/preview.go`）
- [ ] **在 `Look` 下发显式实时尾日志能力标志，替代两端按 `icon == "terminal"` 且非手机工具再扫后台任务的启发式判断。**（起点 `helper/transcript/present.go` 的 `Look`）

### 安全、配置与远端连接

- [ ] **钩子保存补齐多命令保留、重命名碰撞校验与并发保护。**（起点 `helper/claudecfg/`）
- [ ] **Antigravity 的 `accounts/agy` 与 `claudecfg` 写 `settings.json` 接入共享文件锁（`WithModelLock`），避免并发写覆盖。**（起点 `helper/internal/harness/agy.go`）
- [ ] **两端添加远程主机统一改为先确认指纹再认证的两步 TOFU。** [docs/task/26-12-07-remote-host-tofu.md](docs/task/26-12-07-remote-host-tofu.md)

### CI、测试与文档

- [ ] **发版时校验 APK 与 MSI 内嵌的 `zeta-helper` 为同一份构建产物。**（起点 `.github/workflows/release.yml`）
- [ ] **只为定位控件或核对固定提示的测试改为调用取字函数断言，测试里的中文字面量只留给协议录音、格式拼装和文字表对照，并加检查防回退。**（起点 `windows/internal/locales/literals_test.go`）
- [ ] **更新 `README.md` 与 `docs/screenshots/` 截图，待界面改造告一段落后补充多工具及桌面端画面。**

## 延后

- [ ] **Skills 页支持识别带版本子目录的 Antigravity 技能。** 触发条件：手头出现 `<包>/<版本>/SKILL.md` 这类目录结构的技能时再做。
- [ ] **Android 端将手机自动化（`phone/`）、数字助理（`assistant/`）与 LSPosed（`xposed/`）拆出 Gradle 内部子模块。** 触发条件：核心逻辑向 Go 中枢收敛告一段落、模块边界稳定后再拆。
- [ ] **Codex 敏感提问（`isSecret`）支持两端遮罩输入。** 触发条件：实际遇到 Codex 在提问弹窗索要密码或密钥的场景时再做。
- [ ] **Windows 端连续圆角切回 mygo 原生 D3D11 着色器路径（含 `mygo/ui/markdown` 内部元素）。** 触发条件：上游 `github.com/egoist/mygo` 为 Windows D3D11 后端补齐连续圆角 SDF 后再做。
- [ ] **桌面端 Markdown 行内代码补齐真实排版水平留白、禁用字距透传、对称垂直包络，并将行内留白纳入点击与无障碍热区。** 触发条件：上游 `github.com/egoist/mygo` 的 `ui/markdown` 与 `ui/inline` 支持后再跟进升级。
