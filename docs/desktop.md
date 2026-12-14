# Windows 桌面版约定

目录结构与控件规范以 `windows/` 源码及 `widget/design_lint_test.go`、`widget/colors_test.go` 为准；本文只记源码外的设计判断与发布约定。

## 平台与安装包约束

- **SSH 直连边界**：经 `client/sshlink` 读取 OpenSSH 配置（`ssh -G`）；不支持带口令私钥、`ProxyJump`、`ProxyCommand`（遇到明确提示）及 zlib 压缩。
- **测试版并存（Zeta Dev）**：非干净 `X.Y.Z` 版本打包为「Zeta Dev」（橙色图标），MSI/exe 身份、设置目录、托盘与主机包名（`zeta-dev`）均与正式版隔离，安装/卸载不碰正式版。任务分支 `installer/build.sh` 直接产出测试版 MSI，卸载用 `msiexec /x <msi> /qn`。

## 界面与测试判断

- **快捷键对齐 ChatGPT 桌面版**：新增快捷键先核对 ChatGPT 客户端默认键（`resources/app.asar` 的 `platformDefaultKeybindings.default`），同功能保持一致，Zeta 独有功能避让其键位。小键盘 `+` 不被 mygo 识别。
- **输入和复制**：输入框按 Codex 的习惯显示富文本。普通粘贴保留网页、表格和明确标为 Markdown 的格式。只提供纯文本的来源按原文插入，避免改写路径、日志或示例代码。`Ctrl+Shift+V` 只取文字。复制同时提供 HTML 和纯文本，右键「复制为 Markdown」可取带标记的选区。
- **长文本**：Zeta 经常连接远程设备。长日志粘贴后只在原位折叠，点击即可展开编辑。复制、保存草稿和发送都使用完整正文，粘贴本身不会触发远程上传。切换会话时在内存中保留格式和选区，磁盘上的草稿仍是可独立读取的文本。
- **线程与测试**：后台 goroutine 更新状态后须经窗口 `Update` 在主线程生效；界面测试用 `windows/internal/ui/uitest/tester` 的 `tester.New` / `tester.NewWith`（建 `ui.Tester` 前固定 Linux 上排字用的字体）+ `hub/hubtest` 断言状态与布局、不做像素比对。
