# Windows 桌面版约定

目录结构与控件规范以 `windows/` 源码及 `widget/design_lint_test.go`、`widget/colors_test.go` 为准；视觉设计系统、代码真源提取（`tools/designsync`）与多项目 Stitch Canvas 同步协议见 [docs/design/windows-design.md](design/windows-design.md)；本文只记源码外的设计判断、架构边界与发布约定。

## 支持的工具与架构边界

- **工具范围**：桌面版支持 **Antigravity CLI（默认首选）** 与 **Codex CLI**，配置读写与异步提交经 `hub/harnesscfg` 和 `windows/internal/ui/harnesscfg` 完成。
- **编译与依赖边界**：`windows/` 与 `hub/` 严禁直接链接 `helper/bridgeproto`、CLI 协议桥/引擎（`agybridge`、`codexbridge`、`bridgekit`）、对话/托管进程（`conv`、`host`）、会话存储（`agystore`、`codexstore`、`sessionstore`）或账号实现（`accounts`）；两处既有豁免边界为测试辅助包 `hub/hubtest`，以及共享纯数据结构包 `helper/{transcript,prompt,usage}` 内部解析 `bridgeproto` 帧。与远程 CLI 的全部通信统一经核心协议（v9）与 `host-run` 完成（由 `scripts/check.sh` 守门）。

## 平台与安装包约束

- **安装与数据目录**：正式版 MSI 装于 `%LOCALAPPDATA%\Programs\Zeta`（无需管理员，未做代码签名会有 SmartScreen 提示），配置存 `%APPDATA%\Zeta`，支持在 设置 › 关于 中应用内更新。
- **SSH 直连边界**：经 `client/sshlink` 读取 OpenSSH 配置（`ssh -G`）；不支持带口令私钥、`ProxyJump`、`ProxyCommand`（遇到明确提示）及 zlib 压缩。
- **测试版并存（Zeta Dev）**：非干净 `X.Y.Z` 版本打包为「Zeta Dev」（橙色图标），MSI/exe 身份、设置目录、托盘与主机包名（`zeta-dev`）均与正式版隔离，安装/卸载不碰正式版。任务分支 `installer/build.sh` 直接产出测试版 MSI，卸载用 `msiexec /x <msi> /qn`。

## 窗口和项目导航

- 顶部菜单栏高 35 DIP，和系统窗口按钮同排。用 `Alt+←`、`Alt+→` 按实际访问顺序切换对话和设置页。只有主输入框有焦点时，编辑菜单才提供草稿操作。窗口很窄时，四个菜单合并到「主菜单」。
- 左栏默认宽 260 DIP，按「置顶」「对话」两组显示。可以跨项目拖动会话调整顺序，也可以拖入或拖出置顶区。点搜索旁的筛选按钮，选「按项目分组」可按设备和完整工作目录浏览。分组视图保留组内顺序，切回「对话列表」会恢复跨项目的手动顺序。
- 已有对话的标题、主机图标和下拉箭头占一行。点标题查看设备、工具和目录，右键或按 `Ctrl+Shift+C` 复制完整路径。正文和输入框在聊天区域内居中，最大宽度均为 736 DIP。

## 右侧工作区

- 顶栏列表按钮控制摘要。普通会话默认固定摘要，宽屏上点击按钮会切换所有会话共用的固定偏好。聊天区放不下时，点击只临时弹出摘要，按 `Esc` 或点击外部收起。右键菜单可直接更改固定偏好。
- 摘要默认宽 300 DIP。扣除左栏和右侧工作区后，聊天区宽度小于 1096 DIP 时用浮层，达到 1096 DIP 时正文向左让位，达到 1536 DIP 时正文居中。拖宽摘要会相应提高这两个门槛。选择「停靠摘要」后，当前会话改用整高侧栏。此时打开工作区，摘要暂时改用浮层。
- 顶栏右侧的分栏按钮或 `Ctrl+Alt+B` 控制工作区。首次打开时只列出当前会话可用的入口，只有一项时直接打开。收起后保留标签，再次打开时回到上次选中的标签。用 `Ctrl+T` 打开新标签菜单，`Ctrl+W` 关闭当前标签，`Ctrl+Shift+T` 恢复刚关闭的标签。`Ctrl+PageUp` 和 `Ctrl+PageDown` 切换标签，`Ctrl+Shift+B` 切换全宽和分栏。
- 工作区默认占聊天可用宽度的 38%，分栏时为聊天至少保留 352 DIP。拖动分隔线调整宽度，双击恢复默认值。摘要宽度可以单独调整。窗口变窄时自动收起的工作区会在窗口变宽后恢复，手动收起后保持关闭。每台设备、每种工具、每个会话分别记住标签顺序、选中项、布局与审查范围。只保存恢复所需的标识和路径，不保存文件正文或临时预览。
- 在摘要里打开子代理名单，点一行查看记录，返回时保留名单。右键可单独打开一个代理。支持直接输入的代理也可以从主输入框开头的 `@` 菜单进入。只在子对话自己的输入框里向它发送消息。能否追问或中断由当前工具和线程决定。
- `Ctrl+Shift+E` 打开文件树或切换页内导航。单击文件用于临时预览，点击正文、双击标签或选择「保留此标签页」可留下该文件。`Ctrl+Shift+G` 打开变更。最近一轮从工具记录读取，逐次统计修改。其余范围读取主机上的 Git 仓库，查看比较不会改动工作树或暂存区。逐行评论会把引用加入对话草稿，等待用户发送。

## 文件预览

在聊天中打开 HTML 可以切换「预览」和「源码」。页面默认只加载文档目录内的资源和内嵌内容，支持样式表、图片、模块脚本和相对路径。以 `/` 开头的资源路径也从文档目录算起。需要联网的页面可以打开「允许加载外部资源」，切换时会重新加载。关闭该预览标签或离开当前会话后，这次预览的授权失效。

每个预览都用独立的临时 WebView2 会话。mygo 将 `zeta-preview` 协议映射到虚拟主机，按发起请求的页面和主机名核对访问权限。HTML 和资源经中枢的文件接口按需读取，不监听本机端口。复杂 SVG 禁止执行脚本，PDF 交给内置阅读器。

Windows 安装包通过 `windows/installer/with-mygo.sh` 构建。它为 mygo v1.0.0-beta.18 的临时副本补上退出时释放 WebView2 环境（防止输入法组件在进程退出时访问失效句柄）以及触控板 DirectManipulation COM 回调的并发互斥、判空与主线程投递保护。升级 mygo 时要在 Windows 上复验页面加载、外部资源开关、触控板滚动和进程退出。可在 Linux 仓根交叉编译下方的测试程序，再在装有 WebView2 的 Windows 上运行。测试只用本地样例和隐藏窗口。

```bash
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 bash windows/installer/with-mygo.sh go test -c -tags webview2test -o preview.test.exe ./windows/internal/ui/chatpage
```

```powershell
.\preview.test.exe -test.run '^TestWebView2Preview$' -test.v
```

## 桌面公共控件

通用控件放在 `windows/internal/ui/widget`，交互仍交给 mygo。只在同一功能中复用的组合放在对应包里，例如 `chatview` 中的工作步骤和 `harnesscfg` 中的异步提交栏。

| 场景 | 用法 |
|---|---|
| 页面与分隔 | 普通设置页用 `Body`。已有滚动区或固定顶栏时用 `PageColumn()`，最大宽度为 `PageWidth`。横线用 `ui.Divider()`，缩进交给外边距。 |
| 设置与输入 | 行尾菜单用 `l.SelectRow`。当前值可能不在选项里时用 `l.SelectRowWithValue`，如自定义缩放。卡片单行输入用 `l.InputRow`，表单用 `InputField` 或 `PasswordField`。标题兼作读屏名。 |
| 编辑弹窗 | `FormDialog` 固定标题和操作栏，字段和错误提示在中间滚动。传入提交状态，等待结果时禁用操作按钮并阻止 Esc 和遮罩关闭。保存失败保留草稿，允许原地重试。 |
| 确认 | 标准取消与确认用 `Confirm`，传入确认动作和样式。只有「知道了」或多个自定义操作时用 `Alert`。 |
| 圆形图标键 | `FlatButton`、`FlatButtonOf`、`FlatToggleButton`、`FlatCopyButton` 共用尺寸。外框和图标分别为 `FlatSM` 24/14、`FlatPanel` 26/16、`FlatToolbar` 28/16、`FlatMD` 32/16 DIP。只需调整图形时用 `WithIcon`。 |
| 文字与胶囊键 | 跳转/提交链接用蓝色 `TextButton`，原地展开、折叠与加载更多用中性灰 `MutedTextButton`。胶囊态统一经 `widget/pills.go`（`SubtlePill`、`SubtlePillButton`、`TonalPillButton`、`ActionPillButton`、`StatusPillButton`）；透明底列表行交互反馈用 `RowFeedback`。 |
| 紧凑标题和输出 | `RowLabel` 和 `CompactTitle` 让出行尾位置。需要保留路径首尾时用 `PathLabel`。`NumericMeta`（12 DIP）和 `NumericValue`（13 DIP）保持时间和计数完整。工具详情、Diff、文件活动与日志容器统一用 `OutputSurface`；纯文本输出用 `OutputText`（Diff 走 `editor.DiffView`），换行与滚动由容器决定；卡片内无描边块用 `NestedBlockSurface`，表头吸顶样式用 `TableHeaderAttrs`。 |

```go
l.SelectRow("theme", widget.Row{Icon: widget.IconTheme, Title: locales.SettingsTheme()}, labels, selected, false, a.setTheme)
widget.FlatButton(widget.IconClose, locales.CommonClose(), widget.FlatPanel).OnClick(closePanel)
```

## 界面与测试判断

- **快捷键对齐 ChatGPT 桌面版**：新增快捷键先核对 ChatGPT 客户端默认键（`resources/app.asar` 的 `platformDefaultKeybindings.default`），同功能保持一致，Zeta 独有功能避让其键位。小键盘 `+` 不被 mygo 识别。
- **窗口更新**　后台结果经窗口的 `post` 回到主线程，更新中枢模型后通知控件。控件在挂载时用 `viewstate.Bind` 绑定模型值，视图结构用 `ui.DynamicOn` 跟踪决定其内容的值。改变模型的交互经 `viewstate.Action` 通知订阅者。
- **界面测试**　用 `windows/internal/ui/uitest/tester` 的 `tester.New(t, …)` 或 `tester.NewWith(t, …)` 固定 Linux 排版字体，测试结束时自动关闭窗口。配合 `hub/hubtest` 断言状态与布局，不做像素比对。测试直接修改模型后用 `tester.Refresh`，后台回调用 `tester.Post`。
- **启动和搜索**　启动时只有一个设备或已选定设备，等设备返回配置再进入空白对话。多设备总览、设备断开或已切走时不自动打开。侧栏的工具标识常驻，悬停时显示工作目录和设备。Ctrl+K 或 Ctrl+Shift+P 在当前页面上查会话和操作，Esc 取消后回到原来的输入位置。「在侧栏查看」保留结果，供多选、归档和删除。
- **提问和追问**　点项目名切换工作目录。平时 Enter 发送，Shift+Enter 换行。展开输入框后 Enter 换行，Ctrl+Enter 发送，Esc 收起。拖选回答中的文字可以引用，回答下方的引用按钮插入整条回答。引用后继续编辑，Ctrl+Z 可以一次撤销插入。
- **长对话**　右侧短线按自己的提问定位。正文两边留白不足时，仍能从对话菜单或 Ctrl+K 打开「对话提纲」。在当前窗口切换会话时按消息标识和段内偏移恢复阅读位置。已回到底部或消息不在已加载的历史里时跟随最新内容。
- **输入和复制**　输入框按 Codex 的习惯显示富文本。普通粘贴保留网页、表格和明确标为 Markdown 的格式。只提供纯文本的来源按原文插入，避免改写路径、日志或示例代码。`Ctrl+Shift+V` 只取文字。复制同时提供 HTML 和纯文本，右键「复制为 Markdown」可取带标记的选区。
- **工作组折叠**　对齐手机端：单步工作组直接平铺该步；多步工作组及已结束思考收起态仅保留单行标题（进行中思考在收起标题行显示实时单句预览），不外挂已结束思考摘录或文件改动卡片。
- **长文本**　Zeta 经常连接远程设备。长日志粘贴后只在原位折叠，点击即可展开编辑。复制、保存草稿和发送都使用完整正文，粘贴本身不会触发远程上传。长消息发出后也能展开，查找时直接显示含有匹配文字的片段。切换会话时在内存中保留格式和选区，磁盘上的草稿仍是可独立读取的文本。
