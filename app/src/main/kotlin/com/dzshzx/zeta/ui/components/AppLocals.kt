package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ProvidedValue
import androidx.compose.runtime.compositionLocalOf
import com.dzshzx.zeta.core.AccountsStore
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.SavedPromptStore
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.ssh.SshBridge

/** 本机应用设置（SharedPreferences）。 */
val LocalSettings = compositionLocalOf<Settings> { error("未提供 LocalSettings") }

/** 独立设备与设置缓存模块。 */
val LocalDeviceSettings =
    compositionLocalOf<DeviceSettingsStore> { error("未提供 LocalDeviceSettings") }

/** 独立对话管理模块。 */
val LocalConversations = compositionLocalOf<ConversationStore> { error("未提供 LocalConversations") }

/** 侧栏会话列表模块。 */
val LocalSessionList = compositionLocalOf<SessionList> { error("未提供 LocalSessionList") }

/** 各对话未发出草稿模块。 */
val LocalDrafts = compositionLocalOf<ComposerDrafts> { error("未提供 LocalDrafts") }

/** 常用指令库模块。 */
val LocalPrompts = compositionLocalOf<SavedPromptStore> { error("未提供 LocalPrompts") }

/** 独立账号与订阅额度仓库模块。 */
val LocalAccounts = compositionLocalOf<AccountsStore> { error("未提供 LocalAccounts") }

/** Android 平台协调模块（本机 Debian、手机工具、超级岛、定时任务）。 */
val LocalPlatform = compositionLocalOf<PlatformCoordinator> { error("未提供 LocalPlatform") }

/** 可选 Android 平台协调模块（供纯组件/无运行时截图读取图片缓存与本地 shell）。 */
val LocalOptionalPlatform = compositionLocalOf<PlatformCoordinator?> { null }

/** 是否自动加载回答中的网络图片（未提供完整运行时时默认 false，由用户点按确认）。 */
val LocalAutoLoadRemoteImages = compositionLocalOf { false }

/** 代码块、改动对比与等宽文本框是否自动折行（全局设置，默认 true）。 */
val LocalWrapLines = compositionLocalOf { true }

/** 修改全局自动折行设置；快捷折行按钮直接调用，写回中枢设置并同步所有视图。 */
val LocalSetWrapLines = compositionLocalOf<(Boolean) -> Unit> { {} }

/** 唯一统一中枢桥接（在未装配桥接的纯离线单元测试中可为 null）。 */
val LocalHubBridge = compositionLocalOf<HubBridge?> { null }

/** SSH 密钥库与主机探测入口。 */
val LocalSsh = compositionLocalOf<SshBridge> { error("未提供 LocalSsh") }

/** 在完整应用壳（如 `MainActivity`）顶层一次性向 Compose 树提供各独立细粒度模块。 */
@Composable
fun ProvideAppModules(
    runtime: ZetaRuntime,
    vararg extra: ProvidedValue<*>,
    content: @Composable () -> Unit,
) {
    CompositionLocalProvider(
        LocalSettings provides runtime.settings,
        LocalDeviceSettings provides runtime.deviceSettings,
        LocalConversations provides runtime.conversations,
        LocalSessionList provides runtime.sessionList,
        LocalDrafts provides runtime.drafts,
        LocalPrompts provides runtime.prompts,
        LocalAccounts provides runtime.accounts,
        LocalPlatform provides runtime.platform,
        LocalOptionalPlatform provides runtime.platform,
        LocalAutoLoadRemoteImages provides runtime.deviceSettings.autoLoadRemoteImages,
        LocalWrapLines provides runtime.deviceSettings.wrapLines,
        LocalSetWrapLines provides runtime.deviceSettings::setWrapLines,
        LocalHubBridge provides runtime.host.hubBridge,
        LocalSsh provides runtime.host.ssh,
        *extra,
        content = content,
    )
}
