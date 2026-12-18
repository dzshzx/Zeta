package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.graphics.drawable.Icon
import android.os.Bundle
import android.os.IBinder
import android.os.PowerManager
import com.dzshzx.zeta.R
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.ScreenCapture
import com.dzshzx.zeta.ui.MainActivity

internal object Notifier {
    /** 前台服务安静渠道：用于保活、进行中与静默等待，不出声、不弹横幅。 */
    const val CHANNEL_SERVICE = "service"
    const val CHANNEL_ALERT = "alert"

    private val RETIRED_CHANNELS = listOf("waiting", "island_waiting", "status")

    /** 有新版本（core/update/AppUpdates.kt）：同一个版本只发一次。 */
    const val CHANNEL_UPDATE = "update"

    /** 通知 id：各类各一个，同一类里靠 tag 区分（定时任务、通知触发按“来源:id”各一条）。 */
    const val ID_STATUS = 1
    const val ID_ALERT = 2
    const val ID_SCHEDULE = 3
    const val ID_ACCESSIBILITY = 4
    const val ID_UPDATE = 5

    /** 不提醒的那几条通知归的组（单条通知不会触发系统自动分组）。 */
    internal const val SILENT_GROUP = "silent"

    fun ensureChannels(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(
            NotificationChannel(
                CHANNEL_SERVICE,
                Strings.coreChannelService(),
                NotificationManager.IMPORTANCE_MIN,
            ),
        )
        val alert =
            if (AppVariant.current.isDev) NotificationManager.IMPORTANCE_LOW
            else NotificationManager.IMPORTANCE_DEFAULT
        manager.createNotificationChannel(
            NotificationChannel(CHANNEL_ALERT, Strings.coreChannelAlert(), alert),
        )
        RETIRED_CHANNELS.filter { manager.getNotificationChannel(it) != null }
            .forEach(manager::deleteNotificationChannel)
        manager.createNotificationChannel(
            NotificationChannel(CHANNEL_UPDATE, Strings.coreChannelUpdate(), alert),
        )
    }

    fun openAppIntent(context: Context): PendingIntent =
        PendingIntent.getActivity(
            context,
            0,
            Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )

    /** 点开切到对话 [key]（会话号，新对话是它的 key）。各对话的 Intent 带着不同的 data，不会互相覆盖。 */
    fun conversationOpen(context: Context, key: String): PendingIntent =
        PendingIntent.getActivity(
            context,
            0,
            MainActivity.conversationIntent(context, key),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )

    /**
     * 对话全部结束后的唯一一条普通完成通知（固定 tag = null、id = [ID_ALERT]，后一条覆盖前一条），不上超级岛。 点开切到对话 [key]；[silent] 为
     * true 时不响铃、不振动、不弹横幅（例如屏幕底部已弹结果卡片）。
     */
    fun completed(
        context: Context,
        key: String,
        title: String,
        text: String,
        bigText: String? = null,
        silent: Boolean = false,
    ) =
        post(
            context,
            tag = null,
            id = ID_ALERT,
            title = title,
            text = text,
            open = conversationOpen(context, key),
            bigText = bigText,
            silent = silent,
            lockedTitle = Strings.notifyLockedAlertTitle(),
            lockedText = Strings.notifyLockedAlertBody(),
        )

    internal fun isScreenLocked(context: Context, forceLocked: Boolean = false): Boolean =
        forceLocked ||
            context.getSystemService(PowerManager::class.java)?.isInteractive == false ||
            context.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true

    /** 锁屏公开版本通知：只展示通用状态文案，不泄露对话标题、步骤或确认详情。 */
    internal fun publicNotification(
        context: Context,
        channel: String,
        title: String,
        text: String,
        open: PendingIntent? = null,
        silent: Boolean = false,
    ): Notification =
        Notification.Builder(context, channel)
            .setSmallIcon(R.drawable.ic_stat_zeta)
            .setContentTitle(AppVariant.current.notificationTitle(title))
            .setContentText(text)
            .setVisibility(Notification.VISIBILITY_PUBLIC)
            .apply {
                if (open != null) setContentIntent(open)
                if (silent) {
                    setGroup(SILENT_GROUP).setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
                }
            }
            .build()

    /**
     * 把超级岛的焦点参数（见 [FocusParam]）放进 [builder] 的 extras：JSON、图标，按钮是通知上同一批 [actions]，顺序同
     * [IslandContent.replies]。
     */
    fun island(
        context: Context,
        builder: Notification.Builder,
        content: IslandContent,
        actions: List<Notification.Action>,
    ) {
        val pics =
            Bundle().apply {
                putParcelable(
                    FocusParam.PIC_APP,
                    Icon.createWithResource(context, R.drawable.ic_island_icon),
                )
            }
        val buttons =
            Bundle().apply {
                actions.forEachIndexed { i, action ->
                    putParcelable(FocusParam.actionKey(i), action)
                }
            }
        builder.extras.putString(FocusParam.EXTRA, FocusParam.build(content))
        builder.extras.putBundle(FocusParam.PICS, pics)
        builder.extras.putBundle(FocusParam.ACTIONS, buttons)
    }

    /** 撤掉通知栏里残留的带走秒的旧版进行中通知（进程被划掉重启时清理，免得一直走秒）。 */
    fun clearProgress(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        manager.activeNotifications
            .filter {
                it.id == ID_ALERT &&
                    it.notification.extras.getBoolean(Notification.EXTRA_SHOW_CHRONOMETER)
            }
            .forEach { manager.cancel(it.tag, it.id) }
    }

    /** 撤掉通知栏里所有对话完成提醒（含跨进程或升级遗留的带 tag 通知）。 */
    fun clearAlerts(context: Context) {
        val manager = context.getSystemService(NotificationManager::class.java)
        manager.cancel(null, ID_ALERT)
        manager.activeNotifications
            .filter { it.id == ID_ALERT }
            .forEach { manager.cancel(it.tag, it.id) }
    }

    /**
     * 发一条普通提醒（默认渠道“对话进展”，[channel] 可换，点开后自动收起）：没有通知权限就不发；测试版的标题前注明“测试版”。 [tag] 和 [id]
     * 一起认出这一条，同一条再发就替换；有 [bigText] 时展开能看到这段全文。 [silent]：这一条不响铃、不振动、不横幅弹出，只进通知栏（例如屏幕底部已弹结果卡片）。
     */
    fun post(
        context: Context,
        tag: String?,
        id: Int,
        title: String,
        text: String,
        open: PendingIntent,
        bigText: String? = null,
        silent: Boolean = false,
        channel: String = CHANNEL_ALERT,
        lockedTitle: String? = null,
        lockedText: String? = null,
    ) {
        if (
            context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
        )
            return
        val manager = context.getSystemService(NotificationManager::class.java)
        if (manager.getNotificationChannel(channel) == null) ensureChannels(context)
        val notification =
            Notification.Builder(context, channel)
                .setSmallIcon(R.drawable.ic_stat_zeta)
                .setContentTitle(AppVariant.current.notificationTitle(title))
                .setContentText(text)
                .apply {
                    if (!bigText.isNullOrBlank())
                        setStyle(Notification.BigTextStyle().bigText(bigText))
                    if (lockedTitle != null && lockedText != null) {
                        applyLockPrivacy(
                            context = context,
                            channel = channel,
                            locked = false,
                            lockedTitle = lockedTitle,
                            lockedText = lockedText,
                            open = open,
                            silent = silent,
                        )
                    }
                }
                // 框架的 Notification.Builder 没有 setSilent：照 NotificationCompat
                // 的做法，当成组里的一条、只让（不存在的）摘要提醒
                .apply {
                    if (silent)
                        setGroup(SILENT_GROUP)
                            .setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
                }
                .setContentIntent(open)
                .setAutoCancel(true)
                .build()
        manager.notify(tag, id, notification)
    }

    fun cancel(context: Context, tag: String?, id: Int) {
        context.getSystemService(NotificationManager::class.java).cancel(tag, id)
    }
}

/** 统一设置锁屏可见性：主体已脱敏时直接公开并省去重复构造 publicVersion，否则设私有并附脱敏公开版本。 */
internal fun Notification.Builder.applyLockPrivacy(
    context: Context,
    channel: String,
    locked: Boolean,
    lockedTitle: String,
    lockedText: String,
    open: PendingIntent? = null,
    silent: Boolean = false,
): Notification.Builder =
    if (locked) {
        setVisibility(Notification.VISIBILITY_PUBLIC)
    } else {
        setVisibility(Notification.VISIBILITY_PRIVATE)
            .setPublicVersion(
                Notifier.publicNotification(
                    context,
                    channel,
                    lockedTitle,
                    lockedText,
                    open = open,
                    silent = silent,
                ),
            )
    }

/**
 * 保活与对话实时状态的唯一通知载体：有对话在忙或有事需要保活时，只保留这一条前台服务通知（[Notifier.ID_STATUS]）。
 * 有需要用户关注的对话（等你确认、后台进行中）时直接在这条上挂小米超级岛参数；没有时退回安静的普通保活通知。 对话全部结束后停掉本服务，再由 [TurnAlerts]
 * 发最多一条普通完成通知（[Notifier.ID_ALERT]），保证全应用任何时候最多 1 条。
 */
class AgentService : Service() {
    private var wakeLock: PowerManager.WakeLock? = null
    private var lockReceiverRegistered = false
    private var lastShownLocked: Boolean? = null

    private val lockReceiver =
        object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                refreshForLockState(forceLocked = intent.action == Intent.ACTION_SCREEN_OFF)
            }
        }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        instance = this
        Notifier.ensureChannels(this)
        val filter =
            IntentFilter().apply {
                addAction(Intent.ACTION_SCREEN_OFF)
                addAction(Intent.ACTION_SCREEN_ON)
                addAction(Intent.ACTION_USER_PRESENT)
            }
        registerReceiver(lockReceiver, filter, Context.RECEIVER_NOT_EXPORTED)
        lockReceiverRegistered = true
    }

    private fun isScreenLocked(forceLocked: Boolean = false): Boolean =
        Notifier.isScreenLocked(this, forceLocked)

    private fun refreshForLockState(forceLocked: Boolean = false) {
        val state = published ?: return
        val locked = isScreenLocked(forceLocked)
        if (!state.active || locked == lastShownLocked) return
        show(state, locked = locked, lockRefresh = true)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            ZetaRuntime.get(application as Application).conversations.interruptAll()
            if (published?.active != true) {
                if (instance === this) instance = null
                stopSelf(startId)
            }
            return START_NOT_STICKY
        }
        if (intent?.action == ACTION_CAPTURE) {
            ScreenCapture.start(this)
            if (published?.active != true) {
                if (instance === this) instance = null
                stopSelf(startId)
            }
            return START_NOT_STICKY
        }
        starting = false
        val state =
            published
                ?: StatusNotice(
                    active = !SwipedAway.lastExit(this),
                    busy = false,
                    running = emptyList(),
                )
        // 叫起服务以后、到这里以前对话又都结束了（比如远程主机连不上，进程一起来就退出）：
        // 系统要求 startForegroundService 叫起的服务先进前台，所以照样进一下前台再停掉
        if (!state.active) {
            show(state.copy(active = true, busy = false, wakeLock = false))
            if (instance === this) instance = null
            stopForeground(STOP_FOREGROUND_REMOVE)
            stopSelf(startId)
            return START_NOT_STICKY
        }
        // 服务刚被 stopService 又迅速 startForegroundService 时系统可能复用原实例（不重跑 onCreate）
        instance = this
        show(state)
        return START_NOT_STICKY
    }

    private fun show(
        state: StatusNotice,
        locked: Boolean = isScreenLocked(),
        lockRefresh: Boolean = false,
    ) {
        lastShownLocked = locked
        startForeground(
            Notifier.ID_STATUS,
            notification(state, locked = locked, lockRefresh = lockRefresh),
            ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE,
        )
        if (state.wakeLock) {
            if (wakeLock?.isHeld != true) {
                wakeLock =
                    getSystemService(PowerManager::class.java)
                        .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "zeta:turn")
                        .apply { acquire(60 * 60 * 1000L) }
            }
        } else {
            releaseWakeLock()
        }
    }

    internal fun notification(
        state: StatusNotice,
        locked: Boolean = isScreenLocked(),
        lockRefresh: Boolean = false,
    ): Notification {
        val manager = getSystemService(NotificationManager::class.java)
        val neededChannel =
            if (state.focus != null) Notifier.CHANNEL_ALERT else Notifier.CHANNEL_SERVICE
        if (manager.getNotificationChannel(neededChannel) == null) Notifier.ensureChannels(this)
        return when (val focus = state.focus) {
            is AgentFocus.Waiting -> waitingNotification(focus, locked, lockRefresh)
            is AgentFocus.Progress -> progressNotification(focus.live, locked, lockRefresh)
            null -> serviceNotification(state, locked)
        }
    }

    private fun focusNotification(
        key: String,
        title: String,
        text: String,
        locked: Boolean,
        lockedTitle: String,
        lockedText: String,
        silent: Boolean,
        island: IslandContent,
        lockRefresh: Boolean = false,
        actions: List<Notification.Action> = emptyList(),
        configure: Notification.Builder.() -> Unit = {},
    ): Notification {
        val open = Notifier.conversationOpen(this, key)
        val quiet = silent || lockRefresh
        val shownIsland = if (lockRefresh) island.copy(float = false) else island
        val builder =
            Notification.Builder(this, Notifier.CHANNEL_ALERT)
                .setSmallIcon(R.drawable.ic_stat_zeta)
                .setOngoing(true)
                .setOnlyAlertOnce(quiet)
                .applyLockPrivacy(
                    context = this,
                    channel = Notifier.CHANNEL_ALERT,
                    locked = locked,
                    lockedTitle = lockedTitle,
                    lockedText = lockedText,
                    open = open,
                    silent = quiet,
                )
                .apply {
                    if (quiet) {
                        setGroup(Notifier.SILENT_GROUP)
                            .setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
                    }
                }
                .setContentTitle(AppVariant.current.notificationTitle(title))
                .setContentText(text)
                .setContentIntent(open)
                .apply(configure)
        actions.forEach(builder::addAction)
        Notifier.island(this, builder, shownIsland, if (locked) emptyList() else actions)
        return builder.build()
    }

    private fun waitingNotification(
        focus: AgentFocus.Waiting,
        locked: Boolean,
        lockRefresh: Boolean = false,
    ): Notification {
        val lockedTitle = Strings.notifyLockedAlertTitle()
        val lockedText = Strings.notifyLockedAlertBody()
        val shownTitle = if (locked) lockedTitle else focus.title
        val shownText = if (locked) lockedText else focus.text
        // 锁屏时移除带明文选项文字的 Answer 按钮，其余固定按钮维持原 index 并强制要求解锁后再执行。
        val actions =
            focus.replies.mapIndexedNotNull { index, reply ->
                if (locked && reply is AlertReply.Answer) null
                else {
                    val action =
                        AlertReplyReceiver.action(this, focus.key, focus.requestId, index, reply)
                    if (locked && !action.isAuthenticationRequired) {
                        Notification.Action.Builder(action).setAuthenticationRequired(true).build()
                    } else {
                        action
                    }
                }
            }
        val island =
            if (locked) {
                FocusParam.redacted(lockedTitle, lockedText, float = !focus.silent)
            } else {
                FocusParam.waiting(
                    focus.title,
                    focus.text,
                    focus.short,
                    focus.right,
                    actions.map { it.title.toString() },
                    focus.silent,
                )
            }
        return focusNotification(
            key = focus.key,
            title = shownTitle,
            text = shownText,
            locked = locked,
            lockedTitle = lockedTitle,
            lockedText = lockedText,
            silent = focus.silent,
            island = island,
            lockRefresh = lockRefresh,
            actions = actions,
        ) {
            if (!locked && focus.detail.isNotBlank()) {
                setStyle(Notification.BigTextStyle().bigText(focus.detail))
            }
        }
    }

    private fun progressNotification(
        live: LiveStatus,
        locked: Boolean,
        lockRefresh: Boolean = false,
    ): Notification {
        val lockedTitle = Strings.notifyLockedRunningTitle()
        val lockedText = Strings.notifyLockedRunningBody()
        val fullText =
            if (live.runningCount > 1) {
                "${live.text} · ${Strings.coreStatusRunningCount(live.runningCount)}"
            } else {
                live.text
            }
        val shownTitle = if (locked) lockedTitle else live.title
        val shownText = if (locked) lockedText else fullText
        val island =
            if (locked) {
                FocusParam.redacted(lockedTitle, lockedText, float = live.kind.needsUser)
            } else {
                FocusParam.of(live, fullText)
            }
        return focusNotification(
            key = live.key,
            title = shownTitle,
            text = shownText,
            locked = locked,
            lockedTitle = lockedTitle,
            lockedText = lockedText,
            silent = !live.kind.needsUser,
            island = island,
            lockRefresh = lockRefresh,
        ) {
            setWhen(live.startedAt).setShowWhen(true).setUsesChronometer(true)
        }
    }

    private fun serviceNotification(state: StatusNotice, locked: Boolean): Notification {
        val running = state.running
        val lockedTitle = Strings.notifyLockedRunningTitle()
        val lockedText = Strings.notifyLockedRunningBody()
        val open = Notifier.openAppIntent(this)
        val builder =
            Notification.Builder(this, Notifier.CHANNEL_SERVICE)
                .setSmallIcon(R.drawable.ic_stat_zeta)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .applyLockPrivacy(
                    context = this,
                    channel = Notifier.CHANNEL_SERVICE,
                    locked = locked,
                    lockedTitle = lockedTitle,
                    lockedText = lockedText,
                    open = open,
                    silent = true,
                )
                .setContentTitle(
                    AppVariant.current.notificationTitle(
                        when {
                            locked -> lockedTitle
                            state.busy -> Strings.coreStatusWorking()
                            else -> Strings.coreStatusHolding()
                        },
                    ),
                )
                .setContentIntent(open)
        if (locked) {
            builder.setContentText(lockedText)
            return builder.build()
        }
        when (running.size) {
            0 -> Unit
            1 -> builder.setContentText(running.first())
            else -> builder.setContentText(Strings.coreStatusRunningCount(running.size))
        }
        if (running.isNotEmpty()) {
            val stop =
                PendingIntent.getService(
                    this,
                    1,
                    Intent(this, AgentService::class.java).setAction(ACTION_STOP),
                    PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
                )
            builder.addAction(
                Notification.Action.Builder(
                        Icon.createWithResource(this, R.drawable.ic_stat_zeta),
                        if (running.size > 1) Strings.coreStatusStopAll()
                        else Strings.coreStatusStop(),
                        stop,
                    )
                    .build(),
            )
        }
        val capture =
            PendingIntent.getService(
                this,
                2,
                Intent(this, AgentService::class.java).setAction(ACTION_CAPTURE),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
        builder.addAction(
            Notification.Action.Builder(
                    Icon.createWithResource(this, R.drawable.ic_tile_capture),
                    Strings.coreStatusCapture(),
                    capture,
                )
                .build(),
        )
        return builder.build()
    }

    override fun onDestroy() {
        if (lockReceiverRegistered) {
            lockReceiverRegistered = false
            runCatching { unregisterReceiver(lockReceiver) }.getOrNull()
        }
        // 只有当前仍是活跃实例时才清 starting：避免上一实例延迟到达的 onDestroy
        // 清掉新一轮 startForegroundService 设下的 starting，导致 onStartCommand 前被 stopService。
        if (instance === this) {
            instance = null
            starting = false
            published = null
            lastShownLocked = null
        }
        releaseWakeLock()
        super.onDestroy()
    }

    private fun releaseWakeLock() {
        wakeLock?.let { if (it.isHeld) it.release() }
        wakeLock = null
    }

    companion object {
        private val ACTION_STOP = AppVariant.current.action("STOP")
        private val ACTION_CAPTURE = AppVariant.current.action("CAPTURE")

        private var instance: AgentService? = null

        /**
         * 叫了 startForegroundService、服务还没到 onStartCommand：这时不能 stopService，交给 onStartCommand
         * 按最新状态处理。
         */
        private var starting = false

        private var published: StatusNotice? = null

        /**
         * 清空进程里记着的服务状态。只给测试用：Robolectric 不会真把叫起的服务起来（没有 onStartCommand），同一个测试进程里前面的用例
         * 叫起过一次，[starting] 就一直是 true，后面的用例既叫不起服务也停不掉它。测试的 Application 每个用例开始时调用。
         */
        internal fun forgetState() {
            instance = null
            starting = false
            published = null
        }

        /** 将 [FocusCoordinator] 归约出的 [state] 渲染到前台服务通知与唤醒锁；与上次一致则跳过。在主线程上调用。 */
        internal fun update(context: Context, state: StatusNotice) {
            if (state == published) return
            published = state
            publish(context.applicationContext, state)
        }

        private fun publish(context: Context, state: StatusNotice) {
            if (!state.active) {
                val running = instance
                instance = null
                running?.stopForeground(STOP_FOREGROUND_REMOVE)
                if (!starting) context.stopService(Intent(context, AgentService::class.java))
                return
            }
            instance?.let { service ->
                service.show(state)
                return
            }
            if (starting) return
            starting =
                runCatching {
                    context.startForegroundService(Intent(context, AgentService::class.java))
                }
                    .isSuccess
        }
    }
}
