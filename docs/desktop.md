# Windows 桌面版约定

目录结构与控件规范以 `windows/` 源码及 `widget/design_lint_test.go`、`widget/colors_test.go` 为准；本文只记源码外的设计判断与发布约定。

## 平台与安装包约束

- **SSH 直连边界**：经 `client/sshlink` 读取 OpenSSH 配置（`ssh -G`）；不支持带口令私钥、`ProxyJump`、`ProxyCommand`（遇到明确提示）及 zlib 压缩。
- **测试版并存（Zeta Dev）**：非干净 `X.Y.Z` 版本打包为「Zeta Dev」（橙色图标），MSI/exe 身份、设置目录、托盘与主机包名（`zeta-dev`）均与正式版隔离，安装/卸载不碰正式版。任务分支 `installer/build.sh` 直接产出测试版 MSI，卸载用 `msiexec /x <msi> /qn`。

## 界面与测试判断

- **快捷键对齐 ChatGPT 桌面版**：新增快捷键先核对 ChatGPT 客户端默认键（`resources/app.asar` 的 `platformDefaultKeybindings.default`），同功能保持一致，Zeta 独有功能避让其键位。小键盘 `+` 不被 mygo 识别。
- **线程与测试**：后台 goroutine 更新状态后须经窗口 `Update` 在主线程生效；界面测试用 `windows/internal/ui/uitest/tester` 的 `tester.New` / `tester.NewWith`（建 `ui.Tester` 前固定 Linux 上排字用的字体）+ `hub/hubtest` 断言状态与布局、不做像素比对。
