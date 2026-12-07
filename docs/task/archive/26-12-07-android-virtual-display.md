# Android 后台虚拟屏输入丢字与辅助进程超时排查

目标：在真机与模拟器上排查并修复后台虚拟屏 `vd text` 丢失开头字符，以及高负载完整验收时偶发辅助进程超时导致回退主屏遮挡测试屏的问题。

## 进度

- [x] 核实并修复 `vd text` 在手机后台虚拟屏丢失开头字符的问题（见「后台虚拟屏 vd text 丢字」）
- [x] 排查完整验收 `local-chat` 偶发后台虚拟屏辅助进程 10 秒超时并隔离测试回退（见「后台虚拟屏辅助进程偶发超时」）

## 后台虚拟屏 vd text 丢字

- **现状**：已查实并修复。真机 `ViewRootImpl` 完整收到 `input -d` 注入的所有 `KeyEvent`；普通页输入框不丢字，丢字与乱序仅出现在 Miuix 弹层（`GlassDialog` / `PageBottomSheet`）内的 `TextField(String)` 中。根因是 Miuix `ScaffoldLayout` 将 `Popup` 子组合置于 `MainContent` 之前且 `DialogLayout` 经 `SideEffect` 传递内容，导致弹窗内看到的外部 `value: String` 恒滞后 1 帧；原 `TextFields.kt` 的 `shownValue` 在这滞后 1 帧内见到 `beforeEdit.text == value` 就误判调用方拒收并将缓冲区回滚为旧值，打断连续输入并引发丢字/乱序。
- **做法**：在 `app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/TextFields.kt` 引入 `StringFieldSync` 待确认队列，仅当滞后的外部 `value` 变化时按顺序消费队列，并对真正拒收输入的调用方改为等两 Compose 帧（`withFrameNanos`）后再回滚；在 `TextFieldCursorTest.kt` 补充弹层快速输入及拒收恢复回归单测（`tools/vdisplay` 无需加延迟补丁）。
- **验收**：`TextFieldCursorTest`（7 项）与 `MiuixGapsTest`（3 项）通过；真机小米 17 后台虚拟屏上对 `CwdEditDialog`、`TypeAddressDialog` 与 `ComposerField` 连续执行 11 组清零即输、分段注入及混合字符 `vd text` 测试，均 0 丢字 0 乱序。

## 后台虚拟屏辅助进程偶发超时

- **现状**：已查清并修复。5 轮高负载实测（10 次建屏）均正常就绪，总耗时 2074–4819ms，未出现辅助进程卡死：`su` 启动仅 4–48ms，辅助进程内部各阶段（`main -> surface -> display -> configured`）耗时 696–1538ms，主要耗时与波动来自冷起 `app_process` 加载约 92MB 未编译 debug APK 到进入 `VdHelper.main`（1056–3690ms）；叠加外部并发构建或高负载时容易越过原 10 秒超时上限（`VdSurfaceProvider.TTL_MS` 亦仅 15 秒）。此外，调用方显式指定 `display="background"` 时，若当前主屏为 0 号屏，原 `backgroundFor` 在建屏失败后仍会静默回退到主屏打开应用，覆盖 Zeta。
- **做法**：在 `VirtualScreen.kt` 与 `VdHelper.kt` 增加阶段耗时日志并抽出 `StartupMonitor`；将 `READY_TIMEOUT_SEC` 由 10 秒扩至 20 秒，同时将 `VdSurfaceProvider.TTL_MS` 由 15 秒扩至 35 秒；修改 `PhoneToolsOpenApp.backgroundFor`，显式请求 `display="background"` 或主屏指到测试屏时建屏失败直接报错，不再回退主屏，仅保留 `display="auto"` 在真主屏上的回退。补充 `VirtualScreenStartupMonitorTest` 与 `PhoneToolsOrchestrationTest` 确定性单测（票面压测改为确定性证法，避免人为造负载）。
- **验收**：`scripts/format.sh --check`、`scripts/format.sh --lint` 与 `:app:testDebugUnitTest --tests "com.dzshzx.zeta.phone.*"` 全部通过；`tools/acceptance`（`local-chat`、`phone-bridge`、`phone-gate`、`phone-tool-gaps`）4 项全部通过、0 失败。
