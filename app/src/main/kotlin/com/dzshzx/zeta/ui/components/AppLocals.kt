package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ProvidedValue
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.remember
import com.dzshzx.zeta.core.AccountsStore
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.SavedPromptStore
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ThinkingTranslationStore
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.ssh.SshBridge

val LocalSettings = compositionLocalOf<Settings> { error("未提供 LocalSettings") }

private val LocalDeviceSettingsOrNull = compositionLocalOf<DeviceSettingsStore?> { null }

/** 设备设置单一真源访问入口：必选调用方经 [current] 取非空实例，显示偏好辅助方法从同一底层 Local 读取。 */
object LocalDeviceSettings {
    val current: DeviceSettingsStore
        @Composable
        @ReadOnlyComposable
        get() = LocalDeviceSettingsOrNull.current ?: error("未提供 LocalDeviceSettings")

    infix fun provides(value: DeviceSettingsStore): ProvidedValue<DeviceSettingsStore?> =
        LocalDeviceSettingsOrNull provides value
}

val LocalConversations = compositionLocalOf<ConversationStore> { error("未提供 LocalConversations") }

val LocalSessionList = compositionLocalOf<SessionList> { error("未提供 LocalSessionList") }

val LocalDrafts = compositionLocalOf<ComposerDrafts> { error("未提供 LocalDrafts") }

val LocalPrompts = compositionLocalOf<SavedPromptStore> { error("未提供 LocalPrompts") }

val LocalAccounts = compositionLocalOf<AccountsStore> { error("未提供 LocalAccounts") }

val LocalPlatform = compositionLocalOf<PlatformCoordinator> { error("未提供 LocalPlatform") }

internal val LocalSchedules =
    compositionLocalOf<ScheduleStore> { ZetaRuntime.ifCreated()?.schedules ?: ScheduleStore() }

internal val LocalNotifyRules =
    compositionLocalOf<NotifyRuleStore> {
        ZetaRuntime.ifCreated()?.notifyRules ?: NotifyRuleStore()
    }

/** 唯一统一中枢桥接（在未装配桥接的纯离线单元测试中可为 null）。 */
val LocalHubBridge = compositionLocalOf<HubBridge?> { null }

/** 思维链展开懒翻译的长生命周期有界状态容器（未装配 runtime 的孤立预览中为 null）。 */
val LocalThinkingTranslations = compositionLocalOf<ThinkingTranslationStore?> { null }

val LocalSsh = compositionLocalOf<SshBridge> { error("未提供 LocalSsh") }

/** 从唯一真源 [DeviceSettingsStore.coreSettings] 读取指定主机的核心配置；孤立预览或未同步时返回 null。 */
@Composable
@ReadOnlyComposable
internal fun rememberHostCoreSettings(backend: String): HubDeviceCoreSettings? =
    if (backend.isEmpty()) null else LocalDeviceSettingsOrNull.current?.coreSettings(backend)

/** 从唯一真源 [DeviceSettingsStore.autoLoadRemoteImages] 读取自动加载网络图片开关；未挂载设备设置的孤立预览退回 false。 */
@Composable
@ReadOnlyComposable
fun rememberAutoLoadRemoteImages(): Boolean =
    LocalDeviceSettingsOrNull.current?.autoLoadRemoteImages ?: false

/** 从唯一真源 [DeviceSettingsStore.wrapLines] 读取全局自动折行开关；未挂载设备设置的孤立预览退回 true。 */
@Composable
@ReadOnlyComposable
fun rememberWrapLines(): Boolean = LocalDeviceSettingsOrNull.current?.wrapLines ?: true

/** 返回直接写回唯一真源 [DeviceSettingsStore.setWrapLines] 的回调；未挂载设备设置的孤立预览为空操作。 */
@Composable
fun rememberSetWrapLines(): (Boolean) -> Unit {
    val deviceSettings = LocalDeviceSettingsOrNull.current
    return remember(deviceSettings) { { enabled -> deviceSettings?.setWrapLines(enabled) } }
}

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
        LocalSchedules provides runtime.schedules,
        LocalNotifyRules provides runtime.notifyRules,
        LocalHubBridge provides runtime.host.hubBridge,
        LocalThinkingTranslations provides runtime.thinkingTranslations,
        LocalSsh provides runtime.host.ssh,
        *extra,
        content = content,
    )
}
