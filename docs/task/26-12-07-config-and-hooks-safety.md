# 钩子保存保护、桌面端设置路径清理与配置读取重试

目标：补齐钩子编辑与保存的数据完整性和进程内并发锁，清理 Windows 桌面端过时的本机写设置绕路，并核实统一配置读取失败后的重试体验。

## 进度

- [ ] 钩子保存补齐多命令保留、重命名碰撞校验与并发保护（见「钩子保存数据安全与并发锁」）
- [ ] 移除 Windows 桌面端 `compactRows` 绕过 `cfg.SetLocal` 的 UI 线程写本机路径（见「清理桌面端 compactRows 绕路」）
- [ ] 核实并统一读取配置失败后的重试时机（见「配置读取失败自动重试」）

## 钩子保存数据安全与并发锁

- **现状**：`helper/claudecfg/claudehooks.go` 的 `claudeSaveHook` 编辑已有钩子时用单命令整条替换 `origList[origIdx]`，会丢弃同匹配组第 2 条起的命令与额外字段，且 `Event#idx` 位置编号无版本校验、外部增删时易错位误改；`helper/claudecfg/agyhooks.go` 的 `agySaveHook` 重命名钩子时不检查目标名是否已存在，可能静默覆盖已有同名钩子；`helper/claudecfg/agysettings.go` 的 `mutateJSONMapFor` 缺少进程内互斥锁。
- **做法**：编辑 Claude 钩子时保留同组其余命令与未知字段，并在下标失效或版本不匹配时报错；重命名 Antigravity 钩子时校验原名存在且目标名不冲突；为钩子与 JSON 配置改写补上进程内互斥锁。
- **验收**：单测覆盖多命令与未知字段保留、外部修改后版本错配报错、同名重命名拒绝及并发改写不丢数据。

## 清理桌面端 compactRows 绕路

- **现状**：`hub/settings/store.go` 已将设备本机设置的读改写收进文件锁内原子完成，但 `windows/internal/ui/claudecfg/device.go` 的 `compactRows` 仍保留着早先为规避并发丢项而在后台写远端、主线程写本机的绕行代码，并带有专门测试 `TestAutoCompactWritesLocalOnTheUIThread`（`windows/internal/ui/claudecfg/failures_test.go`）。
- **做法**：恢复在 `p.async` 中直接调用 `cfg.SetLocal`，并移除仅验证该绕行路径的 `TestAutoCompactWritesLocalOnTheUIThread`。
- **验收**：`windows/internal/ui/claudecfg` 全部单测通过，保存本机设置走统一路径且无并发丢项。

## 配置读取失败自动重试

- **现状**：仅通过读代码发现，尚未在设备上验证：聊天页的 `refreshClaudeDefaults` 在本机 Debian 上读取失败后，必须等到可用状态、设备或引擎发生变化才会重读（首份设备快照只为不依赖 Debian 的直连设备补读一次）；设置里的几个页面（如 `HostSettingsScreen`）读取失败后，需要退出并重新进入页面才会重读。
- **做法**：先在设备上复现配置读取失败时的实际表现，再确定重试时机或交互方案，最终收口至 `hub/claudecfg` 的 `defaults` 入口统一处理。
- **验收**：设备实测确认配置读取失败后的恢复体验符合预期，且重试逻辑收口在中枢并由单测覆盖。
