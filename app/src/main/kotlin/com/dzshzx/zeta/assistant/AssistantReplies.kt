package com.dzshzx.zeta.assistant

import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.ImageBitmap
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.titleSaid

/** 浮窗上带着的屏幕：应用名、截图缩略图，以及用户是不是把它去掉了。 */
@Immutable
internal data class ScreenChip(
    val app: String,
    val thumbnail: ImageBitmap?,
    val removed: Boolean,
)

/**
 * 面板上显示的一份对话。[answerLength] 是最后一问之后回答正文（去掉首尾空白）的总字数，调用方拿它判断 Claude 开口没有；[questions]
 * 是提问的条数，变了说明又发出了一问，回答区据此恢复跟到底。
 */
@Immutable
internal data class ReplyView(
    val entries: List<ReplyEntry>,
    val busy: Boolean,
    val answerLength: Int,
    val questions: Int = 0,
)

/** 面板里的一行。[key] 在一份对话里唯一，排版时用它认出同一行。 */
@Immutable
internal sealed interface ReplyEntry {
    val key: String

    /** 用户的一问；[screen] 只在全对话的第一问上有。 */
    data class Question(override val key: String, val text: String, val screen: ScreenChip?) :
        ReplyEntry

    /** 一组思考和工具调用，折叠成一行。 */
    data class Work(val item: WorkItem) : ReplyEntry {
        override val key: String
            get() = item.id
    }

    /** 一段回答正文。 */
    data class Answer(val item: AnswerItem) : ReplyEntry {
        override val key: String
            get() = item.id
    }

    /** 写给用户看的中间说明。 */
    data class Thought(val item: ThoughtItem) : ReplyEntry {
        override val key: String
            get() = item.id
    }

    /** 对话里的出错提示。 */
    data class Problem(val item: NoticeItem) : ReplyEntry {
        override val key: String
            get() = item.id
    }

    /** 状态行：正在分析、等用户处理、本轮没有回复。[attention] 为真时要用户去 Zeta 里处理。 */
    data class Status(
        override val key: String,
        val text: String,
        val active: Boolean,
        val attention: Boolean = false,
    ) : ReplyEntry
}

/** 把对话条目整理成面板上的几行。纯函数：同样的输入每次得到相等的结果。 */
internal object AssistantReplies {
    /** 对话还没开起来时先显示的那一问的 key；条目 id 由核心生成，不含空格，撞不上。 */
    private const val ASKING_KEY = "assistant asking"

    /** 状态行的 key。 */
    private const val STATUS_KEY = "assistant status"

    fun view(
        items: List<ChatItem>,
        busy: Boolean,
        waitingFor: String?,
        screen: ScreenChip? = null,
        asking: String? = null,
    ): ReplyView {
        val entries = ArrayList<ReplyEntry>(items.size + 2)
        // 带上的屏幕只画在全对话的第一问上
        var firstScreen = screen
        for (item in items) {
            val entry = entryOf(item, firstScreen) ?: continue
            if (entry is ReplyEntry.Question) firstScreen = null
            entries += entry
        }
        if (asking != null) entries += ReplyEntry.Question(ASKING_KEY, asking, firstScreen)
        val tail = entries.drop(entries.indexOfLast { it is ReplyEntry.Question } + 1)
        statusOf(tail, busy, waitingFor)?.let(entries::add)
        return ReplyView(
            entries = entries,
            busy = busy,
            answerLength =
                tail.filterIsInstance<ReplyEntry.Answer>().sumOf { trimmedLength(it.item.text) },
            questions = entries.count { it is ReplyEntry.Question },
        )
    }

    private fun entryOf(item: ChatItem, screen: ScreenChip?): ReplyEntry? =
        when (item) {
            is UserItem -> ReplyEntry.Question(item.id, ScreenDigest.question(item.text), screen)
            is WorkItem -> item.takeIf { it.steps.isNotEmpty() }?.let(ReplyEntry::Work)
            is AnswerItem ->
                item.takeIf { it.streaming || it.text.isNotBlank() }?.let(ReplyEntry::Answer)
            is ThoughtItem -> ReplyEntry.Thought(item)
            is NoticeItem -> item.takeIf { it.error }?.let(ReplyEntry::Problem)
        }

    /** 最后一问之后（[tail]）要不要再加一行状态，加什么。 */
    private fun statusOf(tail: List<ReplyEntry>, busy: Boolean, waitingFor: String?): ReplyEntry? =
        when {
            waitingFor != null ->
                ReplyEntry.Status(
                    STATUS_KEY,
                    Strings.assistantWaitingFor(waitingFor),
                    active = false,
                    attention = true,
                )
            busy && !speaking(tail.lastOrNull()) ->
                ReplyEntry.Status(STATUS_KEY, WorkSummary.ANALYZING, active = true)
            !busy && tail.none { it is ReplyEntry.Answer || it is ReplyEntry.Problem } ->
                ReplyEntry.Status(STATUS_KEY, Strings.assistantNoAnswer(), active = false)
            else -> null
        }

    /** 这一行自己就说明了 Claude 正在干什么：回答、正在写的中间说明、还有步骤在跑的工作组。 */
    private fun speaking(last: ReplyEntry?): Boolean =
        when (last) {
            is ReplyEntry.Answer -> true
            is ReplyEntry.Thought -> last.item.streaming
            is ReplyEntry.Work -> last.item.running
            else -> false
        }
}

/** 工作组标题行的文字：在跑时说正在做哪一步，做完了数思考和工具调用的次数。 */
internal object WorkSummary {
    /** 「正在分析任务」，按当前界面语言取。 */
    val ANALYZING: String
        get() = Strings.assistantAnalyzing()

    fun text(item: WorkItem): String {
        val tools = item.steps.filterIsInstance<ToolStep>()
        when (val running = item.steps.lastOrNull { it.running }) {
            is ToolStep -> return Strings.assistantWorkingStep(tools.size, running.titleSaid())
            null -> Unit
            else -> return ANALYZING
        }
        val thoughts = item.steps.count { it is ThinkingStep }
        val failed = tools.count { it.status == ToolStatus.Failed }
        val parts = buildList {
            if (thoughts > 0) add(Strings.assistantThoughtTimes(thoughts))
            if (tools.isNotEmpty()) add(Strings.assistantToolCalls(tools.size))
            if (failed > 0) add(Strings.assistantToolsFailed(failed))
        }
        return if (parts.isEmpty()) Strings.assistantAnalyzed() else parts.joinToString(" · ")
    }
}

/** 去掉首尾空白后的字符数，不分配新串。 */
private fun trimmedLength(text: String): Int {
    var start = 0
    var end = text.length
    while (start < end && text[start] <= ' ') start++
    while (end > start && text[end - 1] <= ' ') end--
    return end - start
}
