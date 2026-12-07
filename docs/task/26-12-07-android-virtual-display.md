# Android 后台虚拟屏输入丢字与辅助进程超时排查

目标：在真机与模拟器上排查并修复后台虚拟屏 `vd text` 丢失开头字符，以及高负载完整验收时偶发辅助进程超时导致回退主屏遮挡测试屏的问题。

## 进度

- [x] 核实并修复 `vd text` 在手机后台虚拟屏丢失开头字符的问题（见「后台虚拟屏 vd text 丢字」）
- [ ] 排查完整验收 `local-chat` 偶发后台虚拟屏辅助进程 10 秒超时并隔离测试回退（见「后台虚拟屏辅助进程偶发超时」）

## 后台虚拟屏 vd text 丢字

- **现状**：已查实并修复。真机 `ViewRootImpl` 完整收到 `input -d` 注入的所有 `KeyEvent`；普通页输入框不丢字，丢字与乱序仅出现在 Miuix 弹层（`GlassDialog` / `PageBottomSheet`）内的 `TextField(String)` 中。根因是 Miuix `ScaffoldLayout` 将 `Popup` 子组合置于 `MainContent` 之前且 `DialogLayout` 经 `SideEffect` 传递内容，导致弹窗内看到的外部 `value: String` 恒滞后 1 帧；原 `TextFields.kt` 的 `shownValue` 在这滞后 1 帧内见到 `beforeEdit.text == value` 就误判调用方拒收并将缓冲区回滚为旧值，打断连续输入并引发丢字/乱序。
- **做法**：在 `app/src/main/kotlin/com/dzshzx/zeta/ui/components/miuix/TextFields.kt` 引入 `StringFieldSync` 待确认队列，仅当滞后的外部 `value` 变化时按顺序消费队列，并对真正拒收输入的调用方改为等两 Compose 帧（`withFrameNanos`）后再回滚；在 `TextFieldCursorTest.kt` 补充弹层快速输入及拒收恢复回归单测（`tools/vdisplay` 无需加延迟补丁）。
- **验收**：`TextFieldCursorTest`（7 项）与 `MiuixGapsTest`（3 项）通过；真机小米 17 后台虚拟屏上对 `CwdEditDialog`、`TypeAddressDialog` 与 `ComposerField` 连续执行 11 组清零即输、分段注入及混合字符 `vd text` 测试，均 0 丢字 0 乱序。

## 后台虚拟屏辅助进程偶发超时

- **现状**：高负载下运行 `--all` 完整验收时偶发 `local-chat` 手机工具 `open_app` 报错「后台屏幕没能建起来（辅助进程没有回应）」：`phone/VirtualScreen.kt` 最多等待辅助进程上报屏幕编号 10 秒，超时后退回主屏打开应用；由于 `phone-run` 将 Zeta 主屏指向测试屏，设置页面盖住了 Zeta 导致后续轮次找不到输入框。目前超时报错已附带启动 `su` 的用时，logcat（`ZetaBackground`）也会记录辅助进程是否存活。该问题未在真机出现。
- **做法**：再次复现时依据 `su` 启动用时与 `ZetaBackground` 日志区分是启动慢还是卡死，再决定放宽超时策略还是修复辅助进程；同时确保测试环境中手机工具的回退逻辑不会落到测试屏上。
- **验收**：定位根因并修复，高负载重复跑验收不再出现测试屏被回退应用遮挡的问题。
