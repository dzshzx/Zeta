# Windows 桌面版约定

目录结构与控件规范以 `windows/` 源码及 `widget/design_lint_test.go`、`widget/colors_test.go` 为准；本文只记源码外的设计判断与发布约定。

## 平台与安装包约束

- **SSH 直连边界**：经 `client/sshlink` 读取 OpenSSH 配置（`ssh -G`）；不支持带口令私钥、`ProxyJump`、`ProxyCommand`（遇到明确提示）及 zlib 压缩。
- **测试版并存（Zeta Dev）**：非干净 `X.Y.Z` 版本打包为「Zeta Dev」（橙色图标），MSI/exe 身份、设置目录、托盘与主机包名（`zeta-dev`）均与正式版隔离，安装/卸载不碰正式版。任务分支 `installer/build.sh` 直接产出测试版 MSI，卸载用 `msiexec /x <msi> /qn`。

## 界面与测试判断

- **快捷键对齐 ChatGPT 桌面版**：新增快捷键先核对 ChatGPT 客户端默认键（`resources/app.asar` 的 `platformDefaultKeybindings.default`），同功能保持一致，Zeta 独有功能避让其键位。小键盘 `+` 不被 mygo 识别。
- **窗口更新**　后台结果经窗口的 `post` 回到主线程，更新中枢模型后通知控件。控件在挂载时用 `viewstate.Bind` 绑定模型值，视图结构用 `ui.DynamicOn` 跟踪决定其内容的值。改变模型的交互经 `viewstate.Action` 通知订阅者。
- **界面测试**　用 `windows/internal/ui/uitest/tester` 的 `tester.New(t, …)` 或 `tester.NewWith(t, …)` 固定 Linux 排版字体，测试结束时自动关闭窗口。配合 `hub/hubtest` 断言状态与布局，不做像素比对。测试直接修改模型后用 `tester.Refresh`，后台回调用 `tester.Post`。
- **启动和搜索**　启动时只有一个设备或已选定设备，等设备返回配置再进入空白对话。多设备总览、设备断开或已切走时不自动打开。侧栏的工具标识常驻，悬停时显示工作目录和设备。Ctrl+K 或 Ctrl+Shift+P 在当前页面上查会话和操作，Esc 取消后回到原来的输入位置。「在侧栏查看」保留结果，供多选、归档和删除。
- **提问和追问**　点项目名切换工作目录。平时 Enter 发送，Shift+Enter 换行。展开输入框后 Enter 换行，Ctrl+Enter 发送，Esc 收起。拖选回答中的文字可以引用，回答下方的引用按钮插入整条回答。引用后继续编辑，Ctrl+Z 可以一次撤销插入。
- **长对话**　右侧短线按自己的提问定位。正文两边留白不足时，仍能从对话菜单或 Ctrl+K 打开「对话提纲」。在当前窗口切换会话时按消息标识和段内偏移恢复阅读位置。已回到底部或消息不在已加载的历史里时跟随最新内容。
- **输入和复制**　输入框按 Codex 的习惯显示富文本。普通粘贴保留网页、表格和明确标为 Markdown 的格式。只提供纯文本的来源按原文插入，避免改写路径、日志或示例代码。`Ctrl+Shift+V` 只取文字。复制同时提供 HTML 和纯文本，右键「复制为 Markdown」可取带标记的选区。
- **长文本**　Zeta 经常连接远程设备。长日志粘贴后只在原位折叠，点击即可展开编辑。复制、保存草稿和发送都使用完整正文，粘贴本身不会触发远程上传。长消息发出后也能展开，查找时直接显示含有匹配文字的片段。切换会话时在内存中保留格式和选区，磁盘上的草稿仍是可独立读取的文本。
