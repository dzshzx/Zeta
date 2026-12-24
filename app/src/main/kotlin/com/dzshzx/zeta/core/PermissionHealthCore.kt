package com.dzshzx.zeta.core

import android.Manifest
import android.app.ActivityManager
import android.app.AppOpsManager
import android.app.NotificationManager
import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.PowerManager
import android.os.Process
import android.provider.Settings
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.notify.ZetaNotificationListener
import com.dzshzx.zeta.core.schedule.ScheduleAlarms
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.shizuku.ShizukuBridge
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.PhoneDeviceProfile
import com.dzshzx.zeta.phone.tools.HealthReader
import com.dzshzx.zeta.phone.tools.HealthSummary
import com.dzshzx.zeta.phone.tools.PersonalTools

/** 权限页上的一项。 */
enum class PermissionId {
    Root,
    Accessibility,
    Battery,
    BackgroundStart,
    Notifications,
    NotificationHistory,
    NotificationListener,
    ExactAlarm,
    AutoStart,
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
    /** 健康连接的读权限都给了；这台手机没有健康连接时是 null（不列这一项）。 */
    val health: Boolean? = null,
    /** 可选 Shizuku 服务状态（无 Root 时的降级探测，不影响核心 10 项权限列表）。 */
    val shizuku: ShizukuState = ShizukuState.NotInstalled,
    /** 当前设备是否为小米 HyperOS / MIUI（仅包含 Shizuku 探测时填入）。 */
    val isHyperOsOrMiui: Boolean = false,
    /** HyperOS `persist.security.adbinput` 状态（true=开启，false=关闭，null=未检测或未设置）。 */
    val hyperOsAdbInput: Boolean? = null,
)

/** 权限评估所需的非系统快照输入（便于纯 JVM 单元测试）。 */
data class PermissionEvalInput(
    val hasRoot: Boolean?,
    val phoneTools: Boolean,
    val hasEnabledSchedules: Boolean,
    val hasEnabledNotifyRules: Boolean,
)

/** 单项权限评估后的细分状态，由界面层映射成标题、摘要与状态值。 */
sealed interface PermissionDetail {
    data object Checking : PermissionDetail

    data object RootReady : PermissionDetail

    data object RootMissing : PermissionDetail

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

/** 单项权限经提权修复时执行的脚本与位置参数（`$2`, `$3`, …）。 */
data class RootFixSpec(val script: String, val args: List<String>)

/** 权限健康页发起 Shizuku 一键授权的编排结果。 */
enum class ShizukuAuthorizeOutcome {
    /** 已成功向 Shizuku 服务端发出授权弹窗请求。 */
    REQUESTED,

    /** 本应用已获 Shizuku 授权，无需重复弹窗。 */
    ALREADY_GRANTED,

    /**
     * 服务端未唤醒、曾被持久拒绝（`shouldShowRequestPermissionRationale == true`，服务端将静默短路不弹窗）或发起失败，需打开 Shizuku
     * 管理器手动开启。
     */
    OPEN_MANAGER,
}

/**
 * 权限检查与经 root 修复的核心编排。
 *
 * 评估逻辑与修复脚本规格保持纯 JVM 可测；Android 系统查询与 `RootExec` 调用集中在此，界面层只负责文案映射与展示。
 */
object PermissionHealthCore {
    /** HyperOS / MIUI 自启动的 appop。没有它时开机广播和闹钟都拉不起没在运行的 Zeta。 */
    const val MIUI_AUTO_START = 10008

    /** 权限健康页向 Shizuku 发起授权请求的默认请求码。 */
    const val SHIZUKU_PERMISSION_REQUEST_CODE = 1001

    /** HyperOS / MIUI 控制 `uid=2000` Shell 注入触控的系统属性键（「USB 调试（安全设置）」）。 */
    const val PROP_MIUI_ADB_INPUT = "persist.security.adbinput"

    /** Shizuku `Ready` 下开放一键修复的 6 项权限（Root 始终优先并支持全部 9 项）。 */
    val SHIZUKU_FIXABLE_PERMISSIONS: Set<PermissionId> =
        setOf(
            PermissionId.Accessibility,
            PermissionId.Battery,
            PermissionId.Notifications,
            PermissionId.NotificationHistory,
            PermissionId.ExactAlarm,
            PermissionId.Health,
        )

    fun snapshot(
        context: Context,
        includeShizuku: Boolean = false,
        activeShizukuProbe: Boolean = true,
    ): PermissionSnapshot {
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
        val shizukuState =
            resolveSnapshotShizukuState(
                includeShizuku = includeShizuku,
                activeShizukuProbe = activeShizukuProbe,
                probe = { ShizukuProbe.probe(context) },
                cached = { ShizukuProbe.cachedState(context) },
            )
        val hyperOs =
            if (includeShizuku) {
                NotificationTrackPolicy.isHyperOsOrMiui(
                    manufacturer = Build.MANUFACTURER,
                    brand = Build.BRAND,
                    systemProperty = PhoneDeviceProfile::systemProp,
                )
            } else {
                false
            }
        val adbInput =
            if (
                hyperOs &&
                    shizukuState is ShizukuState.Ready &&
                    shizukuState.uid == ShizukuState.SHELL_UID
            ) {
                readHyperOsAdbInput()
            } else {
                null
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
            health =
                if (HealthReader.available(context))
                    HealthReader.granted(context).containsAll(HealthSummary.PERMISSIONS)
                else null,
            shizuku = shizukuState,
            isHyperOsOrMiui = hyperOs,
            hyperOsAdbInput = adbInput,
        )
    }

    /** 结合 root 与可选 Shizuku 状态返回当前可用的提权执行后端（Root 始终优先）。 */
    fun privilegedBackend(hasRoot: Boolean?, snapshot: PermissionSnapshot?): PrivilegedBackend =
        ShizukuProbe.resolveBackend(hasRoot, snapshot?.shizuku ?: ShizukuState.NotInstalled)

    /** 裁决 [id] 在当前提权后端（Root 优先，无 Root 时降级至 Shizuku `Ready`）下是否开放一键修复。 */
    fun canAutoFix(id: PermissionId, hasRoot: Boolean?, shizuku: ShizukuState): Boolean =
        when (ShizukuProbe.resolveBackend(hasRoot, shizuku)) {
            PrivilegedBackend.ROOT -> id != PermissionId.Root
            PrivilegedBackend.SHIZUKU -> id in SHIZUKU_FIXABLE_PERMISSIONS
            PrivilegedBackend.NONE -> false
        }

    /** 解析 `persist.security.adbinput` 属性值：`"1"`/`"true"` 为开启，`"0"`/`"false"` 为关闭，其余空值为未知（null）。 */
    fun parseAdbInputProp(raw: String?): Boolean? =
        when (raw?.trim()?.lowercase()) {
            "1",
            "true" -> true
            "0",
            "false" -> false
            else -> null
        }

    /**
     * 判断是否应展示 HyperOS 「USB 调试（安全设置）」提示： 仅在无 Root、小米 HyperOS / MIUI 且 Shizuku 以 `uid=2000`（Shell
     * 模式）就绪且 `persist.security.adbinput` 未开启时返回 `true`。
     */
    fun needsHyperOsAdbInputHint(
        hasRoot: Boolean?,
        shizuku: ShizukuState,
        isHyperOsOrMiui: Boolean,
        adbInputEnabled: Boolean?,
    ): Boolean {
        if (hasRoot == true || !isHyperOsOrMiui) return false
        if (shizuku !is ShizukuState.Ready || shizuku.uid != ShizukuState.SHELL_UID) return false
        return adbInputEnabled != true
    }

    fun needsHyperOsAdbInputHint(hasRoot: Boolean?, snapshot: PermissionSnapshot?): Boolean {
        if (snapshot == null) return false
        return needsHyperOsAdbInputHint(
            hasRoot = hasRoot,
            shizuku = snapshot.shizuku,
            isHyperOsOrMiui = snapshot.isHyperOsOrMiui,
            adbInputEnabled = snapshot.hyperOsAdbInput,
        )
    }

    internal fun readHyperOsAdbInput(
        readProp: (String) -> String? = PhoneDeviceProfile::systemProp,
        readShizukuProp: (String) -> String? = { key -> ShizukuBridge.getSystemProperty(key, "") },
    ): Boolean? {
        parseAdbInputProp(readProp(PROP_MIUI_ADB_INPUT))?.let {
            return it
        }
        return parseAdbInputProp(readShizukuProp(PROP_MIUI_ADB_INPUT))
    }

    internal fun resolveSnapshotShizukuState(
        includeShizuku: Boolean,
        activeShizukuProbe: Boolean,
        probe: () -> ShizukuState,
        cached: () -> ShizukuState,
    ): ShizukuState = if (includeShizuku && activeShizukuProbe) probe() else cached()

    /**
     * 编排 Shizuku 一键授权请求（后台线程调用）：
     * 1. 先经 `requestBinder` 唤醒握手，失败时返回 [ShizukuAuthorizeOutcome.OPEN_MANAGER]；
     * 2. 若 `isPermissionGranted()` 已授权，返回 [ShizukuAuthorizeOutcome.ALREADY_GRANTED]；
     * 3. 若 `shouldShowRequestPermissionRationale()` 为 `true`（服务端持久化拒绝，再调 `requestPermission`
     *    会静默短路不弹窗），返回 [ShizukuAuthorizeOutcome.OPEN_MANAGER]；
     * 4. 否则调用 `requestPermission(requestCode)`，成功返回 [ShizukuAuthorizeOutcome.REQUESTED]，失败返回
     *    [ShizukuAuthorizeOutcome.OPEN_MANAGER]。
     */
    fun requestShizukuPermission(
        context: Context,
        requestCode: Int = SHIZUKU_PERMISSION_REQUEST_CODE,
    ): ShizukuAuthorizeOutcome =
        requestShizukuPermissionWith(
            requestCode = requestCode,
            requestBinder = { ShizukuBridge.requestBinder(context.applicationContext) },
            isPermissionGranted = ShizukuBridge::isPermissionGranted,
            shouldShowRationale = ShizukuBridge::shouldShowRequestPermissionRationale,
            requestPermission = ShizukuBridge::requestPermission,
        )

    internal fun requestShizukuPermissionWith(
        requestCode: Int = SHIZUKU_PERMISSION_REQUEST_CODE,
        requestBinder: () -> Boolean,
        isPermissionGranted: () -> Boolean,
        shouldShowRationale: () -> Boolean,
        requestPermission: (Int) -> Boolean,
    ): ShizukuAuthorizeOutcome {
        if (!requestBinder()) return ShizukuAuthorizeOutcome.OPEN_MANAGER
        if (isPermissionGranted()) return ShizukuAuthorizeOutcome.ALREADY_GRANTED
        if (shouldShowRationale()) return ShizukuAuthorizeOutcome.OPEN_MANAGER
        return if (requestPermission(requestCode)) {
            ShizukuAuthorizeOutcome.REQUESTED
        } else {
            ShizukuAuthorizeOutcome.OPEN_MANAGER
        }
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

    internal fun input(
        settings: com.dzshzx.zeta.core.Settings,
        hasRoot: Boolean?,
        schedules: ScheduleStore = ZetaRuntime.ifCreated()?.schedules ?: ScheduleStore(),
        notifyRules: NotifyRuleStore = ZetaRuntime.ifCreated()?.notifyRules ?: NotifyRuleStore(),
    ): PermissionEvalInput =
        PermissionEvalInput(
            hasRoot = hasRoot,
            phoneTools = settings.phoneTools,
            hasEnabledSchedules = schedules.observed.any { it.enabled },
            hasEnabledNotifyRules = notifyRules.observed.any { it.enabled },
        )

    /** 评估全部权限的状态、是否可经 root 修复与细分状态。顺序先常用后少用。 */
    fun evaluate(snapshot: PermissionSnapshot?, input: PermissionEvalInput): List<PermissionCheck> {
        val root: Boolean? = input.hasRoot
        if (snapshot == null) {
            val pendingIds =
                listOf(
                    PermissionId.Accessibility,
                    PermissionId.Battery,
                    PermissionId.BackgroundStart,
                    PermissionId.Notifications,
                    PermissionId.NotificationHistory,
                    PermissionId.Health,
                    PermissionId.ExactAlarm,
                    PermissionId.NotificationListener,
                )
            return listOf(evalRoot(root)) +
                pendingIds.map {
                    PermissionCheck(it, PermissionStatus.Checking, false, PermissionDetail.Checking)
                }
        }
        val shizuku = snapshot.shizuku
        return listOfNotNull(
            evalRoot(root),
            evalAccessibility(snapshot, input.phoneTools, root, shizuku),
            evalBattery(snapshot, root, shizuku),
            evalBackgroundStart(snapshot, root),
            evalNotifications(snapshot, root, shizuku),
            evalNotificationHistory(snapshot, root, shizuku),
            evalHealth(snapshot, root, shizuku),
        ) +
            evalSchedules(snapshot, input.hasEnabledSchedules, root, shizuku) +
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

    private fun evalAccessibility(
        snapshot: PermissionSnapshot,
        phoneTools: Boolean,
        root: Boolean?,
        shizuku: ShizukuState,
    ): PermissionCheck {
        val fixable = canAutoFix(PermissionId.Accessibility, root, shizuku)
        return when {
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
                    fixable,
                    PermissionDetail.AccessibilityReconnect,
                )
            fixable ->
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
    }

    private fun evalBattery(
        snapshot: PermissionSnapshot,
        root: Boolean?,
        shizuku: ShizukuState,
    ): PermissionCheck {
        val fixable = canAutoFix(PermissionId.Battery, root, shizuku)
        return when {
            !snapshot.ignoringBatteryOptimizations ->
                PermissionCheck(
                    PermissionId.Battery,
                    PermissionStatus.Missing,
                    fixable,
                    PermissionDetail.BatteryNotAllowed,
                )
            snapshot.backgroundRestricted ->
                PermissionCheck(
                    PermissionId.Battery,
                    PermissionStatus.Attention,
                    fixable,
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
    }

    private fun evalBackgroundStart(
        snapshot: PermissionSnapshot,
        root: Boolean?,
    ): PermissionCheck? =
        when (snapshot.backgroundStart) {
            null -> null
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

    private fun evalNotifications(
        snapshot: PermissionSnapshot,
        root: Boolean?,
        shizuku: ShizukuState,
    ): PermissionCheck =
        when {
            !snapshot.notificationsGranted ->
                PermissionCheck(
                    PermissionId.Notifications,
                    PermissionStatus.Missing,
                    canAutoFix(PermissionId.Notifications, root, shizuku),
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

    private fun evalNotificationHistory(
        snapshot: PermissionSnapshot,
        root: Boolean?,
        shizuku: ShizukuState,
    ): PermissionCheck =
        when {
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
                    canAutoFix(PermissionId.NotificationHistory, root, shizuku),
                    PermissionDetail.NotificationHistoryOff,
                )
        }

    private fun evalHealth(
        snapshot: PermissionSnapshot,
        root: Boolean?,
        shizuku: ShizukuState,
    ): PermissionCheck? =
        when (snapshot.health) {
            null -> null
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
                    canAutoFix(PermissionId.Health, root, shizuku),
                    PermissionDetail.HealthNotGranted,
                )
        }

    private fun evalSchedules(
        snapshot: PermissionSnapshot,
        needed: Boolean,
        root: Boolean?,
        shizuku: ShizukuState,
    ): List<PermissionCheck> {
        val missing = if (needed) PermissionStatus.Missing else PermissionStatus.Idle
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
                    canAutoFix(PermissionId.ExactAlarm, root, shizuku),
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
        snapshot: PermissionSnapshot,
        needed: Boolean,
        root: Boolean?,
    ): PermissionCheck =
        when {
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
            PermissionId.Health ->
                RootFixSpec(
                    "for p in \$4; do pm grant --user \"\$3\" \"\$2\" \"\$p\"; done",
                    listOf(packageName, userId, HealthSummary.PERMISSIONS.joinToString(" ")),
                )
            PermissionId.Root -> null
        }

    /** 经特权后端（Root 优先，无 Root 时走 Shizuku `Ready`）修好 [id]（在后台线程调用）。只改 Zeta 自己的条目；返回执行后它是否好了。 */
    fun fixWithRoot(context: Context, id: PermissionId): Boolean = fixWithPrivileged(context, id)

    /** 经统一提权执行层修好 [id]（Root 支持全部 9 项，Shizuku `Ready` 支持 [SHIZUKU_FIXABLE_PERMISSIONS]）。 */
    fun fixWithPrivileged(context: Context, id: PermissionId): Boolean {
        val app = context.applicationContext
        runFixScript(id, app.packageName, RootExec.androidUser.toString(), app) ?: return false
        return verifyAfterFix(app, id)
    }

    internal fun runFixScript(
        id: PermissionId,
        packageName: String,
        userId: String,
        context: Context? = null,
    ): CommandResult? {
        val backend = PrivilegedProcessLauncher.activeBackend(context)
        if (backend == PrivilegedProcessLauncher.Backend.NONE) return null
        if (
            backend == PrivilegedProcessLauncher.Backend.SHIZUKU &&
                id !in SHIZUKU_FIXABLE_PERMISSIONS
        ) {
            return null
        }
        val spec = fixScript(id, packageName, userId) ?: return null
        return runCatching {
            PrivilegedProcessLauncher.runPositionalScript(
                spec.script,
                *spec.args.toTypedArray(),
                timeoutMs = 15_000L,
                context = context,
            )
        }
            .getOrNull()
    }

    private fun verifyAfterFix(app: Context, id: PermissionId): Boolean =
        when (id) {
            PermissionId.Accessibility -> {
                if (snapshot(app).accessibilityListed && !AccessibilityGuard.connected) {
                    AccessibilityGuard.remove(app, "权限健康页重新绑定", disarmHook = false)
                    Thread.sleep(400)
                }
                AccessibilityGuard.enable(app, "权限健康页")
            }
            PermissionId.Battery ->
                snapshot(app).let { it.ignoringBatteryOptimizations && !it.backgroundRestricted }
            PermissionId.BackgroundStart -> BackgroundStart.allowed(app) == true
            PermissionId.Notifications -> snapshot(app).notificationsGranted
            PermissionId.NotificationHistory ->
                PersonalTools.notificationHistoryEnabled(app)
                    ?: (runCatching {
                            PrivilegedProcessLauncher.runPositionalScript(
                                    "settings get --user \"\$3\" secure \"\$2\"",
                                    PersonalTools.NOTIFICATION_HISTORY_KEY,
                                    RootExec.androidUser.toString(),
                                    timeoutMs = 10_000L,
                                    context = app,
                                )
                                .stdout
                                .trim() == "1"
                        }
                        .getOrDefault(false))
            PermissionId.ExactAlarm ->
                ScheduleAlarms.exact(app).also {
                    if (it) ScheduleAlarms.sync(app, ScheduleStore.forContext(app).load(app))
                }
            PermissionId.AutoStart -> miuiAutoStart(app) == true
            PermissionId.NotificationListener -> ZetaNotificationListener.granted(app)
            PermissionId.Health -> HealthReader.granted(app).containsAll(HealthSummary.PERMISSIONS)
            PermissionId.Root -> false
        }
}
