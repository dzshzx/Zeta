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
import android.os.Build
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

    /** 已经不用的历史渠道，还在就删掉。 */
    private val RETIRED_CHANNELS = listOf("waiting", "island_waiting", "status")

    /** 有新版本（core/update/AppUpdates.kt）：同一个版本只发一次。 */
    const val CHANNEL_UPDATE = "update"

    /** 通知 id：各类各一个，同一类里靠 tag 区分（定时任务、通知触发按“来源:id”各一条）。 */
    const val ID_STATUS = 1
    const val ID_ALERT = 2
    const val ID_SCHEDULE = 3
    const val ID_ACCESSIBILITY = 4
    const val ID_UPDATE = 5

    /** 响过的请求号：同一个请求只响一次（离开再回来、对话那条重发时不再响）。在主线程上用。 */
    private val rung = HashSet<String>()

    /** 请求 [requestId] 还没响过就记下、返回 true（这次该响）；响过返回 false。 */
    fun firstRing(requestId: String): Boolean = rung.add(requestId)

    /** 只留还在等的请求号 [waiting]，别的忘掉。 */
    fun forgetRings(waiting: Set<String>) {
        rung.retainAll(waiting)
        AgentService.retainRungShown(waiting)
    }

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
        // 测试版的提醒不出声：测试时对话跑完、等确认，不该打扰正在用手机的人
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
        silent: Boolean = false,
    ) =
        post(
            context,
            tag = null,
            id = ID_ALERT,
            title = title,
            text = text,
            open = conversationOpen(context, key),
            silent = silent,
        )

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

    /** 撤掉所有对话完成提醒（含按对话 tag 留下的），保证前台服务活跃或用户已读时绝不并存多条。 */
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

/**
 * 保活与对话实时状态的唯一通知载体：有对话在忙或有事需要保活时，只保留这一条前台服务通知（[Notifier.ID_STATUS]）。
 * 有需要用户关注的对话（等你确认、后台进行中）时直接在这条上挂小米超级岛参数；没有时退回安静的普通保活通知。 对话全部结束后停掉本服务，再由 [TurnAlerts]
 * 发最多一条普通完成通知（[Notifier.ID_ALERT]），保证全应用任何时候最多 1 条。
 */
class AgentService : Service() {
    private var wakeLock: PowerManager.WakeLock? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        instance = this
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            ConversationHub.get(application as Application).interruptAll()
            if (published?.active != true) {
                if (instance === this) instance = null
                stopSelf(startId)
            }
            return START_NOT_STICKY
        }
        if (intent?.action == ACTION_CAPTURE) {
            ScreenCapture.start(this)
            // 没有对话进程时（只是被这个按钮叫起来）不留着
            if (published?.active != true) {
                if (instance === this) instance = null
                stopSelf(startId)
            }
            return START_NOT_STICKY
        }
        starting = false
        // 这个进程里还没发过状态：不是 [publish] 叫起来的，是上一个进程被结束后系统把服务重新起了一遍。上次是从最近任务划掉的就没有要保的，
        // 当作不活跃；别的原因退出的先保着，等 hub 起来发状态
        val state =
            published
                ?: StatusNotice(
                    active = !SwipedAway.lastExit(this),
                    busy = false,
                    running = emptyList(),
                )
        // 叫起服务以后、到这里以前对话又都结束了（比如远程主机连不上，进程一起来就退出）：
        // 系统要求 startForegroundService 叫起的服务先进前台，所以照样进一下前台再停掉；此时不清完成通知，免得误删刚发出的完成/中断提醒
        if (!state.active) {
            show(state.copy(active = true, busy = false, wakeLock = false), clearAlerts = false)
            if (instance === this) instance = null
            stopForeground(STOP_FOREGROUND_REMOVE)
            stopSelf(startId)
            return START_NOT_STICKY
        }
        // 服务刚被 stopService 又迅速 startForegroundService 时系统可能复用原实例（不重跑 onCreate）
        instance = this
        show(state, clearAlerts = true)
        return START_NOT_STICKY
    }

    /** 按 [state] 发前台服务那唯一一条通知，按 [StatusNotice.wakeLock] 持有或释放唤醒锁。在主线程上调用。 */
    private fun show(state: StatusNotice, clearAlerts: Boolean = true) {
        if (clearAlerts) Notifier.clearAlerts(this)
        val effective = dedupeWaitingRing(state)
        startForeground(
            Notifier.ID_STATUS,
            notification(effective),
            ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE,
        )
        // 只在需要防止息屏休眠挂起时持有唤醒锁；1 小时超时到期后重新申请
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

    /** 同一个等待请求首次真正发出后记下，后续因其他字段变化重刷通知时自动降为静默，不再重复响铃或弹岛。 */
    private fun dedupeWaitingRing(state: StatusNotice): StatusNotice {
        val waiting = state.focus as? AgentFocus.Waiting ?: return state
        if (waiting.silent) return state
        return if (rungShown.add(waiting.requestId)) state
        else state.copy(focus = waiting.copy(silent = true))
    }

    /** 前台服务那唯一一条通知：优先承接对话超级岛（等你确认 / 进行中），没有时退回普通保活通知。 */
    internal fun notification(state: StatusNotice): Notification {
        Notifier.ensureChannels(this)
        return when (val focus = state.focus) {
            is AgentFocus.Waiting -> waitingNotification(focus)
            is AgentFocus.Progress -> progressNotification(focus.live)
            null -> serviceNotification(state)
        }
    }

    private fun waitingNotification(focus: AgentFocus.Waiting): Notification {
        val actions =
            focus.replies.mapIndexed { index, reply ->
                AlertReplyReceiver.action(this, focus.key, focus.requestId, index, reply)
            }
        // HyperOS 焦点通知插件只渲染默认及以上重要度渠道的卡片，因此等待与进行中均走 CHANNEL_ALERT，靠静音组控制不出声
        val builder =
            Notification.Builder(this, Notifier.CHANNEL_ALERT)
                .setSmallIcon(R.drawable.ic_stat_zeta)
                .setOngoing(true)
                .setOnlyAlertOnce(focus.silent)
                .apply {
                    if (focus.silent) {
                        setGroup(Notifier.SILENT_GROUP)
                            .setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
                    }
                }
                .setContentTitle(AppVariant.current.notificationTitle(focus.title))
                .setContentText(focus.text)
                .setContentIntent(Notifier.conversationOpen(this, focus.key))
        if (focus.detail.isNotBlank()) {
            builder.setStyle(Notification.BigTextStyle().bigText(focus.detail))
        }
        actions.forEach(builder::addAction)
        Notifier.island(
            this,
            builder,
            FocusParam.waiting(
                focus.title,
                focus.text,
                focus.short,
                focus.right,
                actions.map { it.title.toString() },
                focus.silent,
            ),
            actions,
        )
        return builder.build()
    }

    private fun progressNotification(live: LiveStatus): Notification {
        val text =
            if (live.runningCount > 1) {
                "${live.text} · ${Strings.coreStatusRunningCount(live.runningCount)}"
            } else {
                live.text
            }
        val silent = !live.kind.needsUser
        val builder =
            Notification.Builder(this, Notifier.CHANNEL_ALERT)
                .setSmallIcon(R.drawable.ic_stat_zeta)
                .setOngoing(true)
                .setOnlyAlertOnce(silent)
                .apply {
                    if (silent) {
                        setGroup(Notifier.SILENT_GROUP)
                            .setGroupAlertBehavior(Notification.GROUP_ALERT_SUMMARY)
                    }
                }
                .setContentTitle(AppVariant.current.notificationTitle(live.title))
                .setContentText(text)
                .setContentIntent(Notifier.conversationOpen(this, live.key))
                .setWhen(live.startedAt)
                .setShowWhen(true)
                .setUsesChronometer(true)
        val progress = live.progress
        if (progress != null && Build.VERSION.SDK_INT >= Build.VERSION_CODES.BAKLAVA) {
            builder.setStyle(
                Notification.ProgressStyle()
                    .setProgressSegments(
                        LiveUpdate.segments(progress.total).map {
                            Notification.ProgressStyle.Segment(it)
                        },
                    )
                    .setProgress(progress.done),
            )
        }
        Notifier.island(this, builder, FocusParam.of(live, text), emptyList())
        return builder.build()
    }

    private fun serviceNotification(state: StatusNotice): Notification {
        val running = state.running
        val builder =
            Notification.Builder(this, Notifier.CHANNEL_SERVICE)
                .setSmallIcon(R.drawable.ic_stat_zeta)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setContentTitle(
                    AppVariant.current.notificationTitle(
                        if (state.busy) Strings.coreStatusWorking()
                        else Strings.coreStatusHolding(),
                    ),
                )
                .setContentIntent(Notifier.openAppIntent(this))
        when (running.size) {
            0 -> Unit
            1 -> builder.setContentText(running.first())
            else -> builder.setContentText(Strings.coreStatusRunningCount(running.size))
        }
        // 只有对话在跑时才给“停止”；安装、维护脚本不从这里打断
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
        // 截下当前屏幕放进 Zeta 对话的输入框（和快速设置里的磁贴一样）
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
        // 只有当前仍是活跃实例时才清 starting：避免上一实例延迟到达的 onDestroy
        // 清掉新一轮 startForegroundService 设下的 starting，导致 onStartCommand 前被 stopService。
        if (instance === this) {
            instance = null
            starting = false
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

        /** 正在运行的服务；停掉时（[update] 里）就清空，不等 onDestroy。只在主线程上碰，下同。 */
        private var instance: AgentService? = null

        /**
         * 叫了 startForegroundService、服务还没到 onStartCommand：这时不能 stopService，交给 onStartCommand
         * 按最新状态处理。
         */
        private var starting = false

        /** 最近发出的状态。 */
        private var published: StatusNotice? = null

        /** 已在前台服务通知上实际响铃/弹岛展示过的等待请求号：防止同一请求因其他字段重刷再次响铃。 */
        private val rungShown = HashSet<String>()

        internal fun retainRungShown(waiting: Set<String>) {
            rungShown.retainAll(waiting)
        }

        /**
         * 清空进程里记着的服务状态。只给测试用：Robolectric 不会真把叫起的服务起来（没有 onStartCommand），同一个测试进程里前面的用例
         * 叫起过一次，[starting] 就一直是 true，后面的用例既叫不起服务也停不掉它。测试的 Application 每个用例开始时调用。
         */
        internal fun forgetState() {
            instance = null
            starting = false
            published = null
            rungShown.clear()
        }

        /**
         * [running] 是正在回答的对话标题，非空时普通保活通知上带“停止”；[wakeLock] 决定是否持有唤醒锁；[focus] 非空时直接用前台服务通知上超级岛。
         * 和上次一样就不动。在主线程上调用。
         */
        internal fun update(
            context: Context,
            active: Boolean,
            busy: Boolean,
            running: List<String>,
            wakeLock: Boolean = busy,
            focus: AgentFocus? = null,
        ) {
            val state = StatusNotice(active, busy, running, wakeLock, focus)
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
            Notifier.clearAlerts(context)
            // 服务已经在跑就直接换通知，不再一次次 startForegroundService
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
