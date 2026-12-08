package com.dzshzx.zeta.core.schedule

import android.app.Application
import android.content.Context
import android.os.PowerManager
import com.dzshzx.zeta.core.BackgroundRunHandle
import com.dzshzx.zeta.core.BackgroundRunObserver
import com.dzshzx.zeta.core.BackgroundRunRequest
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.Notifier
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.diag.DiagLevel
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.HubBackgroundSendSpec
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubUnattendedSpec
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.phone.tools.ScheduleTools
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.concurrent.thread

/**
 * 在后台跑一条指令：定时任务到点（或“立即运行一次”）、通知触发的规则命中时，经 [ConversationStore.runInBackground] 开一个对话发出指令，
 * 不切换界面上正显示的对话；由对话事件驱动（轮次结束、活动状态收敛、发送完成回调、确认与会话号变化、单次超时兜底）实时保存并收尾，
 * 跑完发一条通知（标题是任务名，内容是回答的开头），点通知打开那个对话。只在有变化时提醒的，Claude 上报没有变化就不发（见
 * [Schedules.settle]）。同一项上一次还没跑完就跳过这一次，记一笔。运行记录经 [RunRecords] 写回各自的清单。状态只在主线程上改。
 *
 * 跑的期间对话挂着这次运行（[UnattendedRun]），Claude 的上报、等没等过确认记在它上面。
 * 这次的权限模式和拦管理定时任务工具的权限规则（[ScheduleTools.unattendedRules]）随指令下发给进程，只管后台运行发的这几条：
 * 用户自己在这个对话里发下一条消息时换回用户的。接着已经开着的进程时不重起，这次的说明附在指令后面一起发。
 */
class ScheduleRunner(
    private val app: Application,
    private val deviceSettings: DeviceSettingsStore,
    private val conversations: ConversationStore,
    private val sessionList: SessionList,
    private val whenLocalChecked: (backend: String, action: () -> Unit) -> Boolean = { _, _ ->
        false
    },
    private val showedResultCard: (Conversation) -> Boolean = { false },
    private val bridgeProvider: () -> HubBridge? = { null },
    private val main: MainHandler = MainHandler(),
    private val nowMs: () -> Long = System::currentTimeMillis,
    private val runTimeoutMs: Long = DEFAULT_RUN_TIMEOUT_MS,
) {
    private inner class Run(
        val records: RunRecords,
        val id: String,
        val conversation: Conversation,
        val prompt: String,
        val startedAt: Long,
        val manual: Boolean,
        val newSession: Boolean,
        /** 会话是这次新开的：跑完按任务名给它改名。 */
        val freshSession: Boolean,
        /** 挂在对话上的这次运行，Claude 的上报、等没等过确认记在里面。 */
        val scope: UnattendedRun,
    ) {
        val key = key(records, id)
        var savedSession: String? = conversation.sessionId
        var lastTurnStopped: Boolean = false
        var lastTurnAnswer: String = ""
        var handle: BackgroundRunHandle? = null
        val timeout = Runnable { onTimeout(this) }
    }

    /** 进行中的运行，按“来源:id”。 */
    private val runs = LinkedHashMap<String, Run>()

    /** 正在查环境或会话记录、还没真正开始的（冷启动或接着同一个对话时）。 */
    private val starting = HashSet<String>()

    fun isRunning(taskId: String): Boolean = isRunning(ScheduleRecords, taskId)

    fun isRunning(records: RunRecords, id: String): Boolean =
        key(records, id).let { it in runs || it in starting }

    /** 起了这个对话、还在跑的定时任务或通知触发规则叫什么；不是后台运行起的为 null。 */
    fun taskName(conversation: Conversation): String? {
        val run = runs.values.firstOrNull { it.conversation === conversation } ?: return null
        return run.records.name(app, run.id)
    }

    /** Zeta 进程刚起来（ZetaRuntime 装配完成启动平台服务时）：上一个进程里没等到结果的运行记成中断；闹钟重排一遍（应用被强行停止时系统会清掉它的闹钟）。 */
    fun onAppStart() {
        val tasks =
            ScheduleStore.update(app) { list ->
                list.map { it.copy(lastRun = Schedules.interrupted(it.lastRun)) }
            }
        NotifyRuleStore.update(app) { list ->
            list.map { it.copy(lastRun = Schedules.interrupted(it.lastRun)) }
        }
        ScheduleAlarms.sync(app, tasks)
    }

    /** 闹钟到点（排的是 [plannedAt]，[now] 是送达的时刻）。先排好下一次，再跑这一次。 */
    fun fire(id: String, plannedAt: Long, now: Long = nowMs()) {
        val task = ScheduleStore.find(app, id)
        if (task == null || !task.enabled) {
            // 任务删了或关了，闹钟却还在（比如上次没来得及取消）
            if (task == null) ScheduleAlarms.cancel(app, id)
            return
        }
        DiagLog.info(DiagTopic.Schedule, "定时任务到点：${task.name}")
        ScheduleAlarms.fired(id, plannedAt)
        if (task.rule is ScheduleRule.Once) {
            ScheduleStore.updateTask(app, id) { it.copy(enabled = false) }
        } else {
            // 从排定的时刻往后算，送达晚了几秒也不会把同一次再排一遍
            val after = Instant.ofEpochMilli(maxOf(now, plannedAt))
            Schedules.nextTrigger(task.rule, after, ZoneId.systemDefault())?.let {
                ScheduleAlarms.arm(app, id, it.toEpochMilli())
            }
        }
        start(task, manual = false)
    }

    /** 跑一次定时任务 [task]。返回没跑成的原因（跳过或出错），开始了返回 null。在主线程上调用。 */
    fun start(task: ScheduledTask, manual: Boolean): String? =
        start(ScheduleRecords, ScheduleRecords.spec(task), manual)

    /** 跑一次 [spec]，记录写进 [records]。返回没跑成的原因（跳过或出错），开始了返回 null。在主线程上调用。 */
    fun start(records: RunRecords, spec: RunSpec, manual: Boolean): String? {
        val now = nowMs()
        val key = key(records, spec.id)
        if (isRunning(records, spec.id))
            return skip(records, spec.id, Strings.scheduleSkipStillRunning())
        val backend = spec.backend
        // 冷进程里还没查过 Linux 环境：查完再跑这一次，期间算在跑（同一个任务不会再起一次）
        if (
            !deviceSettings.usable(backend) &&
                whenLocalChecked(backend) {
                    starting.remove(key)
                    start(records, spec, manual)
                }
        ) {
            starting.add(key)
            return null
        }
        if (!deviceSettings.usable(backend))
            return fail(
                records,
                spec,
                manual,
                now,
                deviceSettings.unavailable(backend) ?: Strings.scheduleDeviceUnavailable(),
            )
        return dispatchStart(records, spec, manual, now, key)
    }

    private fun dispatchStart(
        records: RunRecords,
        spec: RunSpec,
        manual: Boolean,
        now: Long,
        key: String,
    ): String? {
        val backend = spec.backend
        val defaultCwd = deviceSettings.defaultCwd(backend)
        keepAwake(key)
        val session = spec.sessionId
        if (spec.newSession || session == null) {
            launch(
                records,
                spec,
                manual,
                now,
                Conversation(
                    conversations,
                    spec.cwd ?: defaultCwd,
                    sessionId = null,
                    title = spec.name,
                    backend = backend,
                    harness = spec.harness,
                ),
                fresh = true,
            )
            return null
        }
        val open = conversations.findConversation(session)?.takeIf { !it.isReleased }
        if (open != null) {
            if (!idle(open)) {
                releaseWakeLock(key)
                return skip(records, spec.id, Strings.scheduleSkipBusy())
            }
            launch(records, spec, manual, now, open, fresh = false)
            return null
        }
        // 接着原来的会话：先查出记录在哪、当时的工作目录（--resume 在原目录下才找得到），历史也一并载入
        starting.add(key)
        thread(name = "zeta-schedule", isDaemon = true) {
            val found = sessionList.find(listOf(session), backend)
            main.post {
                starting.remove(key)
                launchResumed(records, spec, manual, now, found)
            }
        }
        return null
    }

    /** 在主线程上：查过了原来的会话 [found]（null 是没查成），接着它跑；被删了就另开一个，以后接着新的这个。 任务这期间被删了就不跑。 */
    private fun launchResumed(
        records: RunRecords,
        spec: RunSpec,
        manual: Boolean,
        now: Long,
        found: List<SessionSummary>?,
    ) {
        val key = key(records, spec.id)
        val named =
            spec.copy(
                name =
                    records.name(app, spec.id)
                        ?: run {
                            releaseWakeLock(key)
                            return
                        },
            )
        // 没查成不等于被删了：这次不跑，下次再查，不另开对话
        if (found == null) {
            releaseWakeLock(key)
            fail(records, named, manual, now, Strings.scheduleResumeLookupFailed())
            return
        }
        val summary = found.firstOrNull()
        val conversation =
            if (summary != null) {
                Conversation(
                    conversations,
                    summary.cwd.ifBlank { spec.cwd ?: deviceSettings.defaultCwd(spec.backend) },
                    summary.id,
                    named.name,
                    backend = spec.backend,
                    harness = summary.harness,
                )
            } else {
                // 原来的会话找不到了（被删了）：另开一个，以后接着新的这个
                Conversation(
                    conversations,
                    spec.cwd ?: deviceSettings.defaultCwd(spec.backend),
                    sessionId = null,
                    title = named.name,
                    backend = spec.backend,
                    harness = spec.harness,
                )
            }
        launch(records, named, manual, now, conversation, fresh = summary == null)
    }

    private fun launch(
        records: RunRecords,
        spec: RunSpec,
        manual: Boolean,
        now: Long,
        conversation: Conversation,
        fresh: Boolean,
    ) {
        val key = key(records, spec.id)
        if (bridgeProvider() == null) {
            releaseWakeLock(key)
            fail(records, spec, manual, now, deviceSettings.unavailableReason(spec.backend))
            return
        }
        // 接着已经开着的进程：说明进不了系统提示词（起进程时才给），附在指令后面一起发
        val prompt =
            spec.prompt.trim().let {
                if (conversation.isProcessAlive) it + "\n\n[Zeta] " + spec.hint else it
            }
        DiagLog.info(
            DiagTopic.Schedule,
            "开始跑后台任务（${records.kind}）：${spec.name}" +
                (if (manual) "（手动）" else "") +
                if (fresh) "，新对话" else "，接着原对话",
        )
        val run =
            Run(
                records,
                spec.id,
                conversation,
                prompt,
                now,
                manual,
                spec.newSession,
                fresh,
                UnattendedRun(spec.onlyOnChange),
            )
        runs[run.key] = run
        records.update(app, spec.id) {
            it.copy(lastRun = TaskRun(now, RunOutcome.Running, conversation.sessionId, "", manual))
        }
        main.postDelayed(run.timeout, runTimeoutMs)
        val bgSpec =
            HubBackgroundSendSpec(
                backend = spec.backend,
                cwd = conversation.cwd,
                sessionId = conversation.sessionId.orEmpty(),
                title = spec.name,
                harness = conversation.harness,
                model = spec.model.orEmpty(),
                hint = spec.hint,
                text = prompt,
                mode = spec.permissionMode,
                allowAll = Harnesses.allowAll(conversation.harness, spec.allowAll),
                rules = ScheduleTools.unattendedRules,
                unattended =
                    HubUnattendedSpec(
                        runId = run.key,
                        name = spec.name,
                        source = records.kind,
                        onlyOnChange = spec.onlyOnChange,
                    ),
            )
        val handle =
            conversations.runInBackground(
                BackgroundRunRequest(
                    conversation = conversation,
                    spec = bgSpec,
                    unattended = run.scope,
                ),
                RunObserver(run),
            )
        if (runs[run.key] === run) {
            run.handle = handle
        } else {
            handle?.close()
        }
    }

    private inner class RunObserver(private val run: Run) : BackgroundRunObserver {
        override fun onSendDone(convId: String?, error: String?) {
            releaseWakeLock(run.key)
            if (runs[run.key] !== run) return
            syncSession(run)
            syncPending(run)
            if (error != null) {
                finish(run, failureReason = error, forceFailure = true)
            } else if (canFinish(run)) {
                finish(run, failureReason = disconnectFailure(run.conversation))
            }
        }

        override fun onTurnFinished(stopped: Boolean, text: String, answer: String) {
            if (runs[run.key] !== run) return
            syncSession(run)
            run.lastTurnStopped = stopped
            if (answer.isNotEmpty()) run.lastTurnAnswer = answer
            if (canFinish(run)) {
                finish(run, turnStopped = run.lastTurnStopped, turnAnswer = run.lastTurnAnswer)
            }
        }

        override fun onStateChanged() {
            if (runs[run.key] !== run) return
            syncSession(run)
            if (canFinish(run)) {
                finish(
                    run,
                    turnStopped = run.lastTurnStopped,
                    turnAnswer = run.lastTurnAnswer,
                    failureReason = disconnectFailure(run.conversation),
                )
            }
        }

        override fun onPendingChanged() {
            if (runs[run.key] !== run) return
            syncPending(run)
            if (canFinish(run)) {
                finish(
                    run,
                    turnStopped = run.lastTurnStopped,
                    turnAnswer = run.lastTurnAnswer,
                    failureReason = disconnectFailure(run.conversation),
                )
            }
        }

        override fun onSessionChanged(from: String, to: String) {
            if (runs[run.key] !== run) return
            syncSession(run)
        }
    }

    private fun onTimeout(run: Run) {
        if (runs[run.key] !== run) return
        val name =
            run.records.name(app, run.id)
                ?: run.conversation.title.ifBlank { run.records.fallbackName }
        DiagLog.warn(DiagTopic.Schedule, "后台任务（${run.records.kind}）$name 等待结果超时，自动收尾")
        if (idle(run.conversation)) {
            finish(run)
        } else {
            val reason =
                run.conversation.status?.takeIf { it.isNotBlank() } ?: Strings.sshNoResponse()
            finish(run, failureReason = reason, forceFailure = true)
        }
    }

    private fun skip(records: RunRecords, id: String, reason: String): String {
        records.update(app, id) { it.copy(skips = it.skips + 1, lastSkip = nowMs()) }
        DiagLog.warn(
            DiagTopic.Schedule,
            "后台任务（${records.kind}）${records.name(app, id) ?: id} 跳过：$reason",
        )
        return reason
    }

    private fun fail(
        records: RunRecords,
        spec: RunSpec,
        manual: Boolean,
        now: Long,
        reason: String,
    ): String {
        DiagLog.error(DiagTopic.Schedule, "后台任务（${records.kind}）${spec.name} 没有运行：$reason")
        records.update(app, spec.id) {
            it.copy(lastRun = TaskRun(now, RunOutcome.Failed, null, reason, manual))
        }
        notify(
            key(records, spec.id),
            Strings.scheduleNotRunTitle(spec.name),
            reason,
            key = null,
        )
        return reason
    }

    /** 会话号一到就记下来：“上次运行”点进去、接着同一个对话都靠它（/clear 换了会话也跟着换）。 */
    private fun syncSession(run: Run) {
        val session = run.conversation.sessionId ?: return
        if (session == run.savedSession) return
        run.savedSession = session
        run.records.update(app, run.id) { record ->
            record.copy(
                lastRun =
                    record.lastRun?.takeIf { it.at == run.startedAt }?.copy(sessionId = session)
                        ?: record.lastRun,
                sessionId = if (run.newSession) record.sessionId else session,
            )
        }
    }

    /** 等用户确认时提醒一次（同一个请求号不重复发）。 */
    private fun syncPending(run: Run) {
        val conversation = run.conversation
        val pending = conversation.pending ?: return
        if (pending.requestId == run.scope.notifiedRequest) return
        run.scope.notifiedRequest = pending.requestId
        val name = run.records.name(app, run.id) ?: conversation.title
        if (!conversations.isWatching(conversation)) {
            notify(
                run.key,
                Strings.scheduleNeedsConfirmTitle(name),
                Strings.scheduleNeedsConfirmText(pending.noticeSaid()),
                conversation.openKey,
            )
        }
    }

    private fun canFinish(run: Run): Boolean =
        runs[run.key] === run && (run.conversation.isReleased || idle(run.conversation))

    private fun idle(conversation: Conversation): Boolean =
        !conversation.busy && conversation.pending == null && !conversation.rewinding

    private fun disconnectFailure(conversation: Conversation): String? =
        if (conversation.isReleased || !conversation.isConnected) Strings.coreConvHostLost()
        else null

    private fun finish(
        run: Run,
        turnStopped: Boolean = false,
        turnAnswer: String = "",
        failureReason: String? = null,
        forceFailure: Boolean = false,
    ) {
        if (runs.remove(run.key) !== run) return
        main.removeCallbacks(run.timeout)
        run.handle?.close()
        run.handle = null
        releaseWakeLock(run.key)
        val conversation = run.conversation
        if (conversation.unattended === run.scope) conversation.unattended = null
        val (raw, answer) =
            resolveOutcome(run, turnStopped, turnAnswer, failureReason, forceFailure)
        val (outcome, summary, alert) = run.scope.settle(raw, answer)
        val session = conversation.sessionId
        run.records.update(app, run.id) { record ->
            record.copy(
                lastRun =
                    TaskRun(
                        run.startedAt,
                        outcome,
                        session ?: record.lastRun?.takeIf { it.at == run.startedAt }?.sessionId,
                        summary,
                        run.manual,
                    ),
                sessionId = if (!run.newSession && session != null) session else record.sessionId,
            )
        }
        val current = run.records.name(app, run.id)
        val name = current ?: conversation.title.ifBlank { run.records.fallbackName }
        DiagLog.log(
            outcomeLevel(outcome),
            DiagTopic.Schedule,
            // 不记结果摘要：那是对话内容
            "后台任务（${run.records.kind}）$name 结束：" + outcome.label,
        )
        // 用户叫停的、没有变化的不提醒（上一次的结果通知留着：用户可能还没看到）；用户正看着这个对话也不必提醒；
        // 屏幕底部弹了结果卡片的不响铃
        if (alert && !conversations.isWatching(conversation)) {
            notify(
                run.key,
                if (outcome == RunOutcome.Done || outcome == RunOutcome.NoChange) name
                else Strings.scheduleNotFinishedTitle(name),
                summary.ifBlank { Strings.scheduleDoneText() },
                session ?: conversation.key,
                silent = showedResultCard(conversation),
            )
        }
        if (run.freshSession && session != null && current != null) {
            // 新开的会话按任务名起标题（侧栏里认得出是哪个任务、哪一次）
            val title = freshTitle(run, name)
            sessionList.lookup(session) { sessionList.rename(it, title) }
        }
    }

    private fun resolveOutcome(
        run: Run,
        turnStopped: Boolean,
        turnAnswer: String,
        failureReason: String?,
        forceFailure: Boolean,
    ): Pair<RunOutcome, String> {
        if (forceFailure && failureReason != null) {
            return RunOutcome.Failed to Schedules.preview(failureReason)
        }
        val (raw, answer) = Schedules.outcomeOf(run.conversation.items, run.prompt)
        return when {
            failureReason != null && (raw != RunOutcome.Done || answer.isEmpty()) ->
                RunOutcome.Failed to Schedules.preview(failureReason)
            turnStopped ->
                RunOutcome.Stopped to
                    Schedules.preview(answer.ifBlank { turnAnswer }).ifBlank {
                        Strings.scheduleStoppedSummary()
                    }
            raw == RunOutcome.Failed &&
                answer == Strings.scheduleNotSent() &&
                turnAnswer.isNotBlank() -> RunOutcome.Done to Schedules.preview(turnAnswer)
            else -> raw to answer
        }
    }

    /** 诊断日志里一次运行的结局记成什么级别：做完、没变化、被叫停是信息，别的是警告。 */
    private fun outcomeLevel(outcome: RunOutcome): DiagLevel =
        if (
            outcome == RunOutcome.Done ||
                outcome == RunOutcome.NoChange ||
                outcome == RunOutcome.Stopped
        )
            DiagLevel.Info
        else DiagLevel.Warn

    /** 这次新开的会话的标题：每次都开新会话的带上开始的时刻，好分出是哪一次。 */
    private fun freshTitle(run: Run, name: String): String =
        if (run.newSession)
            name +
                " · " +
                stamp().format(Instant.ofEpochMilli(run.startedAt).atZone(ZoneId.systemDefault()))
        else name

    // ---- 通知 ----

    /** 每一项一条（新的替换旧的），tag 是“来源:id”。[key] 是要打开的对话，null 时只打开 Zeta。[silent] 见 [Notifier.post]。 */
    private fun notify(
        tag: String,
        title: String,
        text: String,
        key: String?,
        silent: Boolean = false,
    ) {
        val open =
            if (key == null) Notifier.openAppIntent(app) else Notifier.conversationOpen(app, key)
        Notifier.post(
            app,
            tag,
            Notifier.ID_SCHEDULE,
            title,
            text,
            open,
            bigText = text,
            silent = silent,
        )
    }

    // ---- 小工具 ----

    private val wakeHolders = HashSet<String>()
    private var scheduleWakeLock: PowerManager.WakeLock? = null

    /** 闹钟送达到前台服务拿到自己的唤醒锁之间，别让设备睡回去。 */
    private fun keepAwake(holder: String) {
        wakeHolders.add(holder)
        runCatching {
            val current = scheduleWakeLock
            if (current?.isHeld == true) {
                current.acquire(2 * 60_000L)
                return
            }
            scheduleWakeLock =
                app.getSystemService(PowerManager::class.java)
                    .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "zeta:schedule")
                    .apply {
                        setReferenceCounted(false)
                        acquire(2 * 60_000L)
                    }
        }
    }

    private fun releaseWakeLock(holder: String) {
        wakeHolders.remove(holder)
        if (wakeHolders.isNotEmpty() || starting.isNotEmpty()) return
        runCatching { scheduleWakeLock?.let { if (it.isHeld) it.release() } }
        scheduleWakeLock = null
    }

    /** 新会话标题后面带的开始时刻，按界面语言写（存下来的标题用发起的这一端的语言，docs/i18n.md）。 */
    private fun stamp(): DateTimeFormatter =
        DateTimeFormatter.ofPattern(
            Strings.scheduleFreshTitleTimePattern(),
            Locale.forLanguageTag(UiLanguage.current),
        )

    companion object {
        /** 单次后台运行的超时兜底（防止远端静默断网导致运行记录永久停在 Running）。 */
        const val DEFAULT_RUN_TIMEOUT_MS = 30 * 60_000L

        private fun key(records: RunRecords, id: String) = records.kind + ":" + id

        /** 任务删掉时，它留下的通知一并收掉。 */
        fun clearNotification(context: Context, taskId: String) =
            clearNotification(context, ScheduleRecords, taskId)

        fun clearNotification(context: Context, records: RunRecords, id: String) {
            Notifier.cancel(context, key(records, id), Notifier.ID_SCHEDULE)
        }
    }
}
