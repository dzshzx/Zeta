package com.dzshzx.zeta.core

import android.Manifest
import android.app.Application
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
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
import java.util.concurrent.atomic.AtomicLong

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
    ) {
        post(
            context,
            tag = null,
            id = ID_ALERT,
            title = title,
            text = text,
            open = conversationOpen(context, key),
            bigText = bigText,
            silent = silent,
            lockPrivacy = LockPrivacy.alert(),
        )
    }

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
            .apply { if (open != null) setContentIntent(open) }
            .applySilent(silent)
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
        LockRedactedNoticeRegistry.removeAllById(ID_ALERT)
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
        lockPrivacy: LockPrivacy? = null,
    ) {
        if (
            context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
        )
            return
        val manager = context.getSystemService(NotificationManager::class.java)
        if (manager.getNotificationChannel(channel) == null) ensureChannels(context)
        val redactForLock =
            lockPrivacy != null &&
                LockRedactedNoticeRegistry.supports(id) &&
                ScreenLock.refresh(context)
        val shownTitle = if (redactForLock) lockPrivacy.title else title
        val shownText = if (redactForLock) lockPrivacy.text else text
        val shownBigText = if (redactForLock) null else bigText
        val notification =
            buildAlertNotification(
                context = context,
                channel = channel,
                title = shownTitle,
                text = shownText,
                open = open,
                bigText = shownBigText,
                silent = silent,
                lockPrivacy = lockPrivacy,
                redactForLock = redactForLock,
            )
        manager.notify(tag, id, notification)
        if (redactForLock) {
            LockRedactedNoticeRegistry.record(
                context,
                LockRedactedNoticeRegistry.Pending(
                    tag = tag,
                    id = id,
                    title = title,
                    text = text,
                    open = open,
                    bigText = bigText,
                    channel = channel,
                    lockPrivacy = lockPrivacy,
                ),
            )
        } else if (LockRedactedNoticeRegistry.supports(id)) {
            LockRedactedNoticeRegistry.remove(tag, id)
        }
    }

    internal fun buildAlertNotification(
        context: Context,
        channel: String,
        title: String,
        text: String,
        open: PendingIntent,
        bigText: String? = null,
        silent: Boolean = false,
        lockPrivacy: LockPrivacy? = null,
        redactForLock: Boolean = false,
        onlyAlertOnce: Boolean = false,
    ): Notification =
        Notification.Builder(context, channel)
            .setSmallIcon(R.drawable.ic_stat_zeta)
            .setContentTitle(AppVariant.current.notificationTitle(title))
            .setContentText(text)
            .apply {
                if (!bigText.isNullOrBlank()) {
                    setStyle(Notification.BigTextStyle().bigText(bigText))
                }
                if (lockPrivacy != null) {
                    applyLockPrivacy(
                        context = context,
                        channel = channel,
                        locked = redactForLock,
                        privacy = lockPrivacy,
                        open = open,
                        silent = silent,
                    )
                }
                if (onlyAlertOnce) setOnlyAlertOnce(true)
            }
            .applySilent(silent)
            .setContentIntent(open)
            .setAutoCancel(true)
            .build()

    fun cancel(context: Context, tag: String?, id: Int) {
        LockRedactedNoticeRegistry.remove(tag, id)
        context.getSystemService(NotificationManager::class.java).cancel(tag, id)
    }
}

internal class LockPrivacy(val title: String, val text: String) {
    companion object {
        fun alert() = LockPrivacy(Strings.notifyLockedAlertTitle(), Strings.notifyLockedAlertBody())

        fun running() =
            LockPrivacy(Strings.notifyLockedRunningTitle(), Strings.notifyLockedRunningBody())
    }
}

/** 框架的 Notification.Builder 没有 setSilent：照 NotificationCompat 的做法，当成组里的一条、只让（不存在的）摘要提醒。 */
internal fun Notification.Builder.applySilent(silent: Boolean): Notification.Builder =
    if (silent) {
        setGroup(Notifier.SILENT_GROUP).setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
    } else {
        this
    }

/** 统一设置锁屏可见性：主体已脱敏时直接公开并省去重复构造 publicVersion，否则设私有并附脱敏公开版本。 */
internal fun Notification.Builder.applyLockPrivacy(
    context: Context,
    channel: String,
    locked: Boolean,
    privacy: LockPrivacy,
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
                    privacy.title,
                    privacy.text,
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
    private var lastShownLocked: Boolean? = null
    private val lockOwner = "${ScreenLock.OWNER_AGENT_SERVICE}:${nextOwnerId.incrementAndGet()}"

    private val lockListener =
        object : ScreenLock.Listener {
            override fun onLockedChanged(locked: Boolean) = refreshForLockState(locked)
        }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        instance = this
        Notifier.ensureChannels(this)
        ScreenLock.attach(this, lockOwner, lockListener)
    }

    private fun refreshForLockState(locked: Boolean) {
        val state = published ?: return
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
        locked: Boolean = ScreenLock.locked.value,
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
        locked: Boolean = ScreenLock.locked.value,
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
        privacy: LockPrivacy,
        silent: Boolean,
        island: IslandContent,
        lockRefresh: Boolean = false,
        actions: List<Notification.Action> = emptyList(),
        configure: Notification.Builder.() -> Unit = {},
    ): Notification {
        val open = Notifier.conversationOpen(this, key)
        val quiet = silent || lockRefresh
        val shownIsland = if (locked || lockRefresh) island.copy(float = false) else island
        val builder =
            Notification.Builder(this, Notifier.CHANNEL_ALERT)
                .setSmallIcon(R.drawable.ic_stat_zeta)
                .setOngoing(true)
                .setOnlyAlertOnce(quiet)
                .applyLockPrivacy(
                    context = this,
                    channel = Notifier.CHANNEL_ALERT,
                    locked = locked,
                    privacy = privacy,
                    open = open,
                    silent = quiet,
                )
                .applySilent(quiet)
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
        val privacy = LockPrivacy.alert()
        val shownTitle = if (locked) privacy.title else focus.title
        val shownText = if (locked) privacy.text else focus.text
        // 锁屏时移除带明文选项文字的 Answer 按钮，其余固定按钮维持原 index 并强制要求解锁后再执行。
        val actions =
            focus.replies.mapIndexedNotNull { index, reply ->
                if (locked && reply is AlertReply.Answer) null
                else
                    AlertReplyReceiver.action(
                        this,
                        focus.key,
                        focus.requestId,
                        index,
                        reply,
                        forceUnlock = locked,
                    )
            }
        val island =
            if (locked) {
                FocusParam.redacted(privacy.title, privacy.text, float = false)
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
            privacy = privacy,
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
        val privacy = LockPrivacy.running()
        val shownTitle = if (locked) privacy.title else live.title
        val shownText = if (locked) privacy.text else live.text
        val island =
            if (locked) {
                FocusParam.redacted(privacy.title, privacy.text, float = false)
            } else {
                FocusParam.of(live, live.text)
            }
        return focusNotification(
            key = live.key,
            title = shownTitle,
            text = shownText,
            locked = locked,
            privacy = privacy,
            silent = !live.kind.needsUser,
            island = island,
            lockRefresh = lockRefresh,
        ) {
            setWhen(live.startedAt).setShowWhen(true).setUsesChronometer(true)
        }
    }

    private fun serviceNotification(state: StatusNotice, locked: Boolean): Notification {
        val running = state.running
        val privacy = LockPrivacy.running()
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
                    privacy = privacy,
                    open = open,
                    silent = true,
                )
                .setContentTitle(
                    AppVariant.current.notificationTitle(
                        when {
                            locked -> privacy.title
                            state.busy -> Strings.coreStatusWorking()
                            state.phoneKeepAlive && running.isEmpty() ->
                                Strings.coreStatusPhoneKeepAlive()
                            else -> Strings.coreStatusHolding()
                        },
                    ),
                )
                .setContentIntent(open)
        if (locked) {
            builder.setContentText(privacy.text)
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
                    .setAuthenticationRequired(true)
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
                .setAuthenticationRequired(true)
                .build(),
        )
        return builder.build()
    }

    override fun onDestroy() {
        ScreenLock.detach(lockOwner)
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
        private val nextOwnerId = AtomicLong(0L)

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
            LockRedactedNoticeRegistry.resetForTest()
            instance?.let { ScreenLock.detach(it.lockOwner) }
            instance = null
            starting = false
            published = null
        }

        /** 将 [FocusCoordinator] 归约出的 [state] 渲染到前台服务通知与唤醒锁；状态未变但服务活跃时仍重读锁屏态，防止冻结恢复漏广播。在主线程上调用。 */
        internal fun update(
            context: Context,
            state: StatusNotice,
            interactive: Boolean? = null,
        ) {
            if (state == published) {
                val service = instance ?: return
                if (!state.active) return
                val locked = ScreenLock.refresh(context, interactive)
                service.refreshForLockState(locked)
                return
            }
            published = state
            val locked =
                if (instance != null && state.active) {
                    ScreenLock.refresh(context, interactive)
                } else {
                    ScreenLock.locked.value
                }
            publish(context.applicationContext, state, locked)
        }

        private fun publish(context: Context, state: StatusNotice, locked: Boolean) {
            if (!state.active) {
                val running = instance
                instance = null
                running?.stopForeground(STOP_FOREGROUND_REMOVE)
                if (!starting) context.stopService(Intent(context, AgentService::class.java))
                return
            }
            instance?.let { service ->
                service.show(state, locked = locked)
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
