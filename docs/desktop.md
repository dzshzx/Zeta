# Windows 桌面版（Go + mygo）

`windows/` 是基于 Go + mygo 的 Windows 桌面原生客户端，聚焦经 SSH 连接远程 Linux 主机上的多个 Code Agent（Claude Code、Antigravity CLI `agy`、Codex CLI `codex`）进行开发，覆盖多端共有的开发能力（模块分工与 Android 独有能力见 `docs/architecture.md`），随正式版发布 MSI 安装包。对话与业务状态由主机上的 `zeta-helper` 与共用中枢 `hub/` 承载（见 `docs/core.md`），桌面端只负责原生界面与 Windows 平台集成。

## 和手机版的约定

- 只连远程主机，用 Zeta 自带的 SSH 直连（`golang.org/x/crypto/ssh`）。认证照这台电脑的 OpenSSH 配置：地址可以是 `~/.ssh/config` 里的别名，交给 `ssh -G` 算出主机、用户、端口和私钥；每台设备能另选 `~/.ssh` 里一把私钥（旁边有 `.pub` 的）。带口令的私钥、ProxyJump、ProxyCommand 不支持，遇到明说。主机指纹在加设备时记下，之后只认它。x/crypto/ssh 没有 zlib 压缩，连接不压缩。
- 设置存在 `%APPDATA%\Zeta`（测试版是 `%APPDATA%\Zeta Dev`，见下面「测试版」）下的 JSON 文件（设置 `zeta.json`，输入草稿 `zeta_drafts.json`）：每项 `{"t":类型,"v":值}`，类型是 `s`、`i`、`l`、`f`、`b`、`set`（字符串、32 位和 64 位整数、小数、真假、字符串数组），认不得的项原样留着；键和取值同手机版的设置（`app/…/core/Settings.kt`），格式写在 `hub/settings` 的包注释里。
- 安装包是 MSI，在 Linux 上用 wixl 打（`installer/build.sh`，release.yml 的 desktop 任务跑它）：只装一个 `Zeta.exe`，按用户装，默认在 `%LOCALAPPDATA%\Programs\Zeta`。双击 MSI 是安装向导：欢迎、安装位置（能改、能浏览）、确认、进度、完成（勾着「启动」），已装时是修复和卸载；界面取 wixl 自带的 WixUI，选位置的两页自己写在 `installer/ZetaUI.wxs`，wixl 漏排的 Tab 顺序由 `msi.sh` 补上，界面是英文（MSI 里只用 ASCII）。选的位置记在 HKCU 的产品键下（`InstallDir`），装下一版时重新读取，升级和应用内更新照旧装在那里；静默安装（`msiexec /qn`、`/passive`，应用内更新和 UniGetUI 这类工具用）不弹界面，位置可用 `INSTALLDIR=<目录>` 指定。装的时候 Zeta 开着，安装程序请它关掉，Zeta 跑完退出流程后自己结束进程（`cmd/zeta/endsession.go`）；正式版的 `UpgradeCode` 各版本共用、不能改，带 `REINSTALLMODE=amus`，所以装新版直接替换旧版（由 `installer/installer_test.go` 校验固定）。随正式版一起发，`update.json` 的 `msi`、`msiUrl`、`msiSize`、`msiSha256` 四项给它的自动更新读，手机不读。自动更新的做法（谁查、下载核对、PowerShell 脚本怎么起）见 `docs/release.md`「应用内更新」的桌面版一节。
- 测试版：同手机测试版（`com.dzshzx.zeta.dev`）的做法，版本名不是干净 X.Y.Z 的构建（任务分支、master 上没发版的提交）是和正式版并存的另一个应用「Zeta Dev」，橙色图标，装它不替换、不碰正式版。程序里是不是测试版只看 `appversion.Current.Release`，名字取 `appversion.Current.AppName`；MSI 的身份写在 `installer/Zeta.wxs` 开头，exe 的身份由 `installer/build.sh` 定（做法见它开头）。各项分开如下，正式版的都不变：
  - MSI：自己的 `UpgradeCode`（测试版之间互相替换），装到 `%LOCALAPPDATA%\Programs\Zeta Dev\Zeta Dev.exe`，开始菜单快捷方式「Zeta Dev」，注册表键 `HKCU\Software\dzshzx\Zeta Dev`。
  - exe 的版本资源：名字 Zeta Dev、identifier `com.dzshzx.zeta.desktop.dev`（同 mygo dev 给开发版的身份）。mygo 在 Windows 上从这里读名字和 identifier，单实例锁（两个能同时开着）、mygo 自己存窗口位置和所选语言的目录 `%APPDATA%\Zeta Dev` 都按它们分开；通知、任务栏分组跟着 exe 的路径，本来就分开。
  - Zeta 自己：设置目录 `%APPDATA%\Zeta Dev`（第一次打开是空的，设备要重新加，或者把正式版的 `zeta.json` 拷过去），更新下载目录 `%LOCALAPPDATA%\Zeta Dev\update`（测试版不查更新），窗口标题、托盘的提示文字是 Zeta Dev、托盘图标橙色。
  - 在主机上是 `zeta-dev` 包，见下一条。
- 主机侧与移动端共用同一套包名（正式版 `zeta`、测试版 `zeta-dev`）及 `zeta-helper` 分发机制（构建时经 `hub/assets` 编入程序，由 `client/hostlink/program.go` 的 `Program.Ensure` 按内容哈希由主机直下或经 SSH 传输安装）。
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

配色基调、鼠标交互尺寸与快捷键对齐 ChatGPT Windows 客户端，结合 Zeta 自身布局采用行尾状态图标与悬停卡片等桌面交互。配色、字号和共用组件统一放在 `internal/ui/widget`：

- 配色是黑白灰，主区与侧栏拉开一层轻微明度差：浅色主区 #FCFCFC、侧栏 #F4F5F6，深色主区 #111111、侧栏 #0A0A0A；输入栏浅色白、深色 #1A1A1A；弹出菜单按内容自适应宽度（最宽 280）、浅色与深色均带一层轻描边；主按钮、发送键、开关、勾选是黑（深色里 #EDEDED），次按钮透明底一圈细边，危险操作红底白字，蓝色只给链接和主题色的字。值在 `widget/colors.go`。
- 后台与托盘（`cmd/zeta/tray.go`）：点窗口的关闭不退出，窗口藏起来、托盘（通知区）里留一个 Zeta 图标，对话和会话列表的连接、系统通知照旧；左键点托盘图标、点通知、再从开始菜单打开 Zeta 都把窗口叫回来（只跑一个实例：mygo 的 `RequestSingleInstanceLock`，后来的把命令行交给先起的就退出），托盘右键菜单是「打开 Zeta」和「退出 Zeta」，退出才真退出。退出、装更新前的退出和关机注销都先经 mygo 的 `OnBeforeQuit`，之后关窗口就是关。托盘起不来时关窗口照旧退出。
- 窗口：左边侧栏能拖宽（`ui.Split`，宽度存在设置里）、Ctrl+B 收起；侧栏顶上依次是新对话、后台任务（行尾带淡底计数角标）、搜索（平时为同款入口行、右侧标 Ctrl+K，点击或 Ctrl+K 原地展开输入框），分隔线下是无底色轻量设备切换与会话列表，底下是设置。窗口的位置和大小由 mygo 的 `StateKey` 记住。
- 会话行一行标题：行首固定工具图标（Claude Code、Antigravity 与 Codex 对等标出，活跃会话右下角带绿色活态点），标题一律正文色，开着的和选中的加字重；已结束的会话只由行首图标变灰、没有绿点表示，字照常（整行发灰看着像点不了）；行尾只放设备名（列着全部设备时）和小图标（别处运行、草稿、置顶、状态记号，读屏读它们的字）。鼠标停一会儿右边出悬停卡片：标题和多久以前动过、目录、设备、工具（Claude Code、Antigravity CLI 或 Codex CLI）、别处运行或已结束、草稿开头。右键或行尾的「…」是会话操作。多选照资源管理器：Ctrl、Shift+点击，焦点在侧栏列表上时 Ctrl+A 全选列着的（搜索时是搜索结果，换掉原来选的；输入框里的 Ctrl+A 归输入框），多选时右键菜单最上面也有「全选」，在选中的行上右键是批量操作，Delete 删除、Esc 取消。
- 会话列表排序（`internal/ui/sidebarsort.go`）：列表固定分「置顶 / 对话」两组并统一按全局手动顺序（`Rank` 降序，新会话默认在首位）排列，排法与 `sessions.order` 写入逻辑在 `hub/order.go`（见 `docs/core.md`「会话」）。常态下支持左键拖拽（mygo `Drag`/`Drop`，拖过目标上下沿显示横线指示，Esc 取消；搜索、归档与多选时禁用拖拽），支持同组换位、跨组拖进置顶或拖回对话，无置顶会话时拖到「对话」标题行松手可直接置顶；保存失败时恢复原位并弹窗提示。
- 设置不是一层层的页：进设置后侧栏换成分类（常规、各台设备、添加设备、诊断、关于；设备行右边写这台账号最要紧的额度用了多少，在用中转时写「中转 名字」，「连接」关着时写已断开），顶上「返回应用」，Esc 也回去（诊断页点开日志、账号页、工具配置子页里按 Esc 先回上一层，这时「返回应用」旁边不标 Esc）；右边的页不带返回键，设备页里点进去的页除外：设备页「命令行工具」列表里点一个工具进它的工具子页（标题是面包屑「设备名 › 工具名」，返回回到设备页），工具子页里再点进的页（账号与额度、记忆、Skills 等配置各页）返回回到工具子页。账号按设备和工具分，所以账号与额度在工具子页里，不在侧栏单列（同手机版的工具子页）。
- 等你回应的确认、提问是输入栏位置上的卡片（`widget.Panel`），不遮住对话；Enter 点推荐的按钮，Esc 点另一个。只有要先答完才能往下的小事（重命名、删除确认、常用指令）用居中的对话框：标题左对齐，按钮靠右、主按钮在最右并带焦点。
- 输入栏底下是写着当前值的文字胶囊（新对话还没发消息时还有工具切换 Claude Code / Antigravity / Codex 和「启动项」（子代理 `--agent`、附加目录 `--add-dir`，Antigravity 与 Codex 另有终端沙箱 `--sandbox`；设了的标 ●），以及权限模式、模型、思考强度，含 `xhigh` 超高档），不是只有图标的圆钮；上下文圆环左边是那台主机的负载「CPU 45%」（对话有了消息后每 5 秒问一次 system.cpu，忙时变色）；新对话还没发消息时，顶栏第二行（设备 · 工作目录）能点，换个目录重开；查找栏浮在对话区右上角，输入栏不动。
- 聊天顶栏右侧「…」对话菜单提供新对话、对话内查找、MCP 服务器（仅支持 `mcp_panel` 的工具）与复制会话链接（`hub.ChatLink`，侧栏右键用 `hub.RowLink`）。MCP 服务器以对话框呈现（`internal/ui/chatpage/mcp.go`，协议见 `docs/core.md`「对话」`conv.mcp_*`）：已连接 HTTP/SSE 行右键提供「退出登录」，点击「登录」经默认浏览器打开 OAuth 页并切换至回调网址粘贴视图，报错内联显示在列表上方或对应行下。
- 输入框 Markdown 实时着色共用 `client/mdmarks` 规则（见 `docs/ui.md`）；mygo 输入框仅支持颜色与字重，斜体与删除线仅淡化标记（`internal/ui/widget/mdmarks.go`）。用户消息气泡沿用同一着色并叠加查找命中高亮（`internal/ui/chatview/usertext.go`）。
- 快捷键在 `internal/ui/layout.go` 的 `shortcuts` 表里，同一张表接键和在设置「常规」里列出来；加快捷键先看 ChatGPT 客户端用的是哪个键：它的默认键在安装包 `resources/app.asar` 的命令表里（每条命令的 `electron.defaultKeybindings`，Windows 看 `platformDefaultKeybindings.default`），它有的同功能键都接上，Zeta 自己的功能另起不撞它的键。
- 界面缩放（手机版没有）：Ctrl++ 放大、Ctrl+- 缩小、Ctrl+0 回到 100%（同 ChatGPT 客户端），设置「常规」里也能选，存在设置的 `desktopZoom`（百分数）。档位用 Chromium 浏览器的预设（67% 到 200%）。缩放经 mygo 的 `Context.SetZoom`，在系统 DPI 缩放之上再乘这个倍数，`widget` 里的尺寸照旧按 100% 写。小键盘的加号 mygo 认不出，不管用。

### 共用零件（`windows/internal/ui/widget/`）

页面拼装共用零件，不再各处手写同类组件或重复映射状态色。新增零件时同步补进 `widget/specimen_test.go` 的浅/深色样板图（`ZETA_PREVIEW_DIR` 触发）。

| 类别 | 零件与入口 | 所在文件 |
|---|---|---|
| 配色与表面 | `Colors`（`For`/`Of`、`NestedBlock`、`PopupEdge`、`DisabledText`、`WindowBackground`）、`Shape`（`Inner`/`InnerRadius`）/`Surface`/`CardSurface`/`CardSegment`/`PaintImage`/`Shadow`（全界面非正圆、非胶囊的圆角矩形统一经 `widget.Surface` / `PaintImage` 按 G2 连续圆角绘制，由 `widget/shape_test.go` 守门禁止回退固定 `.Radius(...)`）、`Frost` | `colors.go`、`shape.go`、`frost.go`、`theme.go` |
| 状态语义 | `StatusTone`（`StatusNeutral`/`StatusRunning`/`StatusSuccess`/`StatusWarning`/`StatusError`/`StatusDisabled`）、`StatusColor`/`StatusTextColor`/`StatusFill`/`StatusEdge`、`StatusDot`/`StatusDotHollow`（状态色只放图标、圆点、淡底细边和短状态词，成句正文用默认字色；已完成不上色） | `status.go` |
| 提示与告警 | `Notice`（`Info`/`Caution`/`Failure`/`Success`，行首状态图标 + 淡底细边 + 默认字色）、`InlineError`、`Tooltip`（避让容器上边框的悬停提示） | `notice.go`、`form.go`、`tooltip.go` |
| 表单与输入 | `Input`、`TextArea`、`LineInput`、`SearchField`、`FormField`（标题一律在框上方）、`PasswordInput`（默认遮罩 + 显示/隐藏切换） | `controls.go`、`form.go` |
| 按钮与菜单 | `ControlSM`/`ControlMD`/`ControlLG`、`PrimaryButton` 与 `Small*`、`DialogButton`、`TextButton`、`IconButton`/`IconButtonTip`/`IconButtonOf`/`ToggleIconButton`/`CopyIconButton`、`FlatButton`/`FlatButtonTip`/`FlatToggleButton`/`FlatCopyButton`、`SendButton`/`StopButton`、`Pill`/`ToolPill`/`Dropdown`、`Menu`/`MenuButton`/`SelectMenu`/`SelectMenuWithValue`、`Switch`/`Segmented`/`Choice` | `controls.go`、`menu.go`、`select.go`、`choice.go` |
| 页面骨架与列表 | `TitleRow`/`Header`/`HeaderWith`/`HeaderCrumb`（带返回键的面包屑标题）、`Body`、`Card`/`Group`/`GroupWith`/`List`/`Row`/`CustomRow`/`Block`（`Row` 可带中性小标签，如工具列表的「默认」）、`NavItem`/`NavItemTip`/`NavCount`、`LoadingRow`/`EmptyRow`/`ErrorRow`/`PageMessage`/`StatLine`、`FoldChevron`（收起 `>`、展开 `∨`）、`Spinner` | `titlebar.go`、`list.go`、`nav.go`、`navcount.go`、`rows.go`、`fold.go`、`steps.go` |
| 弹窗与面板 | `Dialog`/`WideDialog`/`DialogTitle`/`Actions`/`ButtonBar`/`Alert`/`InputDialog`、`Panel`（贴输入栏的确认/提问卡片） | `dialog.go` |

## 功能

- **设备管理**：OpenSSH 配置认证、直连探测与指纹校验；添加与编辑默认工作目录时先到远端核对可访问性，不可达或已断开时允许选择仍然保存。
- **对话渲染与公式**：完整渲染 Markdown、思考与工具折叠卡、文件红绿对比、跨会话消息卡片（长文本默认收起露前 4 行）与工具/回答内嵌图片（图片拆解、版本与删图回退协议见 `docs/core.md`）。数学公式由 `hub/mathtex` 排版并经 `internal/mathtex` 用 KaTeX 字体绘制，行内随文字折行，块公式居中并支持横向滚动。向上翻阅历史时在输入栏上方居中浮出圆形「回到底部」按钮。
- **看大图与文件交互**：点击图片从原位缩放打开，遮罩采用 `widget.Frost` 毛玻璃叠加半透明压暗；支持以指针为中心的滚轮缩放、拖拽、双击切原大，底栏与快捷键支持保存（Ctrl+S）与复制（Ctrl+C，写入 PNG 与 Windows 位图格式）。图片载入后后台保存到临时目录 `Zeta\images`（测试版 `Zeta Dev\images`，超过一天在下次启动清理），供未放大时直接拖出文件、复制、另存为与默认应用打开共用；右键菜单与保存成功提示支持「在文件夹中显示」。默认保存文件名规则在 `helper/sessionproto` 的 `ImageFileName`。
- **新对话空白页**：居中显示欢迎提示；侧栏展示全部设备时，输入栏底部提供无底色轻量设备切换（`hub.NewChatOn`），后续新建对话（Ctrl+N）沿用所选设备。
- **流式等待与系统通知**：流式轮次超过 15 秒无新 `last_activity` 时按本机时钟显示「已等待 N 秒」；用量弹窗点击上下文圆环打开，按上下文占用比例变色。窗口不在前台时由 `internal/ui/chatpage/notify.go` 经 `Shell_NotifyIcon` 发送系统通知气泡（每个会话复用一条，确认处理后自动撤回，点击唤回窗口并定位到该会话）；因 Windows 通知区气泡不支持内嵌操作按钮，确认与提问统一回到窗口内卡片作答。
- **常用指令与快捷操作**：消息右键支持「收藏为常用指令」（自动去重）；支持斜杠命令补全（未起进程时先触发 `conv.prepare`）、对话内查找、任务清单、后台任务、子代理、别处运行接管以及侧栏批量操作。
- **后台任务面板**：侧栏「后台任务」在右侧主区展示「后台对话」（来自各设备 `conv.activity` 的活跃会话）与当前对话后台任务，行尾角标统计在跑总数。
- **设置、诊断与关于**：
  - 常规设置包含外观、半透明开关（`desktopTranslucent`，默认开启，控制 `widget.Frost` 遮罩与顶栏模糊）、界面语言（切语言即时同步核心）、界面缩放（`desktopZoom`）、自动加载网络图片与快捷键一览。
  - 设备页从上到下是「连接」（含 `hub.SetConnected` 开关）、新对话默认工具、「命令行工具」（按 `hub.Harnesses` 的先后即界面名字母序，每个工具一行：图标、版本与额度、默认工具带「默认」标签）、「这台设备」（闲置超时，连着时才有）、删除设备；「连接」关着时工具行灰着、组下说明先开「连接」。两端的分组异同见 `docs/ui.md`。工具子页里是这个工具的新对话默认（模型、思考强度等）、账号与额度页（中转表单占整页，Esc 返回）、运行设置（自动压缩、自动标题、CLI 安装更新）与各配置页（记忆与规则文件默认先以 `chatview.Document` 预览再切编辑）；从对话里打开设置（`/config`、`/permissions`）直接进对应的工具子页。
  - 诊断页包含 `hub/runlog` 运行日志（`diag/zeta.log`，满 512 KB 轮转，内存留 1000 条）、环境摘要、远程设备日志（最后 64 KB）与一键导出打码诊断包（含 `crash.log` 与安装记录）。
  - 关于页列出版本、源码 tag/提交、桌面端鸣谢与开源许可，由 `about` 测试核对与 `go.mod` 依赖一致；启动时自动检查更新并在窗口底部提示。

## 测试

- 逻辑层是普通的 Go 测试；SSH 对着测试里起的 x/crypto/ssh 服务器，命令在临时 HOME 里真跑 bash 和 zeta-helper（含 host-run），对话用 serve 加 `tools/fake-claude`（`hub` 的 `TestConversationThroughCore`，设 `ZETA_RECORD_DIR` 时顺带重录 `hub/hubtest/recorded`）。
- 界面用 mygo 的无窗口测试（`ui.NewTester`）配 `hub/hubtest` 的假设备，按文字找控件、点、输入、拨时钟，断言状态和布局；不做像素比对。要看样子时设 `ZETA_PREVIEW_DIR`，`internal/ui` 的 `TestPreviews` 把整窗的各场景、`internal/ui/chatpage` 的 `TestPreviews` 把聊天页的各场景画成 PNG 人工看（同 power-meter）；没设时这些预览测试照样把每个场景按浅色中文搭一遍、不画，场景搭不起来（按钮改了名、流程变了）时合入前检查就失败。
- 检查在 Linux 上跑全部测试；真窗口在本机的 Windows 上装测试版的 MSI 看：任务分支上 `installer/build.sh` 打出的就是测试版（「Zeta Dev」，见上面「测试版」），和用户在用的正式版并存，装、开、关、卸都不碰正式版。卸掉测试版用同一个 MSI 的 `msiexec /x <msi> /qn`，或在「设置 → 应用」里卸「Zeta Dev」。
