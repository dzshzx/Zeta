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

    /** 超级岛与运行态通知步骤正文最大字符数。 */
    const val MAX_TEXT_CHARS = 64

    private val WHITESPACE_RUN = Regex("\\s+")
    private val DATE_SUFFIX = Regex("-20\\d{6}$")

    /** 按 Unicode 码点安全截断至 [maxChars] 个字符以内，合并空白且不破坏 emoji/代理对。 */
    fun safeTruncate(text: String, maxChars: Int): String {
        val clean = text.replace(WHITESPACE_RUN, " ").trim()
        if (maxChars <= 0 || clean.isEmpty()) return ""
        var count = 0
        var index = 0
        while (index < clean.length && count < maxChars) {
            val cp = clean.codePointAt(index)
            index += Character.charCount(cp)
            count++
        }
        if (index >= clean.length) return clean
        val limit = (maxChars - 1).coerceAtLeast(1)
        var cut = 0
        var kept = 0
        while (cut < clean.length && kept < limit) {
            val cp = clean.codePointAt(cut)
            cut += Character.charCount(cp)
            kept++
        }
        return clean.substring(0, cut).trimEnd() + "…"
    }

    /** 提炼精简模型名：优先中枢算好的 `composerModel.chosenName`，其次精简 `reportedModel`/`model`，过滤 `default`。 */
    fun compactModelLabel(
        chosenName: String,
        reportedModel: String? = null,
        model: String? = null,
    ): String {
        val chosen = chosenName.trim()
        if (chosen.isNotEmpty() && !chosen.equals("default", ignoreCase = true)) {
            return safeTruncate(chosen, MAX_TITLE_CHARS)
        }
        val raw =
            (reportedModel ?: model)?.trim()?.takeIf {
                it.isNotEmpty() && !it.equals("default", ignoreCase = true)
            } ?: return ""
        val stripped = raw.replace(DATE_SUFFIX, "")
        return safeTruncate(stripped, MAX_TITLE_CHARS)
    }

    /**
     * 运行态四级精简标题（绝不暴露用户提问原文）：
     * 1. 定时任务/通知触发名 [scheduleName]
     * 2. 当前模型精简名 [modelLabel]
     * 3. 工具短名 [Harnesses.shortTitle]
     * 4. 兜底 `"Zeta"`
     */
    fun resolveRunTitle(
        scheduleName: String? = null,
        modelLabel: String = "",
        harness: String = "",
    ): String {
        val scheduled = scheduleName?.trim()?.takeIf { it.isNotEmpty() }
        if (scheduled != null) return safeTruncate(scheduled, MAX_TITLE_CHARS)
        val model = modelLabel.trim().takeIf { it.isNotEmpty() }
        if (model != null) return safeTruncate(model, MAX_TITLE_CHARS)
        val tool =
            harness
                .trim()
                .takeIf { it.isNotEmpty() }
                ?.let { runCatching { Harnesses.shortTitle(it) }.getOrNull() }
                ?.trim()
                ?.takeIf { it.isNotEmpty() }
        if (tool != null) return safeTruncate(tool, MAX_TITLE_CHARS)
        return "Zeta"
    }

    /**
     * 对话 [key] 这一轮从 [startedAt] 开始、当前步骤是 [step] 时通知上的样子。 U7a=B：并行任务 >1 时主标题直接展示 `{count}
     * 个任务运行中`；单任务走四级精简标题，绝不泄漏用户提问。
     */
    fun status(
        key: String,
        scheduleName: String? = null,
        modelLabel: String = "",
        harness: String = "",
        step: Step,
        startedAt: Long,
        runningCount: Int = 1,
    ) =
        LiveStatus(
            key = key,
            title =
                if (runningCount > 1) Strings.coreLiveRunningTasks(runningCount)
                else resolveRunTitle(scheduleName, modelLabel, harness),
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

    /** 回答进行中（上超级岛、走秒）。 */
    data class Progress(val live: LiveStatus) : AgentFocus {
        override val key: String
            get() = live.key
    }
}

/**
 * 前台服务那唯一一条通知要显示的状态：有事要保活时常驻，[focus] 非空时直接用这条通知承接超级岛（等你确认或回答进行中）， 为空时退回安静的普通保活通知；[busy]
 * 决定普通保活时的标题，[wakeLock] 决定是否持有唤醒锁，[running] 是正在回答的对话。
 */
internal data class StatusNotice(
    val active: Boolean,
    val busy: Boolean,
    val running: List<String>,
    val wakeLock: Boolean = busy,
    val focus: AgentFocus? = null,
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
