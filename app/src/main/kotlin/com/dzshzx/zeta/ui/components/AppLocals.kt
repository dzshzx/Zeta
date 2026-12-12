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

val LocalSettings = compositionLocalOf<Settings> { error("未提供 LocalSettings") }

val LocalDeviceSettings =
    compositionLocalOf<DeviceSettingsStore> { error("未提供 LocalDeviceSettings") }

val LocalConversations = compositionLocalOf<ConversationStore> { error("未提供 LocalConversations") }

val LocalSessionList = compositionLocalOf<SessionList> { error("未提供 LocalSessionList") }

val LocalDrafts = compositionLocalOf<ComposerDrafts> { error("未提供 LocalDrafts") }

val LocalPrompts = compositionLocalOf<SavedPromptStore> { error("未提供 LocalPrompts") }

val LocalAccounts = compositionLocalOf<AccountsStore> { error("未提供 LocalAccounts") }

val LocalPlatform = compositionLocalOf<PlatformCoordinator> { error("未提供 LocalPlatform") }

val LocalOptionalPlatform = compositionLocalOf<PlatformCoordinator?> { null }

val LocalAutoLoadRemoteImages = compositionLocalOf { false }

val LocalWrapLines = compositionLocalOf { true }

val LocalSetWrapLines =
    compositionLocalOf<(Boolean) -> Unit> {
        { error("未提供 LocalSetWrapLines：界面入口要包 ZetaWindowRoot，组件测试要自己提供") }
    }

/** 唯一统一中枢桥接（在未装配桥接的纯离线单元测试中可为 null）。 */
val LocalHubBridge = compositionLocalOf<HubBridge?> { null }

val LocalSsh = compositionLocalOf<SshBridge> { error("未提供 LocalSsh") }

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
        LocalHubBridge provides runtime.host.hubBridge,
        LocalSsh provides runtime.host.ssh,
        *extra,
        content = content,
    )
}
