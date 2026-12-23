package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.i18n.Strings

/*
 * 对话在回答或等待确认时，前台服务那唯一一条通知上显示的内容（由 TurnAlerts 选出，AgentService 发出）：
 * 显示当前步骤（和顶部胶囊同一句）并上小米超级岛（[FocusParam]），大岛左边是一个很短的词。
 * 这里是不碰 Android 的部分：写什么字、多久更新一次。
 */

/** 胶囊上那句当前步骤的类别。[short] 是超级岛大岛左边、息屏上的词，只放得下几个字。 */
enum class StepKind(private val shortText: () -> String) {
    FINISHED(Strings::coreStepShortFinished),
    CONTROLLING(Strings::coreStepShortControlling),
    PAUSED(Strings::coreStepShortPaused),
    ASKING(Strings::coreStepShortAsking),
    CONFIRMING(Strings::coreStepShortConfirming),

    /** 重试、压缩上下文这类临时状态。 */
    STATUS(Strings::coreStepShortStatus),
    ANSWERING(Strings::coreStepShortAnswering),

    /** 手机工具。 */
    PHONE(Strings::coreStepShortPhone),
    TOOL(Strings::coreStepShortTool),
    THINKING(Strings::coreStepShortThinking);

    /** 超级岛大岛左边、息屏上的词，只放得下几个字。 */
    val short: String
        get() = shortText()

    /** 停下来等用户（确认、回答、继续）：变成或不再是这种时马上更新通知，不节流。 */
    val needsUser: Boolean
        get() = this == CONTROLLING || this == PAUSED || this == ASKING || this == CONFIRMING
}

/** 胶囊上的一句当前步骤和它的类别。 */
@Immutable data class Step(val text: String, val kind: StepKind)

/** 对话在回答时前台服务通知上的内容。 */
@Immutable
data class LiveStatus(
    val key: String,
    val title: String,
    /** 正文：胶囊上的那句当前步骤。 */
    val text: String,
    val kind: StepKind,
    /** 这一轮开始的时间（墙上时钟），通知上据此走秒。 */
    val startedAt: Long,
    /** 同时正在回答的对话总数（超过 1 个时在正文后附注）。 */
    val runningCount: Int = 1,
) {
    /** 超级岛大岛左边、息屏上的词。 */
    val short: String
        get() = kind.short
}

internal object LiveUpdate {
    /** 超级岛与运行态通知主标题最大字符数（按 Unicode 码点安全截断，不拆代理对）。 */
    const val MAX_TITLE_CHARS = 24

    /** 多任务并行时主对话标题截断上限，为「· 共 N 个进行中」留足展示空间。 */
    const val MAX_MULTI_TITLE_CHARS = 16

    /** 超级岛与运行态通知步骤正文最大字符数。 */
    const val MAX_TEXT_CHARS = 64

    /** 按 Unicode 码点安全截断至 [maxChars] 个字符以内，合并空白且不破坏 emoji/代理对。 */
    fun safeTruncate(text: String, maxChars: Int): String {
        val clean = text.singleLine()
        if (maxChars <= 0 || clean.isEmpty()) return ""
        val keepLimit = (maxChars - 1).coerceAtLeast(1)
        var count = 0
        var index = 0
        var cut = 0
        while (index < clean.length) {
            val step = Character.charCount(clean.codePointAt(index))
            index += step
            count++
            if (count == keepLimit) cut = index
            if (count == maxChars) break
        }
        return if (index >= clean.length) clean else clean.substring(0, cut).trimEnd() + "…"
    }

    /** 运行态标题：定时任务/通知触发优先任务名，否则展示对话标题，均为空时回退「新对话」。 */
    fun resolveRunTitle(
        title: String = "",
        scheduleName: String? = null,
        maxChars: Int = MAX_TITLE_CHARS,
    ): String {
        val scheduled = scheduleName?.trim()?.takeIf { it.isNotEmpty() }
        if (scheduled != null) return safeTruncate(scheduled, maxChars)
        val cleanTitle = title.trim().takeIf { it.isNotEmpty() }
        if (cleanTitle != null) return safeTruncate(cleanTitle, maxChars)
        return Strings.coreUntitledConversation()
    }

    /** 格式化单/多任务展示标题：多任务时先按 [MAX_MULTI_TITLE_CHARS] 截断原始标题，再附加可选后缀与总数说明，避免裁断后缀。 */
    fun formatRunTitle(
        title: String = "",
        scheduleName: String? = null,
        runningCount: Int = 1,
        decorate: (String) -> String = { it },
    ): String {
        val resolved =
            resolveRunTitle(
                title = title,
                scheduleName = scheduleName,
                maxChars = if (runningCount > 1) MAX_MULTI_TITLE_CHARS else MAX_TITLE_CHARS,
            )
        val labeled = decorate(resolved)
        return if (runningCount > 1) Strings.coreRunningWithCount(labeled, runningCount)
        else labeled
    }

    /** 对话 [key] 这一轮从 [startedAt] 开始、当前步骤是 [step] 时通知上的样子。多任务并行时保留主对话标题并附加总数说明。 */
    fun status(
        key: String,
        title: String = "",
        scheduleName: String? = null,
        step: Step,
        startedAt: Long,
        runningCount: Int = 1,
    ) =
        LiveStatus(
            key = key,
            title =
                formatRunTitle(
                    title = title,
                    scheduleName = scheduleName,
                    runningCount = runningCount,
                ),
            text = safeTruncate(step.text, MAX_TEXT_CHARS),
            kind = step.kind,
            startedAt = startedAt,
            runningCount = runningCount,
        )

    /** 从 [old] 到 [new] 只是步骤文字、进度变了（同一个对话的同一轮、前后都不是在等用户）： 这种变化一轮里一秒好几次，要节流；其余的变化马上更新。 */
    fun minorChange(old: LiveStatus, new: LiveStatus): Boolean =
        old.key == new.key &&
            old.title == new.title &&
            old.startedAt == new.startedAt &&
            old.runningCount == new.runningCount &&
            !old.kind.needsUser &&
            !new.kind.needsUser
}

/** 前台服务那唯一一条通知当前承接的对话焦点；为 null 时退回安静的普通保活通知。 */
internal sealed interface AgentFocus {
    /** 点通知打开的对话标识。 */
    val key: String

    /** 停下来等用户确认或回答（最高优先级，上超级岛、带操作按钮）。 */
    data class Waiting(
        override val key: String,
        val requestId: String,
        val title: String,
        val text: String,
        val short: String,
        val right: String,
        val detail: String,
        val replies: List<AlertReply>,
        val silent: Boolean,
    ) : AgentFocus

    /** 回答进行中（上超级岛、走秒）。[silent] 为 true 时静默驻留不主动展开（常规步骤，或用户正看着该对话）。 */
    data class Progress(
        val live: LiveStatus,
        val silent: Boolean = !live.kind.needsUser,
    ) : AgentFocus {
        override val key: String
            get() = live.key
    }
}

/**
 * 前台服务那唯一一条通知要显示的状态：有事要保活时常驻，[focus] 非空时直接用这条通知承接超级岛（等你确认或回答进行中）， 为空时退回安静的普通保活通知；[busy]
 * 决定普通保活时的标题，[wakeLock] 决定是否持有唤醒锁，[runningText] 与 [runningCount] 是普通保活通知的进行中正文与对话数。
 */
internal data class StatusNotice(
    val active: Boolean,
    val busy: Boolean,
    val runningText: String? = null,
    val runningCount: Int = 0,
    val wakeLock: Boolean = busy,
    val focus: AgentFocus? = null,
    val phoneKeepAlive: Boolean = false,
)

/** 通知更新的节流：小变化（[minor] 判断）离上次发出不到 [intervalMs] 时先记下，到点再发最新的那份； 其余的变化马上发，和已发出的一样就不发。只在一个线程上用。 */
internal class Throttle<T : Any>(
    private val intervalMs: Long,
    private val minor: (published: T, next: T) -> Boolean,
) {
    /** 最近发出的那份。 */
    var published: T? = null
        private set

    private var publishedAt = 0L
    private var waiting: T? = null

    /** 新的状态 [next]（时刻 [now]，毫秒）：返回现在就要发的那份，不用发或要等时返回 null。 */
    fun offer(next: T, now: Long): T? {
        val last = published
        waiting = null
        if (next == last) return null
        if (last == null || !minor(last, next) || now - publishedAt >= intervalMs)
            return publish(next, now)
        waiting = next
        return null
    }

    /** 记下的那份到点了就返回它（算作已发出），否则返回 null。 */
    fun poll(now: Long): T? {
        val next = waiting ?: return null
        if (now - publishedAt < intervalMs) return null
        return publish(next, now)
    }

    /** 记下的那份还要等多久（毫秒）；没有记下的时为 null。 */
    fun dueIn(now: Long): Long? = waiting?.let {
        (publishedAt + intervalMs - now).coerceAtLeast(0L)
    }

    private fun publish(value: T, now: Long): T {
        published = value
        publishedAt = now
        waiting = null
        return value
    }
}
