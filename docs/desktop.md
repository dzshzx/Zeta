# Windows 桌面版约定

目录结构与控件规范以 `windows/` 源码及 `widget/design_lint_test.go`、`widget/colors_test.go` 为准；本文只记源码外的设计判断与发布约定。

## 平台与安装包约束

- **SSH 直连边界**：经 `client/sshlink` 读取 OpenSSH 配置（`ssh -G`）；不支持带口令私钥、`ProxyJump`、`ProxyCommand`（遇到明确提示）及 zlib 压缩。
- **测试版并存（Zeta Dev）**：非干净 `X.Y.Z` 版本打包为「Zeta Dev」（橙色图标），MSI/exe 身份、设置目录、托盘与主机包名（`zeta-dev`）均与正式版隔离，安装/卸载不碰正式版。任务分支 `installer/build.sh` 直接产出测试版 MSI，卸载用 `msiexec /x <msi> /qn`。

## 界面与测试判断

- **快捷键对齐 ChatGPT 桌面版**：新增快捷键先核对 ChatGPT 客户端默认键（`resources/app.asar` 的 `platformDefaultKeybindings.default`），同功能保持一致，Zeta 独有功能避让其键位。小键盘 `+` 不被 mygo 识别。
- **窗口更新**　后台结果经窗口的 `post` 回到主线程，更新中枢模型后通知控件。控件在挂载时用 `viewstate.Bind` 绑定模型值，视图结构用 `ui.DynamicOn` 跟踪决定其内容的值。改变模型的交互经 `viewstate.Action` 通知订阅者。
- **界面测试**　用 `windows/internal/ui/uitest/tester` 的 `tester.New(t, …)` 或 `tester.NewWith(t, …)` 固定 Linux 排版字体，测试结束时自动关闭窗口。配合 `hub/hubtest` 断言状态与布局，不做像素比对。测试直接修改模型后用 `tester.Refresh`，后台回调用 `tester.Post`。
