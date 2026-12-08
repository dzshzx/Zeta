# 远程主机两步 TOFU 认证与移除 Debian 试探旁路

目标：将三端添加远程主机统一为「先确认主机指纹再认证」的两步 TOFU 流程，并同步整套移除 Android 的 Debian 多候选外部私钥试探旁路。

## 进度

- [ ] 三端添加远程主机统一改为先确认指纹再认证的两步 TOFU，并退掉 Debian 多候选私钥试探旁路（见「远程主机两步 TOFU 与移除 Debian 试探旁路」）

## 远程主机两步 TOFU 与移除 Debian 试探旁路

- **现状**：底层两步 TOFU 原语与中枢接口已就位——`client/sshlink/links.go` 提供 `FetchHostKey`（仅传输层握手取主机公钥与 SHA-256 指纹，不认证）与 `ProbePinnedKey`（严格匹配非空预期公钥后认证并运行探测脚本），`hub/host/probe.go` 与 `hub/hub.go` 已暴露 `ProbeVerifiedWithTZ`、`FetchHostKey` 与 `ProbeVerified`。但移动端协议层（`hub/mobile/mobile.go`、`hub/mobile/local.go`）与三端添加远程主机流程仍走预期公钥为空的 `Probe` / `ProbeVia`：Windows 桌面端手动添加与从 SSH 配置导入（`windows/internal/ui/devices.go`）、Android 手动添加（`app/src/main/kotlin/com/dzshzx/zeta/ui/setup/RemoteHostsScreen.kt`）均无确认步骤即保存锁定该 `HostKey`；iOS（`ios/Zeta/Views/Settings/AddDeviceViews.swift`）保存前虽展示指纹，但探测阶段已完成认证与脚本执行。
- **做法**：
  - 在 `hub/mobile/`（`mobile.go`、`local.go`）暴露两步 TOFU RPC，第一步调用 `Hub.FetchHostKey` 取主机公钥与 SHA-256 指纹，第二步带用户确认后的预期 `HostKey` 调用 `Hub.ProbeVerified` 完成认证和远端探测；Windows 桌面端直接切换至 `Hub.FetchHostKey` / `Hub.ProbeVerified`。
  - 三端接入统一指纹确认弹窗。
  - 上线时同步整套删除 Android 的 Debian 多候选外部私钥试探旁路：`client/sshlink/direct.go` 的 `ProbeWithCandidates`、`hub/androidbridge` 的 `probe_candidates` 路由与编解码、`app/src/main/kotlin/com/dzshzx/zeta/ui/setup/DebianDirectFlow.kt`、`app/src/main/kotlin/com/dzshzx/zeta/core/ssh/DebianDirectMigration.kt` 及对应入口（保留 `client/sshlink/config.go` 供 `ssh -G` 解析地址）。
  - 改写 `devicetest/src/main/kotlin/com/dzshzx/zeta/devicetest/RemoteDirectTest.kt` 验收「显式导入密钥 + 两步 TOFU」流程。
- **验收**：未确认指纹前不向未知主机发送认证凭据或执行探测脚本；三端指纹确认与主机添加单元测试通过，`RemoteDirectTest.kt` 验收通过，Debian 试探旁路代码清理干净。
