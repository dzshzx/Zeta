# Windows 桌面版（Go + mygo）

`windows/` 是基于 Go + mygo 的 Windows 桌面原生客户端，聚焦经 SSH 连接远程 Linux 主机上的多个 Code Agent（Claude Code、Antigravity CLI `agy`、Codex CLI `codex`）进行开发，覆盖多端共有的开发能力（模块分工与 Android 独有能力见 `docs/architecture.md`），随正式版发布 MSI 安装包。对话与业务状态由主机上的 `zeta-helper` 与共用中枢 `hub/` 承载（见 `docs/core.md`），桌面端只负责原生界面与 Windows 平台集成。

## 和手机版的约定

- 只连远程主机，用 Zeta 自带的 SSH 直连（`client/sshlink`），认证照这台电脑的 OpenSSH 配置（`ssh -G`）。带口令的私钥、ProxyJump、ProxyCommand 不支持，遇到明说；x/crypto/ssh 没有 zlib，连接不压缩。
- 安装包是 MSI，在 Linux 上用 wixl 打（`installer/build.sh`，release.yml 的 desktop 任务跑它）；向导、安装位置、升级替换的做法见 `installer/Zeta.wxs`、`ZetaUI.wxs`、`msi.sh` 开头，由 `installer_test.go`、`wizard_test.go` 钉住。自动更新见 `docs/release.md`「应用内更新」的桌面版一节。
- 测试版：版本名不是干净 X.Y.Z 的构建是和正式版并存的另一个应用「Zeta Dev」（橙色图标），MSI 身份、exe 身份、设置与更新目录、托盘、主机上的包（`zeta-dev`）都和正式版分开，装它不碰正式版。程序里只看 `appversion.Current.Release`，名字取 `AppName`；MSI 身份见 `installer/Zeta.wxs` 开头，exe 身份见 `installer/build.sh` 开头。测试版的设置目录第一次是空的，设备要重新加，或把正式版的 `zeta.json` 拷过去。
- 和 Claude Code、Antigravity CLI、Codex CLI 说话（起进程的参数、stream-json 输入或 `host-run` 进程内桥接、控制请求、确认的应答格式）由核心与 `host-run` 做，桌面版不直接碰底层流协议。

## 结构

共用核心与中枢目录（`helper/`、`client/`、`hub/`）见 `docs/architecture.md` 与 `docs/core.md`，桌面端专有目录如下：

```
windows/
  cmd/zeta/           入口与托盘/退出钩子
  internal/update/    应用内更新：取清单、下载、装 MSI
  internal/ui/        mygo 界面的窗口外壳：窗口、侧栏、设置各页（工具配置、账号与额度、诊断页 `ui/diag`）
  internal/ui/chatpage/ 聊天页：聊天窗格、启动项、MCP 对话框、对话产物页、输入栏、确认卡片、后台任务与 Swarm 看板、草稿、系统通知；窗口外壳经 `chatpage.Shell` 接入
  internal/ui/chatview/ 聊天列表、看大图与 Markdown 排版
  internal/ui/uitest/ 界面测试共用的假设备接法、交互辅助与预览图生成
  internal/ui/widget/ 配色、字号、图标和共用组件（见「界面」）
  internal/mathtex/   公式绘制：消费中枢 `hub/mathtex`（RaTeX wasm）输出的绘制清单，用 KaTeX 字体渲染
  installer/          MSI 打包脚本与 WiX 模板（wixl）
```

桌面端直接链接 `hub/` 中枢，经 `helper/coreapi` 发起强类型核心调用，直接复用 `helper/prompt`、`helper/tasks`、`helper/usage` 与 `hub/chat/items` 类型。逻辑层产出数据、界面层负责渲染：后台 goroutine 更新状态后经窗口的 `Update` 在主线程生效并重绘。

## 界面

侧栏、设置、输入栏、托盘等的做法写在 `internal/ui`、`cmd/zeta` 各文件开头的注释里，下面只记代码里看不出的。

- 聊天顶栏右侧「…」对话菜单：新对话、对话内查找、MCP 服务器（仅支持 `mcp_panel` 的工具；对话框在 `internal/ui/chatpage/mcp.go`，协议见 `docs/core.md`「对话」`conv.mcp_*`）、复制会话链接。
- 快捷键表在 `internal/ui/layout.go` 的 `shortcuts`。加快捷键先查 ChatGPT 客户端的默认键（安装包 `resources/app.asar` 命令表里每条命令的 `electron.defaultKeybindings`，Windows 看 `platformDefaultKeybindings.default`）：它有的同功能键都接上，Zeta 自己的功能另起不撞它的键。
- 界面缩放见 `internal/ui/zoom.go`；小键盘的加号 mygo 认不出，不管用。

### 共用零件（`windows/internal/ui/widget/`）

页面拼装共用零件，不再各处手写同类组件或重复映射状态色。新增零件时同步补进 `widget/specimen_test.go` 的浅/深色样板图（`ZETA_PREVIEW_DIR` 触发）。

## 功能

- **设备管理**：OpenSSH 配置认证、直连探测与指纹校验；添加与编辑默认工作目录时先到远端核对可访问性，不可达或已断开时允许选择仍然保存。
- **对话渲染与公式**：完整渲染 Markdown、思考与工具折叠卡、文件红绿对比、跨会话消息卡片（长文本默认收起露前 4 行）与工具/回答内嵌图片（图片拆解、版本与删图回退协议见 `docs/core.md`）。数学公式由 `hub/mathtex` 排版并经 `internal/mathtex` 用 KaTeX 字体绘制，行内随文字折行，块公式居中并支持横向滚动。向上翻阅历史时在输入栏上方居中浮出圆形「回到底部」按钮。
- **看大图与文件交互**：点图从原位缩放打开（`widget.Frost` 遮罩），滚轮缩放、拖拽、双击切原大，Ctrl+S 保存、Ctrl+C 复制（PNG 与 Windows 位图）。载入后存到临时目录 `Zeta\images`（测试版 `Zeta Dev\images`，超过一天下次启动清理），供拖出、复制、另存与默认应用打开；右键与保存提示有「在文件夹中显示」。默认文件名规则在 `helper/sessionproto` 的 `ImageFileName`。
- **新对话空白页**：居中显示欢迎提示；侧栏展示全部设备时，输入栏底部提供无底色轻量设备切换（`hub.NewChatOn`），后续新建对话（Ctrl+N）沿用所选设备。
- **常用指令与快捷操作**：消息右键支持「收藏为常用指令」（自动去重）；支持斜杠命令补全（未起进程时先触发 `conv.prepare`）、对话内查找、任务清单、后台任务、子代理、别处运行接管以及侧栏批量操作。
- **后台任务面板**：侧栏「后台任务」在右侧主区展示「后台对话」（来自各设备 `conv.activity` 的活跃会话）与当前对话后台任务，行尾角标统计在跑总数。
- **设置、诊断与关于**：
  - 常规设置包含外观、半透明开关（`desktopTranslucent`，默认开启，控制 `widget.Frost` 遮罩与顶栏模糊）、界面语言（切语言即时同步核心）、界面缩放（`desktopZoom`）、自动加载网络图片与快捷键一览。
  - 设备页依次是「连接」（`hub.SetConnected`，关着时工具行灰着）、新对话默认工具、「命令行工具」（按 `hub.Harnesses` 的先后，一工具一行）、「这台设备」（闲置超时）、删除设备；两端分组异同见 `docs/ui.md`。点工具进工具子页：新对话默认、账号与额度、运行设置与各配置页（记忆与规则文件先预览再切编辑）；从对话里 `/config`、`/permissions` 直接进对应工具子页。
  - 诊断页：`hub/runlog` 运行日志（`diag/zeta.log`）、环境摘要、远程设备日志（最后 64 KB）与一键导出打码诊断包（含 `crash.log` 与安装记录）。

## 测试

- 逻辑层是普通的 Go 测试；SSH 对着测试里起的 x/crypto/ssh 服务器，命令在临时 HOME 里真跑 bash 和 zeta-helper（含 host-run），对话用 serve 加 `tools/fake-claude`（`hub` 的 `TestConversationThroughCore`，设 `ZETA_RECORD_DIR` 时顺带重录 `hub/hubtest/recorded`）。
- 界面用 mygo 的无窗口测试（`ui.NewTester`）配 `hub/hubtest` 的假设备，按文字找控件、操作、拨时钟，断言状态和布局，不做像素比对。要看样子时设 `ZETA_PREVIEW_DIR`，`internal/ui` 与 `internal/ui/chatpage` 的 `TestPreviews` 把各场景画成 PNG 人工看；没设时照样把场景搭一遍，搭不起来时合入前检查就失败。
- 检查在 Linux 上跑全部测试；真窗口在本机的 Windows 上装测试版的 MSI 看：任务分支上 `installer/build.sh` 打出的就是测试版（「Zeta Dev」，见上面「测试版」），和用户在用的正式版并存，装、开、关、卸都不碰正式版。卸掉测试版用同一个 MSI 的 `msiexec /x <msi> /qn`，或在「设置 → 应用」里卸「Zeta Dev」。
