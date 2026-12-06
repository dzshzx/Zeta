package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings as AndroidSettings
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PermissionCheck
import com.dzshzx.zeta.core.PermissionDetail
import com.dzshzx.zeta.core.PermissionHealthCore
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.PermissionSnapshot
import com.dzshzx.zeta.core.PermissionStatus
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.i18n.Strings
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

internal data class PermissionItem(
    val id: PermissionId,
    val title: String,
    val summary: String?,
    val value: String,
    val status: PermissionStatus,
    /** 一键授予能经 root 处理它。 */
    val rootFixable: Boolean,
) {
    /** 算进“几项需关注”里。 */
    val needsAttention: Boolean
        get() = status == PermissionStatus.Attention || status == PermissionStatus.Missing
}

/** 权限检查与修复的界面适配层：核心检查与 `RootExec` 修复在 [PermissionHealthCore]，这里负责文案映射与系统设置页跳转。 */
internal object PermissionHealth {
    fun items(
        snapshot: PermissionSnapshot?,
        settings: Settings,
        deviceSettings: DeviceSettingsStore,
        environment: EnvController,
    ): List<PermissionItem> =
        PermissionHealthCore.evaluate(
                snapshot,
                PermissionHealthCore.input(settings, deviceSettings, environment),
            )
            .map(::toItem)

    /** 修不了时去的系统设置页。 */
    fun settingsIntent(context: Context, id: PermissionId): Intent? {
        val pkg = context.packageName
        val details =
            Intent(
                AndroidSettings.ACTION_APPLICATION_DETAILS_SETTINGS,
                Uri.fromParts("package", pkg, null),
            )
        return when (id) {
            PermissionId.Accessibility -> Intent(AndroidSettings.ACTION_ACCESSIBILITY_SETTINGS)
            PermissionId.Battery -> details
            PermissionId.BackgroundStart ->
                Intent("miui.intent.action.APP_PERM_EDITOR").putExtra("extra_pkgname", pkg)
            PermissionId.Notifications ->
                Intent(AndroidSettings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(AndroidSettings.EXTRA_APP_PACKAGE, pkg)
            PermissionId.NotificationHistory -> Intent("android.settings.NOTIFICATION_HISTORY")
            PermissionId.ExactAlarm ->
                Intent(
                    AndroidSettings.ACTION_REQUEST_SCHEDULE_EXACT_ALARM,
                    Uri.fromParts("package", pkg, null),
                )
            PermissionId.AutoStart -> details
            PermissionId.NotificationListener ->
                Intent(AndroidSettings.ACTION_NOTIFICATION_LISTENER_SETTINGS)
            PermissionId.Microphone -> details
            PermissionId.Health ->
                Intent("android.health.connect.action.MANAGE_HEALTH_PERMISSIONS")
                    .putExtra(Intent.EXTRA_PACKAGE_NAME, pkg)
            PermissionId.Root,
            PermissionId.Linux -> null
        }?.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }

    private fun toItem(check: PermissionCheck): PermissionItem {
        val (summary, value) = copyFor(check.detail)
        return PermissionItem(
            id = check.id,
            title = titleFor(check.id),
            summary = summary,
            value = value,
            status = check.status,
            rootFixable = check.rootFixable,
        )
    }

    private fun titleFor(id: PermissionId): String =
        when (id) {
            PermissionId.Root -> Strings.settingsPermRoot()
            PermissionId.Linux -> Strings.settingsTitleLinux()
            PermissionId.Accessibility -> Strings.settingsPermAccessibility()
            PermissionId.Battery -> Strings.settingsPermBattery()
            PermissionId.BackgroundStart -> Strings.settingsPermBackgroundStart()
            PermissionId.Notifications -> Strings.settingsPermNotifications()
            PermissionId.NotificationHistory -> Strings.settingsPermNotificationHistory()
            PermissionId.NotificationListener -> Strings.notifyListenerTitle()
            PermissionId.ExactAlarm -> Strings.settingsPermExactAlarm()
            PermissionId.AutoStart -> Strings.settingsPermAutoStart()
            PermissionId.Microphone -> Strings.settingsPermMicrophone()
            PermissionId.Health -> Strings.settingsPermHealth()
        }

    private fun copyFor(detail: PermissionDetail): Pair<String?, String> =
        when (detail) {
            PermissionDetail.Checking -> null to Strings.commonChecking()
            PermissionDetail.RootReady ->
                Strings.settingsPermRootReadySummary() to Strings.settingsPermGranted()
            PermissionDetail.RootMissing ->
                Strings.settingsPermRootMissingSummary() to Strings.settingsPermNotGranted()
            PermissionDetail.LinuxNeedsRoot ->
                Strings.settingsPermLinuxNeedsRoot() to Strings.settingsPermUnavailable()
            PermissionDetail.LinuxNotInstalled ->
                Strings.settingsPermLinuxInstall() to Strings.commonNotInstalled()
            is PermissionDetail.LinuxSignedOut ->
                Strings.settingsPermLinuxSignIn(Harnesses.shortTitle(detail.harness)) to
                    Strings.settingsAccountsSignedOut()
            is PermissionDetail.LinuxReady ->
                listOfNotNull(
                        detail.user,
                        detail.email,
                        detail.relay?.let(Strings::settingsAccountsRelayEntry),
                    )
                    .joinToString(" · ")
                    .ifBlank { null } to Strings.settingsPermReady()
            else -> deviceCopyFor(detail)
        }

    private fun deviceCopyFor(detail: PermissionDetail): Pair<String?, String> =
        when (detail) {
            PermissionDetail.AccessibilityConnected ->
                Strings.settingsPermA11yReady() to Strings.settingsPermConnected()
            PermissionDetail.AccessibilityPhoneOff ->
                Strings.settingsPermA11yPhoneOff() to Strings.commonNotEnabled()
            PermissionDetail.AccessibilityReconnect ->
                Strings.settingsPermA11yReconnect() to Strings.settingsPermNotConnected()
            PermissionDetail.AccessibilityAutoRoot ->
                Strings.settingsPermA11yAuto() to Strings.commonNotEnabled()
            PermissionDetail.AccessibilityNoRoot ->
                Strings.settingsPermA11yNoRoot() to Strings.commonNotEnabled()
            PermissionDetail.BatteryNotAllowed ->
                Strings.settingsPermBatterySummary() to Strings.commonNotAllowed()
            PermissionDetail.BatteryRestricted ->
                Strings.settingsPermBatteryRestricted() to Strings.settingsPermRestricted()
            PermissionDetail.BatteryReady ->
                Strings.settingsPermBatterySummary() to Strings.commonAllowed()
            PermissionDetail.BackgroundStartReady ->
                Strings.settingsPermBgStartOn() to Strings.commonAllowed()
            PermissionDetail.BackgroundStartSlow ->
                Strings.settingsPermBgStartSlow() to Strings.commonNotAllowed()
            PermissionDetail.BackgroundStartBlocked ->
                Strings.settingsPermBgStartBlocked() to Strings.commonNotAllowed()
            else -> featureCopyFor(detail)
        }

    private fun featureCopyFor(detail: PermissionDetail): Pair<String?, String> =
        when (detail) {
            PermissionDetail.NotificationsNotAllowed ->
                Strings.settingsPermNotificationsSummary() to Strings.commonNotAllowed()
            is PermissionDetail.NotificationsBlockedChannels ->
                Strings.settingsPermNotificationsBlocked(
                    detail.channels.joinToString(Strings.commonListSeparator()),
                ) to Strings.settingsPermPartlyOff()
            PermissionDetail.NotificationsReady ->
                Strings.settingsPermNotificationsSummary() to Strings.commonAllowed()
            PermissionDetail.MicrophoneReady ->
                Strings.settingsPermMicSummary() to Strings.commonAllowed()
            PermissionDetail.MicrophoneNotAllowed ->
                Strings.settingsPermMicSummary() to Strings.commonNotAllowed()
            PermissionDetail.NotificationHistoryOn ->
                Strings.settingsPermHistoryOn() to Strings.commonOn()
            PermissionDetail.NotificationHistoryOff ->
                Strings.settingsPermHistoryOff() to Strings.commonNotEnabled()
            PermissionDetail.HealthReady ->
                Strings.settingsPermHealthOn() to Strings.settingsPermGranted()
            PermissionDetail.HealthNotGranted ->
                Strings.settingsPermHealthOff() to Strings.settingsPermNotGranted()
            PermissionDetail.ExactAlarmReady ->
                Strings.settingsPermExactOn() to Strings.commonAllowed()
            PermissionDetail.ExactAlarmNotAllowed ->
                Strings.settingsPermExactOff() to Strings.commonNotAllowed()
            PermissionDetail.AutoStartReady ->
                Strings.settingsPermAutoStartOn() to Strings.commonAllowed()
            PermissionDetail.AutoStartNotAllowed ->
                Strings.settingsPermAutoStartOff() to Strings.commonNotAllowed()
            PermissionDetail.NotificationListenerReady ->
                Strings.notifyListenerReady() to Strings.commonAllowed()
            PermissionDetail.NotificationListenerNeeded ->
                Strings.notifyListenerNeeded() to Strings.commonNotAllowed()
            PermissionDetail.NotificationListenerIdle ->
                Strings.notifyListenerIdle() to Strings.commonNotAllowed()
            else -> null to Strings.commonChecking()
        }
}

/** 页面显示期间每秒重新读一次本地权限状态：首帧同步读一次，避免延迟插行把列表往下顶； 回到前台（比如从系统设置返回）时立即在后台线程刷新。仅用于单个轻量本地查询，不经 root。 */
@Composable
internal fun <T> rememberPermissionState(read: (Context) -> T): T {
    val app = LocalContext.current.applicationContext
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val currentRead by rememberUpdatedState(read)
    var state by remember(app) { mutableStateOf(currentRead(app)) }
    LaunchedEffect(lifecycle, app) {
        var first = true
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            if (first) {
                first = false
                delay(1_000)
            }
            while (true) {
                state = withContext(Dispatchers.IO) { currentRead(app) }
                delay(1_000)
            }
        }
    }
    return state
}

/** 页面显示期间在后台线程每秒重新读一次完整权限快照（避免主线程首帧执行多项跨进程系统查询）；回到前台时立即刷新。 */
@Composable
internal fun rememberPermissionSnapshot(): PermissionSnapshot? {
    val app = LocalContext.current.applicationContext
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var snapshot by remember(app) { mutableStateOf<PermissionSnapshot?>(null) }
    LaunchedEffect(lifecycle, app) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                snapshot =
                    withContext(Dispatchers.IO) {
                        runCatching { PermissionHealthCore.snapshot(app) }.getOrNull()
                    }
                delay(1_000)
            }
        }
    }
    return snapshot
}
