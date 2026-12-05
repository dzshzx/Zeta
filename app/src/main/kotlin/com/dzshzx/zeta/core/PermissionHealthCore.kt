package com.dzshzx.zeta.core

import android.Manifest
import android.app.ActivityManager
import android.app.AppOpsManager
import android.app.NotificationManager
import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import android.os.PowerManager
import android.os.Process
import android.provider.Settings
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.notify.ZetaNotificationListener
import com.dzshzx.zeta.core.schedule.ScheduleAlarms
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.tools.HealthReader
import com.dzshzx.zeta.phone.tools.HealthSummary
import com.dzshzx.zeta.phone.tools.PersonalTools

/** 权限页上的一项。 */
enum class PermissionId {
    Root,
    Linux,
    Accessibility,
    Battery,
    BackgroundStart,
    Notifications,
    NotificationHistory,
    NotificationListener,
    ExactAlarm,
    AutoStart,
    Microphone,
    Health,
}

/** Ready 正常；Attention 能用但有问题；Missing 缺了会影响使用；Idle 没开但现在用不到；Checking 还在检查。 */
enum class PermissionStatus {
    Ready,
    Attention,
    Missing,
    Idle,
    Checking,
}

/** 不经 root 就能读到的那些状态。 */
data class PermissionSnapshot(
    val accessibilityListed: Boolean,
    val accessibilityConnected: Boolean,
    val ignoringBatteryOptimizations: Boolean,
    val backgroundRestricted: Boolean,
    val notificationsGranted: Boolean,
    val blockedChannels: List<String>,
    /** 系统的通知历史开没开；读不到时是 null。 */
    val notificationHistory: Boolean? = null,
    /** MIUI 的“后台弹出界面”给没给；不是 MIUI、读不到时是 null（不列这一项）。 */
    val backgroundStart: Boolean? = null,
    /** 能排精确闹钟（定时任务到点准时）。 */
    val exactAlarms: Boolean = false,
    /** HyperOS / MIUI 的“自启动”；不是小米系统或读不到时是 null。 */
    val autoStart: Boolean? = null,
    /** 有通知使用权（通知触发的任务用）。 */
    val notificationListener: Boolean = false,
    /** 有麦克风权限（按住说话用）。 */
    val microphone: Boolean = false,
    /** 健康连接的读权限都给了；这台手机没有健康连接时是 null（不列这一项）。 */
    val health: Boolean? = null,
)

/** 权限评估所需的非系统快照输入（便于纯 JVM 单元测试）。 */
data class PermissionEvalInput(
    val setup: SetupState,
    val phoneTools: Boolean,
    val hasEnabledSchedules: Boolean,
    val hasEnabledNotifyRules: Boolean,
    val defaultHarness: String = Harnesses.DEFAULT,
    val accountLoggedIn: Boolean? = null,
    val user: String? = null,
    val accountEmail: String? = null,
    val accountRelay: String? = null,
)

/** 单项权限评估后的细分状态，由界面层映射成标题、摘要与状态值。 */
sealed interface PermissionDetail {
    data object Checking : PermissionDetail

    data object RootReady : PermissionDetail

    data object RootMissing : PermissionDetail

    data object LinuxNeedsRoot : PermissionDetail

    data object LinuxNotInstalled : PermissionDetail

    data class LinuxSignedOut(val harness: String) : PermissionDetail

    data class LinuxReady(val user: String?, val email: String?, val relay: String?) :
        PermissionDetail

    data object AccessibilityConnected : PermissionDetail

    data object AccessibilityPhoneOff : PermissionDetail

    data object AccessibilityReconnect : PermissionDetail

    data object AccessibilityAutoRoot : PermissionDetail

    data object AccessibilityNoRoot : PermissionDetail

    data object BatteryNotAllowed : PermissionDetail

    data object BatteryRestricted : PermissionDetail

    data object BatteryReady : PermissionDetail

    data object BackgroundStartReady : PermissionDetail

    data object BackgroundStartSlow : PermissionDetail

    data object BackgroundStartBlocked : PermissionDetail

    data object NotificationsNotAllowed : PermissionDetail

    data class NotificationsBlockedChannels(val channels: List<String>) : PermissionDetail

    data object NotificationsReady : PermissionDetail

    data object MicrophoneReady : PermissionDetail

    data object MicrophoneNotAllowed : PermissionDetail

    data object NotificationHistoryOn : PermissionDetail

    data object NotificationHistoryOff : PermissionDetail

    data object HealthReady : PermissionDetail

    data object HealthNotGranted : PermissionDetail

    data object ExactAlarmReady : PermissionDetail

    data object ExactAlarmNotAllowed : PermissionDetail

    data object AutoStartReady : PermissionDetail

    data object AutoStartNotAllowed : PermissionDetail

    data object NotificationListenerReady : PermissionDetail

    data object NotificationListenerNeeded : PermissionDetail

    data object NotificationListenerIdle : PermissionDetail
}

/** 权限评估结果（不含界面文案）。 */
data class PermissionCheck(
    val id: PermissionId,
    val status: PermissionStatus,
    val rootFixable: Boolean,
    val detail: PermissionDetail,
)

/** 单项权限经 root 修复时执行的脚本与位置参数（`$2`, `$3`, …）。 */
data class RootFixSpec(val script: String, val args: List<String>)

/**
 * 权限检查与经 root 修复的核心编排。
 *
 * 评估逻辑与修复脚本规格保持纯 JVM 可测；Android 系统查询与 `RootExec` 调用集中在此，界面层只负责文案映射与展示。
 */
object PermissionHealthCore {
    /** HyperOS / MIUI 自启动的 appop。没有它时开机广播和闹钟都拉不起没在运行的 Zeta。 */
    const val MIUI_AUTO_START = 10008

    fun snapshot(context: Context): PermissionSnapshot {
        val packageName = context.packageName
        val power = context.getSystemService(PowerManager::class.java)
        val activity = context.getSystemService(ActivityManager::class.java)
        val notifications = context.getSystemService(NotificationManager::class.java)
        val service = ComponentName.unflattenFromString(AccessibilityGuard.SERVICE)
        val listed = runCatching {
            Settings.Secure.getString(
                    context.contentResolver,
                    Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES,
                )
                .orEmpty()
                .split(':')
                .any { ComponentName.unflattenFromString(it.trim()) == service }
        }
            .getOrDefault(false)
        val granted =
            context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) ==
                PackageManager.PERMISSION_GRANTED &&
                notifications?.areNotificationsEnabled() != false
        val blocked =
            listOf(Notifier.CHANNEL_SERVICE, Notifier.CHANNEL_ALERT).mapNotNull { id ->
                notifications
                    ?.getNotificationChannel(id)
                    ?.takeIf { it.importance == NotificationManager.IMPORTANCE_NONE }
                    ?.name
                    ?.toString()
            }
        return PermissionSnapshot(
            accessibilityListed = listed,
            accessibilityConnected = AccessibilityGuard.connected,
            ignoringBatteryOptimizations =
                power?.isIgnoringBatteryOptimizations(packageName) == true,
            backgroundRestricted = activity?.isBackgroundRestricted == true,
            notificationsGranted = granted,
            blockedChannels = blocked,
            notificationHistory = PersonalTools.notificationHistoryEnabled(context),
            backgroundStart = BackgroundStart.allowed(context),
            exactAlarms = ScheduleAlarms.exact(context),
            autoStart = miuiAutoStart(context),
            notificationListener = ZetaNotificationListener.granted(context),
            microphone =
                context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) ==
                    PackageManager.PERMISSION_GRANTED,
            health =
                if (HealthReader.available(context))
                    HealthReader.granted(context).containsAll(HealthSummary.PERMISSIONS)
                else null,
        )
    }

    /** 读小米系统自己的那项 appop（隐藏接口，经反射）；别的系统上这一项不存在，返回 null。 */
    private fun miuiAutoStart(context: Context): Boolean? = runCatching {
        val ops = context.getSystemService(AppOpsManager::class.java)
        val check =
            AppOpsManager::class
                .java
                .getMethod(
                    "checkOpNoThrow",
                    Int::class.javaPrimitiveType,
                    Int::class.javaPrimitiveType,
                    String::class.java,
                )
        check.invoke(ops, MIUI_AUTO_START, Process.myUid(), context.packageName) as Int ==
            AppOpsManager.MODE_ALLOWED
    }
        .getOrNull()

    fun input(hub: ConversationHub): PermissionEvalInput {
        val harness = hub.defaultHarness(Backends.LOCAL)
        val account = hub.environment.account(harness)
        return PermissionEvalInput(
            setup = hub.environment.setup,
            phoneTools = hub.settings.phoneTools,
            hasEnabledSchedules = ScheduleStore.observed.any { it.enabled },
            hasEnabledNotifyRules = NotifyRuleStore.observed.any { it.enabled },
            defaultHarness = harness,
            accountLoggedIn = account?.loggedIn,
            user = hub.settings.env?.user,
            accountEmail = account?.email,
            accountRelay = account?.relay,
        )
    }

    /** 评估全部 12 项权限的状态、是否可经 root 修复与细分状态。顺序先常用后少用。 */
    fun evaluate(snapshot: PermissionSnapshot?, input: PermissionEvalInput): List<PermissionCheck> {
        val root: Boolean? =
            when (input.setup) {
                SetupState.Checking -> null
                SetupState.NoRoot -> false
                else -> true
            }
        return listOfNotNull(
            evalRoot(root),
            evalLinux(input),
            evalAccessibility(snapshot, input.phoneTools, root),
            evalBattery(snapshot, root),
            evalBackgroundStart(snapshot, root),
            evalNotifications(snapshot, root),
            evalMicrophone(snapshot, root),
            evalNotificationHistory(snapshot, root),
            evalHealth(snapshot, root),
        ) +
            evalSchedules(snapshot, input.hasEnabledSchedules, root) +
            evalNotificationListener(snapshot, input.hasEnabledNotifyRules, root)
    }

    private fun evalRoot(root: Boolean?): PermissionCheck =
        when (root) {
            null ->
                PermissionCheck(
                    PermissionId.Root,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                )
            true ->
                PermissionCheck(
                    PermissionId.Root,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.RootReady,
                )
            false ->
                PermissionCheck(
                    PermissionId.Root,
                    PermissionStatus.Missing,
                    false,
                    PermissionDetail.RootMissing,
                )
        }

    private fun evalLinux(input: PermissionEvalInput): PermissionCheck =
        when (input.setup) {
            SetupState.Checking ->
                PermissionCheck(
                    PermissionId.Linux,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                )
            SetupState.NoRoot ->
                PermissionCheck(
                    PermissionId.Linux,
                    PermissionStatus.Idle,
                    false,
                    PermissionDetail.LinuxNeedsRoot,
                )
            SetupState.NoEnvironment ->
                PermissionCheck(
                    PermissionId.Linux,
                    PermissionStatus.Missing,
                    false,
                    PermissionDetail.LinuxNotInstalled,
                )
            SetupState.Ready ->
                if (input.accountLoggedIn == false) {
                    PermissionCheck(
                        PermissionId.Linux,
                        PermissionStatus.Attention,
                        false,
                        PermissionDetail.LinuxSignedOut(input.defaultHarness),
                    )
                } else {
                    PermissionCheck(
                        PermissionId.Linux,
                        PermissionStatus.Ready,
                        false,
                        PermissionDetail.LinuxReady(
                            input.user,
                            input.accountEmail,
                            input.accountRelay,
                        ),
                    )
                }
        }

    private fun evalAccessibility(
        snapshot: PermissionSnapshot?,
        phoneTools: Boolean,
        root: Boolean?,
    ): PermissionCheck =
        when {
            snapshot == null ->
                PermissionCheck(
                    PermissionId.Accessibility,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                )
            snapshot.accessibilityConnected ->
                PermissionCheck(
                    PermissionId.Accessibility,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.AccessibilityConnected,
                )
            !phoneTools ->
                PermissionCheck(
                    PermissionId.Accessibility,
                    PermissionStatus.Idle,
                    false,
                    PermissionDetail.AccessibilityPhoneOff,
                )
            snapshot.accessibilityListed ->
                PermissionCheck(
                    PermissionId.Accessibility,
                    PermissionStatus.Attention,
                    root == true,
                    PermissionDetail.AccessibilityReconnect,
                )
            root == true ->
                PermissionCheck(
                    PermissionId.Accessibility,
                    PermissionStatus.Idle,
                    true,
                    PermissionDetail.AccessibilityAutoRoot,
                )
            else ->
                PermissionCheck(
                    PermissionId.Accessibility,
                    PermissionStatus.Missing,
                    false,
                    PermissionDetail.AccessibilityNoRoot,
                )
        }

    private fun evalBattery(snapshot: PermissionSnapshot?, root: Boolean?): PermissionCheck =
        when {
            snapshot == null ->
                PermissionCheck(
                    PermissionId.Battery,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                )
            !snapshot.ignoringBatteryOptimizations ->
                PermissionCheck(
                    PermissionId.Battery,
                    PermissionStatus.Missing,
                    root == true,
                    PermissionDetail.BatteryNotAllowed,
                )
            snapshot.backgroundRestricted ->
                PermissionCheck(
                    PermissionId.Battery,
                    PermissionStatus.Attention,
                    root == true,
                    PermissionDetail.BatteryRestricted,
                )
            else ->
                PermissionCheck(
                    PermissionId.Battery,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.BatteryReady,
                )
        }

    private fun evalBackgroundStart(
        snapshot: PermissionSnapshot?,
        root: Boolean?,
    ): PermissionCheck? =
        when (snapshot?.backgroundStart) {
            null ->
                if (snapshot == null)
                    PermissionCheck(
                        PermissionId.BackgroundStart,
                        PermissionStatus.Checking,
                        false,
                        PermissionDetail.Checking,
                    )
                else null
            true ->
                PermissionCheck(
                    PermissionId.BackgroundStart,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.BackgroundStartReady,
                )
            false ->
                PermissionCheck(
                    PermissionId.BackgroundStart,
                    if (root == true) PermissionStatus.Attention else PermissionStatus.Missing,
                    root == true,
                    if (root == true) PermissionDetail.BackgroundStartSlow
                    else PermissionDetail.BackgroundStartBlocked,
                )
        }

    private fun evalNotifications(snapshot: PermissionSnapshot?, root: Boolean?): PermissionCheck =
        when {
            snapshot == null ->
                PermissionCheck(
                    PermissionId.Notifications,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                )
            !snapshot.notificationsGranted ->
                PermissionCheck(
                    PermissionId.Notifications,
                    PermissionStatus.Missing,
                    root == true,
                    PermissionDetail.NotificationsNotAllowed,
                )
            snapshot.blockedChannels.isNotEmpty() ->
                PermissionCheck(
                    PermissionId.Notifications,
                    PermissionStatus.Attention,
                    false,
                    PermissionDetail.NotificationsBlockedChannels(snapshot.blockedChannels),
                )
            else ->
                PermissionCheck(
                    PermissionId.Notifications,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.NotificationsReady,
                )
        }

    private fun evalMicrophone(snapshot: PermissionSnapshot?, root: Boolean?): PermissionCheck =
        when {
            snapshot == null ->
                PermissionCheck(
                    PermissionId.Microphone,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                )
            snapshot.microphone ->
                PermissionCheck(
                    PermissionId.Microphone,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.MicrophoneReady,
                )
            else ->
                PermissionCheck(
                    PermissionId.Microphone,
                    PermissionStatus.Idle,
                    root == true,
                    PermissionDetail.MicrophoneNotAllowed,
                )
        }

    private fun evalNotificationHistory(
        snapshot: PermissionSnapshot?,
        root: Boolean?,
    ): PermissionCheck =
        when {
            snapshot == null ->
                PermissionCheck(
                    PermissionId.NotificationHistory,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                )
            snapshot.notificationHistory == true ->
                PermissionCheck(
                    PermissionId.NotificationHistory,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.NotificationHistoryOn,
                )
            else ->
                PermissionCheck(
                    PermissionId.NotificationHistory,
                    PermissionStatus.Idle,
                    root == true,
                    PermissionDetail.NotificationHistoryOff,
                )
        }

    private fun evalHealth(snapshot: PermissionSnapshot?, root: Boolean?): PermissionCheck? =
        when (snapshot?.health) {
            null ->
                if (snapshot == null)
                    PermissionCheck(
                        PermissionId.Health,
                        PermissionStatus.Checking,
                        false,
                        PermissionDetail.Checking,
                    )
                else null
            true ->
                PermissionCheck(
                    PermissionId.Health,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.HealthReady,
                )
            false ->
                PermissionCheck(
                    PermissionId.Health,
                    PermissionStatus.Idle,
                    root == true,
                    PermissionDetail.HealthNotGranted,
                )
        }

    private fun evalSchedules(
        snapshot: PermissionSnapshot?,
        needed: Boolean,
        root: Boolean?,
    ): List<PermissionCheck> {
        val missing = if (needed) PermissionStatus.Missing else PermissionStatus.Idle
        if (snapshot == null) {
            return listOf(
                PermissionCheck(
                    PermissionId.ExactAlarm,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                ),
            )
        }
        val exact =
            if (snapshot.exactAlarms) {
                PermissionCheck(
                    PermissionId.ExactAlarm,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.ExactAlarmReady,
                )
            } else {
                PermissionCheck(
                    PermissionId.ExactAlarm,
                    missing,
                    root == true,
                    PermissionDetail.ExactAlarmNotAllowed,
                )
            }
        val autoStart =
            when (snapshot.autoStart) {
                null -> null
                true ->
                    PermissionCheck(
                        PermissionId.AutoStart,
                        PermissionStatus.Ready,
                        false,
                        PermissionDetail.AutoStartReady,
                    )
                false ->
                    PermissionCheck(
                        PermissionId.AutoStart,
                        missing,
                        root == true,
                        PermissionDetail.AutoStartNotAllowed,
                    )
            }
        return listOfNotNull(exact, autoStart)
    }

    private fun evalNotificationListener(
        snapshot: PermissionSnapshot?,
        needed: Boolean,
        root: Boolean?,
    ): PermissionCheck =
        when {
            snapshot == null ->
                PermissionCheck(
                    PermissionId.NotificationListener,
                    PermissionStatus.Checking,
                    false,
                    PermissionDetail.Checking,
                )
            snapshot.notificationListener ->
                PermissionCheck(
                    PermissionId.NotificationListener,
                    PermissionStatus.Ready,
                    false,
                    PermissionDetail.NotificationListenerReady,
                )
            needed ->
                PermissionCheck(
                    PermissionId.NotificationListener,
                    PermissionStatus.Missing,
                    root == true,
                    PermissionDetail.NotificationListenerNeeded,
                )
            else ->
                PermissionCheck(
                    PermissionId.NotificationListener,
                    PermissionStatus.Idle,
                    false,
                    PermissionDetail.NotificationListenerIdle,
                )
        }

    /** 经 root 修复 [id] 时要跑的 shell 脚本与参数；不支持经 root 修复的项返回 null。 */
    fun fixScript(id: PermissionId, packageName: String, userId: String): RootFixSpec? =
        when (id) {
            PermissionId.Accessibility ->
                RootFixSpec(
                    "cmd appops set --user \"\$3\" \"\$2\" ACCESS_RESTRICTED_SETTINGS allow",
                    listOf(packageName, userId),
                )
            PermissionId.Battery ->
                RootFixSpec(
                    "cmd deviceidle whitelist +\"\$2\" >/dev/null; " +
                        "cmd appops set --user \"\$3\" \"\$2\" RUN_ANY_IN_BACKGROUND allow",
                    listOf(packageName, userId),
                )
            PermissionId.BackgroundStart ->
                RootFixSpec(BackgroundStart.GRANT_SCRIPT, listOf(packageName, userId))
            PermissionId.Notifications ->
                RootFixSpec(
                    "pm grant --user \"\$3\" \"\$2\" android.permission.POST_NOTIFICATIONS && " +
                        "pm clear-permission-flags --user \"\$3\" \"\$2\" " +
                        "android.permission.POST_NOTIFICATIONS user-fixed",
                    listOf(packageName, userId),
                )
            PermissionId.NotificationHistory ->
                RootFixSpec(
                    "settings put --user \"\$3\" secure \"\$2\" 1",
                    listOf(PersonalTools.NOTIFICATION_HISTORY_KEY, userId),
                )
            PermissionId.ExactAlarm ->
                RootFixSpec(
                    "cmd appops set --user \"\$3\" \"\$2\" SCHEDULE_EXACT_ALARM allow",
                    listOf(packageName, userId),
                )
            PermissionId.AutoStart ->
                RootFixSpec(
                    "appops set --user \"\$3\" \"\$2\" $MIUI_AUTO_START allow",
                    listOf(packageName, userId),
                )
            PermissionId.NotificationListener ->
                RootFixSpec(
                    ZetaNotificationListener.GRANT_SCRIPT,
                    listOf(ZetaNotificationListener.COMPONENT, userId),
                )
            PermissionId.Microphone ->
                RootFixSpec(
                    "pm grant --user \"\$3\" \"\$2\" android.permission.RECORD_AUDIO && " +
                        "pm clear-permission-flags --user \"\$3\" \"\$2\" " +
                        "android.permission.RECORD_AUDIO user-fixed",
                    listOf(packageName, userId),
                )
            PermissionId.Health ->
                RootFixSpec(
                    "for p in \$4; do pm grant --user \"\$3\" \"\$2\" \"\$p\"; done",
                    listOf(packageName, userId, HealthSummary.PERMISSIONS.joinToString(" ")),
                )
            PermissionId.Root,
            PermissionId.Linux -> null
        }

    /** 经 root 修好 [id]（在后台线程调用）。只改 Zeta 自己的条目；返回执行后它是否好了。 */
    fun fixWithRoot(context: Context, id: PermissionId): Boolean {
        val app = context.applicationContext
        val spec = fixScript(id, app.packageName, RootExec.androidUser.toString()) ?: return false
        runScript(spec)
        return verifyAfterFix(app, id)
    }

    private fun verifyAfterFix(app: Context, id: PermissionId): Boolean =
        when (id) {
            PermissionId.Accessibility -> {
                if (snapshot(app).accessibilityListed && !AccessibilityGuard.connected) {
                    AccessibilityGuard.remove(app, "权限健康页重新绑定")
                    Thread.sleep(400)
                }
                AccessibilityGuard.enable(app, "权限健康页")
            }
            PermissionId.Battery ->
                snapshot(app).let { it.ignoringBatteryOptimizations && !it.backgroundRestricted }
            PermissionId.BackgroundStart -> BackgroundStart.allowed(app) == true
            PermissionId.Notifications -> snapshot(app).notificationsGranted
            PermissionId.NotificationHistory -> PersonalTools.notificationHistoryEnabledOrRoot(app)
            PermissionId.ExactAlarm ->
                ScheduleAlarms.exact(app).also {
                    if (it) ScheduleAlarms.sync(app, ScheduleStore.load(app))
                }
            PermissionId.AutoStart -> miuiAutoStart(app) == true
            PermissionId.NotificationListener -> ZetaNotificationListener.granted(app)
            PermissionId.Microphone -> snapshot(app).microphone
            PermissionId.Health -> HealthReader.granted(app).containsAll(HealthSummary.PERMISSIONS)
            PermissionId.Root,
            PermissionId.Linux -> false
        }

    private fun runScript(spec: RootFixSpec) {
        runCatching {
            RootExec.run(RootExec.busyboxScript(spec.script, *spec.args.toTypedArray()), 15_000)
        }
    }
}
