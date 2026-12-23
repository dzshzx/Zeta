# LSPosed 与 HyperOS 超级岛

Android 侧实现均在 `app/src/main/kotlin/com/dzshzx/zeta/` 下（`core/FocusParam.kt`、`xposed/`，下文简写为包相对路径）；禁用 `setRequestPromotedOngoing` 等静态规则已由 `scripts/source-rules.sh` 守门。本文只记 HyperOS 实测机制、原因与用户手动步骤。

## LSPosed 模块与诊断

- LSPosed 模块（`xposed/`）作用域勾选「系统框架」与「系统界面」（仅超级岛需要后者）。
- 重装 APK 会换路径，LSPosed 首次重启可能仍按旧路径加载失败；诊断页未显示「已装上」时再重启一次即可。修改 `xposed/` 代码同样需重启生效。
- 诊断日志标签：`ZetaAppTools`/`ZetaDevAppTools`、`ZetaIsland`/`ZetaDevIsland`。

## 系统应用工具服务放行

- 多数小米系统应用工具服务要求小爱签名权限 `com.aios.osbot.permission.BIND_APP_TOOL`。`xposed/AppToolBindHook.kt` 拦截 `ActivityManagerService.checkComponentPermission` 放行本包绑定；实际请求仍由 root 辅助进程以 system 身份发出。日历、电话、桌面、便签无模块也可用。

## 超级岛（焦点通知）鉴权

- 小米官方焦点通知权限不对侧载开放；Zeta 发普通通知附加 `miui.focus.*`（`core/FocusParam.kt`）。
- 国行 `miui.systemui.plugin` 校验 `SignatureChecker.checkSignatures(packageName)`，未通过则查小米服务器。`xposed/FocusAuthHook.kt` 在 `PluginInstance$PluginFactory.createPluginContext` 加载插件 ClassLoader 后拦截放行本包。
- 通知唯一性：任何时候全应用至多一条活跃对话/保活通知（`ID_STATUS`）；全部结束且无后台保活时才发至多一条普通完成通知（`ID_ALERT`）。

## 用户手动设置步骤

1. LSPosed 管理器启用对应模块（正式版 / 测试版独立），作用域勾选「系统框架」与「系统界面」（仅超级岛需要后者）。
2. 重启手机后确认系统应用工具放行与超级岛鉴权生效。
