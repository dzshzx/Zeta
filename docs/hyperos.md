# LSPosed 与 HyperOS 超级岛

Android 侧实现均在 `app/src/main/kotlin/com/dzshzx/zeta/` 下（`core/FocusParam.kt`、`xposed/`，下文简写为包相对路径）；禁用 `setRequestPromotedOngoing` 等静态规则已由 `scripts/source-rules.sh` 守门。本文只记 HyperOS 实测机制、原因与用户手动步骤。

## LSPosed 模块与诊断

- LSPosed 模块（`xposed/`）作用域勾选「系统框架」与「系统界面」（仅超级岛需要后者），包含 4 个默认常开的有效 Hook（无额外 RemotePreferences 开关，异常时由独立熔断器自动降级）：
  - `xposed/AppToolBindHook.kt`（`system_server`）：放行本包绑定小米系统应用工具服务。
  - `xposed/VirtualDisplayHook.kt`（`system_server`）：后台虚拟屏独立焦点、阻断输入法回落主屏、息屏保活、平滑切回主屏与跳转去动画。
  - `xposed/WmsCaptureExcludeHook.kt`（`system_server`）：特权守护截屏时克隆排除本包可见无障碍浮层（对称释放、自动熔断）。
  - `xposed/FocusAuthHook.kt`（`com.android.systemui`）：放行本包超级岛焦点通知鉴权。
- 条件免重启边界：仅当本次升级 `xposed/` 代码未变（`BuildConfig.XPOSED_REV` 一致）且对应进程（尤其 `com.android.systemui`）未重启时，覆盖升级可免重启沿用已加载的 Hook；一旦 `xposed/` 变更（修订号漂移）或 SystemUI 发生重启，需重启手机重新加载。模块会在 `Settings.Secure` 写入 `zeta_xposed_sys_<variant>` / `zeta_xposed_sysui_<variant>`（格式 `<bootCount>:<pid>:<xposedRev>`）供 `core/XposedStatus.kt` 检测漂移与重启。
- 诊断日志标签：`ZetaAppTools`/`ZetaDevAppTools`、`ZetaIsland`/`ZetaDevIsland`、`ZetaVirtualDisplay`/`ZetaDevVirtualDisplay`、`ZetaCaptureExclude`/`ZetaDevCaptureExclude`。

## 系统应用工具服务放行

- 多数小米系统应用工具服务要求小爱签名权限 `com.aios.osbot.permission.BIND_APP_TOOL`。`xposed/AppToolBindHook.kt` 拦截 `ActivityManagerService.checkComponentPermission` 放行本包绑定；实际请求仍由 root 辅助进程以 system 身份发出。日历、电话、桌面、便签无模块也可用。

## 超级岛（焦点通知）鉴权

- 小米官方焦点通知权限不对侧载开放；Zeta 发普通通知附加 `miui.focus.*`（`core/FocusParam.kt`）。
- 国行 `miui.systemui.plugin` 校验 `SignatureChecker.checkSignatures(packageName)`，未通过则查小米服务器。`xposed/FocusAuthHook.kt` 在 `PluginInstance$PluginFactory.createPluginContext` 加载插件 ClassLoader 后拦截放行本包。
- 通知唯一性：任何时候全应用至多一条活跃对话/保活通知（`ID_STATUS`）；全部结束且无后台保活时才发至多一条普通完成通知（`ID_ALERT`）。

## 用户手动设置步骤

1. LSPosed 管理器启用对应模块（正式版 / 测试版独立），作用域勾选「系统框架」与「系统界面」（仅超级岛需要后者）。
2. 重启手机后确认系统应用工具放行与超级岛鉴权生效。
