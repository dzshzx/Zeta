# 数字助理、语音输入、LSPosed 与 HyperOS 超级岛

Android 侧实现均在 `app/src/main/kotlin/com/dzshzx/zeta/` 下（`assistant/`、`ui/voice/`、`core/voice/`、`core/FocusParam.kt`、`xposed/`，下文简写为包相对路径），云端转写中枢在仓根 `hub/speech/`；禁用 `setRequestPromotedOngoing` 与助理硬编码色值等静态规则已由 `scripts/source-rules.sh` 守门。本文只记语音输入的约束、HyperOS 实测机制、原因与用户手动步骤。

## 语音输入

聊天输入栏和助理浮窗共用 `ui/voice/Talk`：轻点听写，按住说话、松手发送、移开取消。听写的文字在聊天里进草稿，在浮窗里说完就发。识别由 `core/voice/VoiceInput` 按设置挑：默认是手机自带的 `SpeechInput`；选了云端是 `CloudSpeech`，手机录音，经中枢 `hub/speech` 送出去。

- **云端有三条路**：阿里云百炼的实时识别（`hub/speech/dashscope.go`，WebSocket，边说边出字）、OpenAI 兼容的转写接口（`hub/speech/openai.go`，说完传整段）和 DeepSeek 转写接口（`hub/speech/deepseek.go`，说完编码为 Ogg Opus 后上传）。百炼文档现在只列工作空间专属地址，默认值仍为旧通用地址；连不上时可在设置里改填工作空间专属地址。
- **密钥**：配置连同密钥整份用单独的 Keystore 密钥加密存在 `files/voice_input/`，排除在云备份和换机迁移之外，不进设置备份；出错信息里去掉密钥，读配置失败只记异常的类名。
- **地址**：只收 `https`、`wss`；写成 IP 的内网和回环地址，用户打开开关后可以不加密。转写接口不跟随跳转，免得把录音和密钥交给别处。
- **费用**：一场最多 3 分钟（`hub/speech/speech.go` `MaxDuration`；DeepSeek 单次上限 2 分钟，`hub/speech/deepseek.go` `DeepSeekMaxDuration`），一直没人声 12 秒就停（`MaxSilence`）；每天的时长上限在设置里选，另限 300 场（`core/voice/SpeechUsage.kt` `MAX_SESSIONS`）；连续失败 3 次后歇 10 分钟（`MAX_FAILURES` / `REST_MS`）。到了上限或在歇着时用手机自带的识别。
- **停麦**：切走、锁屏、来电或别的应用要用声音时停下并丢掉这一场。没松手就自己停了的只进草稿，不替用户发送。开始录音前停掉朗读，录音时不自动朗读。
- **`ZetaRecognitionService` 不走 `VoiceInput`**：它是给别的应用用的系统识别服务，接上就会让别的应用花用户的钱。
- **授权框**：浮窗要麦克风权限时系统的权限框会盖住它，这时停止不关浮窗（`AssistantActivity.askingMic`）。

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
- 小米原识别服务（`com.xiaomi.mibrain.speech/.asr.AsrService`）无 `android.speech` 元数据不能当默认；Zeta 在 `ZetaVoiceInteractionService.onReady`（`assistant/ZetaVoiceInteraction.kt`）用 root 将 `voice_recognition_service` 设为本包 `ZetaRecognitionService` 并代理给下游（`SpeechBackend.choose`，`core/voice/SpeechInput.kt`，跳过 Zeta 正式/测试两包防循环）。

## 用户手动设置步骤

1. 系统设置 › 默认应用 › 数字助理，选对应包（正式版 / 测试版独立）。
2. LSPosed 管理器启用对应模块，作用域勾选「系统框架」与「系统界面」（仅超级岛需要后者）。
3. 重启手机，在 设置 › 关于 › 诊断 › 数字助理 确认「系统语音识别」为本包且「长按电源键接管」为「已装上」。
