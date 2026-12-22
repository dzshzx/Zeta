package com.dzshzx.zeta.core.notify

import android.app.Application
import android.app.Notification
import android.app.NotificationManager
import android.content.ComponentName
import android.content.Context
import android.os.Bundle
import android.os.Parcelable
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import android.util.Log
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.schedule.RunRecord
import com.dzshzx.zeta.core.schedule.RunRecords
import com.dzshzx.zeta.core.schedule.RunSpec
import com.dzshzx.zeta.core.schedule.ScheduleRunner
import com.dzshzx.zeta.i18n.Strings
import java.time.ZoneId

internal object NotifyRecords : RunRecords {
    override val kind = "notify"
    override val fallbackName: String
        get() = Strings.settingsTitleNotifyTriggers()

    override fun name(context: Context, id: String): String? =
        NotifyRuleStore.forContext(context).find(context, id)?.name

    override fun update(context: Context, id: String, change: (RunRecord) -> RunRecord) {
        updateIn(NotifyRuleStore.forContext(context), context, id, change)
    }

    internal fun forStore(store: NotifyRuleStore): RunRecords =
        object : RunRecords {
            override val kind: String = NotifyRecords.kind
            override val fallbackName: String
                get() = NotifyRecords.fallbackName

            override fun name(context: Context, id: String): String? = store.find(context, id)?.name

            override fun update(context: Context, id: String, change: (RunRecord) -> RunRecord) {
                updateIn(store, context, id, change)
            }
        }

    private fun updateIn(
        store: NotifyRuleStore,
        context: Context,
        id: String,
        change: (RunRecord) -> RunRecord,
    ) {
        store.updateRule(context, id) { rule ->
            val next = change(RunRecord(rule.lastRun, rule.skips, rule.lastSkip, sessionId = null))
            rule.copy(lastRun = next.lastRun, skips = next.skips, lastSkip = next.lastSkip)
        }
    }
}

/**
 * 通知到了以后：挑出该触发的规则（应用、关键词、时段、冷却、每天上限），记一次触发，交给 [ScheduleRunner] 在后台跑。
 * 跑完的通知、点进去打开对话，都和定时任务一样。在主线程上调用。
 */
internal object NotifyTriggers {
    private val seen = SeenNotifications()

    /** 这个包的通知有开着的规则要看。绝大多数通知和哪条规则都无关：先按包名筛掉，不去读通知内容。 */
    fun wanted(
        app: Application,
        packageName: String,
        store: NotifyRuleStore = NotifyRuleStore.forContext(app),
    ): Boolean =
        !AppVariant.isZetaPackage(packageName) &&
            store.load(app).any { it.enabled && it.packageName == packageName }

    fun onPosted(
        app: Application,
        n: PostedNotification,
        runner: ScheduleRunner = ZetaRuntime.get(app).platform.scheduleRunner,
        store: NotifyRuleStore = runner.notifyRules,
    ) {
        if (!wanted(app, n.packageName, store)) return
        val rules = store.load(app)
        if (!seen.firstTime(n.key, n.postTime)) return
        val zone = ZoneId.systemDefault()
        val now = System.currentTimeMillis()
        val records = NotifyRecords.forStore(store)
        for (rule in NotifyRules.triggered(rules, n, now, zone)) {
            store.updateRule(app, rule.id) { NotifyRules.recordFire(it, now, zone) }
            val reason = runner.start(records, spec(rule, n), manual = false)
            if (reason != null) Log.i(TAG, "rule ${rule.id}: $reason")
        }
    }

    private fun spec(rule: NotifyRule, n: PostedNotification) =
        RunSpec(
            id = rule.id,
            name = rule.name,
            prompt = NotifyRules.render(rule.prompt, n, rule.appLabel, NotifyRules.nonce()),
            backend = rule.backend,
            cwd = rule.cwd,
            model = rule.model,
            permissionMode = rule.permissionMode,
            newSession = true,
            sessionId = null,
            hint = NotifyRules.hint(rule.name, rule.onlyOnChange),
            onlyOnChange = rule.onlyOnChange,
            harness = rule.harness,
            allowAll = Harnesses.allowAll(rule.harness, rule.allowAll),
        )

    /** 从系统给的通知里取规则要看的那些。正文先取展开后的长文本，没有时取聊天消息或多行摘要的最后几条。 */
    fun read(sbn: StatusBarNotification): PostedNotification {
        val n = sbn.notification
        val extras = n.extras ?: Bundle.EMPTY
        fun text(key: String) = extras.getCharSequence(key)?.toString().orEmpty().trim()
        val messages = runCatching {
            extras
                .getParcelableArray(Notification.EXTRA_MESSAGES, Parcelable::class.java)
                ?.mapNotNull { message ->
                    val bundle = message as? Bundle ?: return@mapNotNull null
                    val body = bundle.getCharSequence("text")?.toString() ?: return@mapNotNull null
                    val sender = bundle.getCharSequence("sender")?.toString()
                    if (sender.isNullOrBlank()) body else "$sender: $body"
                }
                ?.takeLast(5)
                ?.joinToString("\n")
        }
            .getOrNull()
            .orEmpty()
        val lines =
            extras
                .getCharSequenceArray(Notification.EXTRA_TEXT_LINES)
                ?.takeLast(5)
                ?.joinToString("\n")
                .orEmpty()
        val body =
            text(Notification.EXTRA_BIG_TEXT)
                .ifBlank { text(Notification.EXTRA_TEXT) }
                .ifBlank { messages.ifBlank { lines } }
        return PostedNotification(
            key = sbn.key,
            postTime = sbn.postTime,
            packageName = sbn.packageName,
            title = text(Notification.EXTRA_TITLE).ifBlank { text(Notification.EXTRA_TITLE_BIG) },
            text = body,
            ongoing =
                n.flags and
                    (Notification.FLAG_ONGOING_EVENT or Notification.FLAG_FOREGROUND_SERVICE) != 0,
            groupSummary = n.flags and Notification.FLAG_GROUP_SUMMARY != 0,
        )
    }

    private const val TAG = "ZetaNotify"
}

/** 通知使用权（系统设置里的“通知使用权”）：别的应用发通知时系统实时回调这里，通知触发的规则靠它。 回调在主线程上。组件名随包名变，正式版和测试版各是各的。 */
class ZetaNotificationListener : NotificationListenerService() {
    /** 后台冷启动且 [ZetaRuntime] 尚未装配时的服务作用域规则缓存，避免主线程每条通知重读磁盘；runtime 装配后切换复用其宿主实例并释放。 */
    private var coldStore: NotifyRuleStore? = null

    internal fun resolveRuleStore(): NotifyRuleStore =
        ZetaRuntime.ifCreated()?.notifyRules?.also { coldStore = null }
            ?: (coldStore ?: NotifyRuleStore().also { coldStore = it })

    override fun onListenerConnected() {
        connected = this
        runCatching {
            val archive = NotificationArchive.shared(application)
            for (sbn in activeNotifications.orEmpty()) {
                archive.record(NotificationArchive.fromStatusBar(sbn))
            }
        }
            .onFailure {
                Log.w("ZetaNotify", "capture active on connect: ${it.javaClass.simpleName}")
            }
    }

    override fun onListenerDisconnected() {
        if (connected === this) connected = null
        coldStore = null
    }

    override fun onDestroy() {
        if (connected === this) connected = null
        coldStore = null
        super.onDestroy()
    }

    override fun onNotificationPosted(sbn: StatusBarNotification) {
        runCatching {
            NotificationArchive.shared(application).record(NotificationArchive.fromStatusBar(sbn))
        }
            .onFailure {
                Log.w("ZetaNotify", "archive ${sbn.packageName}: ${it.javaClass.simpleName}")
            }
        runCatching {
            if (NotifyTriggers.wanted(application, sbn.packageName, resolveRuleStore())) {
                NotifyTriggers.onPosted(application, NotifyTriggers.read(sbn))
                if (ZetaRuntime.ifCreated() != null) coldStore = null
            }
        }
            .onFailure {
                Log.w("ZetaNotify", "notification ${sbn.packageName}: ${it.javaClass.simpleName}")
            }
    }

    companion object {
        /** 本包的通知监听组件名（“包名/完整类名”）。 */
        val COMPONENT: String =
            AppVariant.current.component(ZetaNotificationListener::class.java.name)

        @Volatile private var connected: ZetaNotificationListener? = null

        /** 系统里给了 Zeta 通知使用权。 */
        fun granted(context: Context): Boolean = runCatching {
            context
                .getSystemService(NotificationManager::class.java)
                .isNotificationListenerAccessGranted(ComponentName.unflattenFromString(COMPONENT)!!)
        }
            .getOrDefault(false)

        /** 经 root 授予（`$2` 组件名，`$3` 用户）：先放开“受限设置”（侧载的应用不放开的话，系统设置里也开不了）， 再把 Zeta 加进通知使用权，别的应用的不动。 */
        const val GRANT_SCRIPT =
            "cmd appops set --user \"\$3\" \"\${2%%/*}\" ACCESS_RESTRICTED_SETTINGS allow; " +
                "cmd notification allow_listener \"\$2\" \"\$3\""

        /** 通知栏里现在有通知的应用（包名），选应用时排在前面。没连上时为空。 */
        fun activePackages(): List<String> = runCatching {
            connected
                ?.activeNotifications
                .orEmpty()
                .map { it.packageName }
                .filterNot(AppVariant::isZetaPackage)
                .distinct()
        }
            .getOrDefault(emptyList())
    }
}
