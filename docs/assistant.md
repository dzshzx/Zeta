# 数字助理、LSPosed 与 HyperOS 超级岛

浮窗与服务实现见 `app/src/main/kotlin/com/dzshzx/zeta/assistant/` 与 `xposed/`；禁用 `setRequestPromotedOngoing` 已由 `scripts/source-rules.sh` 守门。本文只记 HyperOS 实测机制、原因与用户手动步骤。

## HyperOS 长按电源键与 LSPosed 模块

- HyperOS 长按电源键由 `system_server` 直接拉起小爱，不看默认数字助理。LSPosed 模块（`xposed/`，作用域「系统框架」与「系统界面」）拦截 `ShortCutActionsUtils.triggerFunction`（HyperOS 4 有 4/5 参数两重载，4 参数转调 5 参数，有 5 参数只拦它），仅在默认助理是本包且未锁屏时消费并调 `showSessionForActiveService`。
- 重装 APK 会换路径，LSPosed 首次重启可能仍按旧路径加载失败；诊断页未显示「已装上」时再重启一次即可。修改 `xposed/` 代码同样需重启生效。
- 诊断日志标签：`ZetaPowerKey`/`ZetaDevPowerKey`、`ZetaAppTools`/`ZetaDevAppTools`、`ZetaIsland`/`ZetaDevIsland`。

## 系统应用工具服务放行

- 多数小米系统应用工具服务要求小爱签名权限 `com.aios.osbot.permission.BIND_APP_TOOL`。`xposed/AppToolBindHook.kt` 拦截 `ActivityManagerService.checkComponentPermission` 放行本包绑定；实际请求仍由 root 辅助进程以 system 身份发出。日历、电话、桌面、便签无模块也可用。

## 超级岛（焦点通知）鉴权

- 小米官方焦点通知权限不对侧载开放；Zeta 发普通通知附加 `miui.focus.*`（`core/FocusParam.kt`）。
- 国行 `miui.systemui.plugin` 校验 `SignatureChecker.checkSignatures(packageName)`，未通过则查小米服务器。`xposed/FocusAuthHook.kt` 在 `PluginInstance$PluginFactory.createPluginContext` 加载插件 ClassLoader 后拦截放行本包。
- 通知唯一性：任何时候全应用至多一条活跃对话/保活通知（`ID_STATUS`）；全部结束且无后台保活时才发至多一条普通完成通知（`ID_ALERT`）。

## 开机保持默认助理

- 系统设置选默认助理时不改 `voice_recognition_service`。Android 16 开机时（`VoiceInteractionManagerService.initForUser`）若默认识别服务为空或非 `selectableAsDefault`，会重置默认助理。
- 小米原识别服务（`com.xiaomi.mibrain.speech/.asr.AsrService`）无 `android.speech` 元数据不能当默认；Zeta 在 `ZetaVoiceInteractionService.onReady` 用 root 将 `voice_recognition_service` 设为本包 `ZetaRecognitionService` 并代理给下游（`SpeechBackend.choose` 跳过 Zeta 正式/测试两包防循环）。

## 用户手动设置步骤

1. 系统设置 › 默认应用 › 数字助理，选对应包（正式版 / 测试版独立）。
2. LSPosed 管理器启用对应模块，作用域勾选「系统框架」与「系统界面」（仅超级岛需要后者）。
3. 重启手机，在 设置 › 诊断 › 数字助理 确认「系统语音识别」为本包且「长按电源键接管」为「已装上」。
