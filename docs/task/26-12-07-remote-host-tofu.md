# 远程主机两步 TOFU 认证与移除 Debian 试探旁路

目标：将三端添加远程主机收口为「先确认主机指纹再认证」的两步 TOFU 流程，并同步整套移除 Android 的 Debian 多候选外部私钥试探旁路。

## 进度

- [ ] 三端添加远程主机统一改为先确认指纹再认证的两步 TOFU，并退掉 Debian 多候选私钥试探旁路（见「远程主机两步 TOFU 与移除 Debian 试探旁路」）

## 远程主机两步 TOFU 与移除 Debian 试探旁路

- **现状**：`hub/host/probe.go` 与 `client/sshlink/links.go` 在预期主机公钥为空时会放行任意主机公钥并随即完成私钥认证与远端探测；Windows 桌面端手动添加与从 SSH 配置导入（`windows/internal/ui/devices.go`）、Android 手动添加（`ui/setup/RemoteHostsScreen.kt`）均无确认步骤即落盘锁定该 `HostKey`；iOS（`ios/Zeta/Views/Settings/AddDeviceViews.swift`）落盘前虽展示指纹，但探测阶段已完成认证与脚本执行。
- **做法**：
  - 在 `client/sshlink` 与 `hub/host/probe.go` 落地两步 TOFU 底层原语：第一步仅握手获取主机公钥与 SHA-256 指纹（不发送私钥认证、不执行探测脚本）；第二步带预期 `HostKey` 完成认证和远端探测。
  - 三端接入统一指纹确认弹窗。
  - 上线时同步整套删除 Android 的 Debian 多候选外部私钥试探旁路：`client/sshlink/direct.go` 的 `ProbeWithCandidates`、`hub/androidbridge` 的 `probe_candidates` 路由与编解码、`DebianDirectFlow.kt`、`DebianDirectMigration.kt` 及对应入口（保留 `client/sshlink/config.go` 供 `ssh -G` 解析地址）。
  - 改写 `RemoteDirectTest.kt` 验收「显式导入密钥 + 两步 TOFU」流程。
- **验收**：未确认指纹前不向未知主机发送认证凭据或执行探测脚本；三端指纹确认与主机添加单测通过，`RemoteDirectTest.kt` 验收通过，Debian 试探旁路代码清理干净。
