package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.i18n.coreSaid
import java.io.File
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull

/** 聊天列表里的一行。全部不可变，更新时整项替换。 */
@Immutable
sealed interface ChatItem {
    val id: String
}

/**
 * [files] 是随消息送到主机上的附件路径。[uuid] 是这条消息在会话记录里的 uuid；不知道时为 null。
 *
 * [forkable] 能从这一轮之后分支；[roundLast] 是这一轮的操作行挂在哪一项下面，为 null 时只能从这条消息的菜单操作。
 *
 * [peer] 不为 null 时这条是另一个会话发来的（会话互通），值是发信会话的名字，[text] 是去掉外壳的正文；聊天页画成会话消息卡片，不挂用户消息的操作。
 */
@Immutable
data class UserItem(
    override val id: String,
    val text: String,
    val images: List<ImageRef> = emptyList(),
    val files: List<String> = emptyList(),
    val uuid: String? = null,
    val turnId: String? = null,
    val forkable: Boolean = false,
    val roundLast: String? = null,
    val peer: String? = null,
    val peerSession: String? = null,
    val peerHarness: String? = null,
) : ChatItem

/** 聊天列表里的一轮，从用户消息 [user] 起到下一条用户消息之前。 */
@Immutable data class Turn(val user: UserItem)

/** 列表里的各轮，按顺序。 */
fun userTurns(items: List<ChatItem>): List<Turn> = items.filterIsInstance<UserItem>().map(::Turn)

/** 聊天里的一张图片，显示时才载入；[key] 兼作缓存键。 */
@Immutable
sealed interface ImageRef {
    val key: String

    /** 用户消息里的图是消息里这个附件（复制进主机的图片文件）的缩小图：气泡里两者画成一张。 */
    val original: String?
        get() = null

    /** 这张图是读图片的工具读到的，读的是这个文件（核心下发的 `read_from`）；不是时为 null。 */
    val readFrom: String?
        get() = null
}

/** 数据就在手边：刚发出的附件、实时收到的工具结果、data: 地址。 */
@Immutable
data class InlineImage(
    override val key: String,
    val base64: String,
    override val original: String? = null,
    override val readFrom: String? = null,
) : ImageRef

/**
 * 实时收到、条目里只带了键没带数据的图（打开对话时声明了 [ConvOptions.imageRefs]，核心推来的就是这样）：显示时经核心的 `conv.image` 按对话在核心里的标识
 * [conv]（conv.state 的 key）和图的键 [image] 取。[key] 就是图的键，和带着数据时的 [InlineImage] 一样。
 */
@Immutable
data class CoreImage(
    val conv: String,
    val image: String,
    override val original: String? = null,
    override val readFrom: String? = null,
) : ImageRef {
    override val key: String
        get() = image
}

/**
 * 存在会话记录里的图片，[ref] 是助手脚本给出的位置。[minEdge] 大于 0 时要的是短边不少于这么多像素的缩略图（`sessions.image` 的
 * `min_edge`），[maxEdge] 大于 0 时限制最长边上限（`max_edge`）；两者都为 0 时取原图，不同取法分开缓存。
 */
@Immutable
data class SessionImage(
    val file: String,
    val ref: String,
    override val original: String? = null,
    val maxEdge: Int = 0,
    override val readFrom: String? = null,
    val minEdge: Int = 0,
) : ImageRef {
    override val key: String
        get() =
            when {
                minEdge > 0 && maxEdge > 0 -> "s:$file:$ref@min$minEdge-max$maxEdge"
                minEdge > 0 -> "s:$file:$ref@min$minEdge"
                maxEdge > 0 -> "s:$file:$ref@$maxEdge"
                else -> "s:$file:$ref"
            }
}

/**
 * 主机上的一个图片文件（用户单轨上传或回答里 Markdown 引用的）；[version] 为核心采集的修改时刻与大小版本，文件覆写后用于刷新缓存。
 * 由核心给的文件信息（修改时刻是纳秒）自己拼时与核心的 `sessionproto.FormatFileVersion` 同格式，同一张图在回答里和文件预览里共用一份缓存。
 */
@Immutable
data class FileImage(
    val path: String,
    val version: String = "",
    override val original: String? = null,
    val maxEdge: Int = 0,
    val minEdge: Int = 0,
) : ImageRef {
    constructor(
        path: String,
        mtimeNano: Long,
        size: Long,
    ) : this(path, "${mtimeNano.toString(36)}-${size.toString(36)}")

    override val key: String
        get() {
            val base = if (version.isNotEmpty()) "f:$path@$version" else "f:$path"
            return when {
                minEdge > 0 && maxEdge > 0 -> "$base@min$minEdge-max$maxEdge"
                minEdge > 0 -> "$base@min$minEdge"
                maxEdge > 0 -> "$base@$maxEdge"
                else -> base
            }
        }
}

/**
 * 已经在手机上的图片文件（如从压缩包解出来的），直接从文件解码、保存和分享，原图不进内存。[name] 是给人看的文件名，[version] 是修改时间与大小，文件换了内容就是另一张图。
 * 只由界面拿自己写出的文件构造；会话内容里的路径一律是主机上的 [FileImage]，不得转成这一种。
 */
@Immutable
data class LocalImage(val file: File, val name: String, val version: String) : ImageRef {
    constructor(
        file: File,
        name: String,
    ) : this(file, name, "${file.lastModified().toString(36)}-${file.length().toString(36)}")

    override val key: String
        get() = "l:${file.path}@$version"
}

/** 回答里引用的网络图片。 */
@Immutable
data class RemoteImage(val url: String) : ImageRef {
    override val key: String
        get() = "u:$url"
}

/** 后端引擎报告的一个斜杠命令或技能（[kind] 为 "skill" 表示技能）。 */
@Immutable
data class SlashCommand(
    val name: String,
    val description: String,
    val argumentHint: String,
    val kind: String = "",
)

/** 回答或思考里解析出的一条 `conversation://` 会话引用（核心 `conversation_links`）。 */
@Immutable
data class ConversationLink(
    val id: String,
    val label: String = "",
    val exists: Boolean = true,
)

/** 一段回答拆出的 Markdown 图片结果（核心 `answer_images`）：[text] 是去掉已提取图片语法后的展示正文，[groups] 是按原文空白/正文分组后的图片列表。 */
@Immutable data class AnswerImages(val text: String, val groups: List<List<ImageRef>>)

@Immutable
data class AnswerItem(
    override val id: String,
    val text: String,
    val streaming: Boolean,
    val answerImages: AnswerImages? = null,
    val renderedText: String? = null,
    val conversationLinks: List<ConversationLink> = emptyList(),
) : ChatItem {
    /** 界面上排版的正文：优先使用核心改写链接后的正文，其次使用拆出的 Markdown 图片去图后正文，否则返回原 [text]。 */
    val displayText: String
        get() = renderedText?.takeIf { it.isNotEmpty() } ?: answerImages?.text ?: text
}

/**
 * 写给用户看的中间说明：带文字的思考块（代理在工具调用之间说它在做什么、接下来做什么），不折进工作组，同回答一样排正文， 但不带复制、朗读这些回答的操作（见 helper/transcript 的
 * KindThought）。
 */
@Immutable
data class ThoughtItem(
    override val id: String,
    val text: String,
    val streaming: Boolean,
    val renderedText: String? = null,
    val conversationLinks: List<ConversationLink> = emptyList(),
) : ChatItem {
    /** 界面上排版的正文：优先使用核心改写链接后的正文，否则返回原 [text]。 */
    val displayText: String
        get() = renderedText?.takeIf { it.isNotEmpty() } ?: text
}

/** 连续的思考与工具调用折叠成一组（界面上折叠显示为“思考 N 次 · 调用 N 个工具”）。 */
@Immutable
data class WorkItem(override val id: String, val steps: List<WorkStep>) : ChatItem {
    val running: Boolean
        get() = steps.any { it.running }
}

/** 核心约定的提示种类码（见 `helper/locales` 与 `docs/i18n.md`），统一在核心模型层集中定义，不在界面层散落裸字符串。 */
object NoticeCode {
    const val HOOK_CONTEXT = "noticeHookContext"
    const val COMPACTED = "noticeCompacted"
    const val AUTO_COMPACTED = "noticeAutoCompacted"
    const val COMPACTED_FROM = "noticeCompactedFrom"
    const val AUTO_COMPACTED_FROM = "noticeAutoCompactedFrom"

    internal val compactionCodes =
        setOf(COMPACTED, AUTO_COMPACTED, COMPACTED_FROM, AUTO_COMPACTED_FROM)
}

/** 上下文压缩成功提示携带的轻量元信息（不含摘要正文，正文经 `notice.detail` 按需懒加载）。 */
@Immutable
data class Compaction(
    val trigger: String = "",
    val preTokens: Long? = null,
    val postTokens: Long? = null,
    val postTokensExcludesSystem: Boolean = false,
    val coveredTurns: Int = 0,
    val hasSummary: Boolean = false,
) {
    companion object {
        fun of(o: JsonObject): Compaction =
            Compaction(
                trigger = o.str("trigger").orEmpty(),
                preTokens = o.long("pre_tokens"),
                postTokens = o.long("post_tokens"),
                postTokensExcludesSystem = o.bool("post_tokens_excludes_system") == true,
                coveredTurns = o.int("covered_turns") ?: 0,
                hasSummary = o.bool("has_summary") == true,
            )
    }
}

/**
 * 一条提示（出错、已停止等）。[code]、[args] 是核心自己说的提示的种类码和参数（核心文字表的键，docs/i18n.md），有码时按界面语言出字（[said]）； [text]
 * 是核心附带的源语言文字，没有码（CLI 给的原文）或这边不认识这个码时显示它。
 */
@Immutable
data class NoticeItem(
    override val id: String,
    val text: String,
    val error: Boolean,
    val code: String = "",
    val args: JsonObject? = null,
    val compaction: Compaction? = null,
) : ChatItem {
    /** 用界面语言说出来的文字。 */
    fun said(): String = coreSaid(code, args, text)

    val isCompaction: Boolean
        get() = !error && (compaction != null || code in NoticeCode.compactionCodes)

    val isHookContext: Boolean
        get() = code == NoticeCode.HOOK_CONTEXT
}

@Immutable
sealed interface WorkStep {
    val id: String
    val running: Boolean
    val startedAt: Long

    fun elapsedMs(now: Long): Long?
}

@Immutable
data class ThinkingStep(
    override val id: String,
    val text: String,
    override val running: Boolean,
    val seconds: Int?,
    override val startedAt: Long = 0L,
    /** 还在想时折叠起来的那一行，中枢已去掉 Markdown 标记；想完了或还没有可读内容时为空。 */
    val preview: String = "",
    /** 独立思考 token 数（实时与磁盘一致）。 */
    val thoughtTokens: Long = 0L,
    /** 是否为本次活跃会话实时产出的思考步（历史回放恒为 false，用于自动懒翻译门控）。 */
    val live: Boolean = false,
) : WorkStep {
    override fun elapsedMs(now: Long): Long? =
        if (running && startedAt > 0L) (now - startedAt).coerceAtLeast(0L) else null
}

enum class ToolStatus {
    Running,
    InProgress,
    Success,
    Failed,
}

/** 工具涉及的精确文件位置（含可选 1-based 行号）。 */
@Immutable data class ToolLocation(val path: String, val line: Int? = null)

/** 工具携带的实时或终态终端输出块。 */
@Immutable
data class ToolTerminalBlock(
    val terminalId: String,
    val command: String = "",
    val cwd: String = "",
    val output: String = "",
    val outputDelta: String = "",
    val truncated: Boolean = false,
    val exitCode: Int? = null,
    val signal: String = "",
    val running: Boolean = false,
)

@Immutable
data class ToolStep(
    override val id: String,
    val name: String,
    val input: JsonObject?,
    val status: ToolStatus,
    val result: String?,
    /** 工具结果里带的图片（读图片文件、截图类工具）。 */
    val images: List<ImageRef> = emptyList(),
    /** 改文件的工具改了什么、怎么画：核心下发的 `diff`。 */
    val diff: FileDiff? = null,
    /** 工具单次调用产生多份文件变更时完整保留的全部 Diff。 */
    val diffs: List<FileDiff> = emptyList(),
    /** 工具调用涉及的完整文件与行号位置列表。 */
    val locations: List<ToolLocation> = emptyList(),
    /** 工具调用携带的实时或终态终端块列表。 */
    val terminals: List<ToolTerminalBlock> = emptyList(),
    /** 参数里有长字符串被核心截断了（会话记录里读来的，截断处是 "\n…"），改文件的对比只画得出一部分。 */
    val clipped: Boolean = false,
    /** [result] 是核心写的话（已中断、命令没输出）时的种类码和参数（种类码即 helper/locales/zh-Hans.json 的键），按界面语言出字用。 */
    val resultCode: String = "",
    val resultArgs: JsonObject? = null,
    /** 这一步起了子代理（发起子代理的工具，或在子代理里跑的技能），点了进子代理查看页。核心定的。 */
    val subagent: Boolean = false,
    /** 工具调用开始与结束的时刻（Unix 毫秒），0 表示未知或尚未结束。 */
    override val startedAt: Long = 0L,
    val endedAt: Long = 0L,
    val look: ToolLook = ToolLook(),
    /** 只读文件工具在内联携带结果时由核心预解析的头尾预览（<=10 行）；精简推送时为 null。 */
    val fileActivityPreview: FileActivityView? = null,
) : WorkStep {
    /** 结果用界面语言说出来：核心写的按种类码出字，原样返回的照原文。 */
    fun resultSaid(): String? =
        if (resultCode.isEmpty()) result else coreSaid(resultCode, resultArgs, result.orEmpty())

    /** 结果的一句话，规则同中枢的 OutcomeSaid：结果是核心自己写的（已中断、已跳过）时按界面语言出字。 */
    fun outcomeSaid(): String =
        if (resultCode.isEmpty() || running) look.outcome
        else resultSaid().orEmpty().trim().lineSequence().first()

    /** 这一步关联的文件路径，由核心识别。 */
    val filePath: String
        get() = look.path.ifEmpty { locations.firstOrNull()?.path.orEmpty() }

    /** 工具调用的已执行或总耗时（毫秒）：还在跑时算到 [now]，已完成时算到 [endedAt]；缺少起止时刻时为 null。 */
    override fun elapsedMs(now: Long): Long? {
        if (startedAt <= 0L) return null
        if (running) return (now - startedAt).coerceAtLeast(0L)
        if (endedAt <= 0L || endedAt < startedAt) return null
        return endedAt - startedAt
    }

    override val running: Boolean
        get() = status == ToolStatus.Running || status == ToolStatus.InProgress
}

/** 历史会话的概要（来自各 harness 会话记录目录）。 */
@Immutable
data class SessionSummary(
    val id: String,
    val file: String,
    val cwd: String,
    val title: String,
    val preview: String,
    val updated: Long,
    /** 正被别的进程占用（比如终端或共享服务里开着）。 */
    val external: Boolean = false,
    /** 已归档：不在主列表里显示。 */
    val archived: Boolean = false,
    /** 会话记录在哪台远程主机上（[RemoteHost.id]）。 */
    val backend: String = "",
    /** 有还活着的 CLI 进程（Zeta 托管的、终端里的都算）；为假是已结束的会话，侧栏里灰着显示。 */
    val live: Boolean = true,
    /** 当前是否可由 Zeta 结束（由 Go 共用中枢统一计算；共享服务占用或已结束时为 false）。 */
    val canEnd: Boolean = live,
    /** [preview] 是核心写的（第一句话只有图）时它的种类码；是用户原话时为空。 */
    val previewCode: String = "",
    /** 这条会话由哪个工具托管（[Harnesses.ALL] 之一）。 */
    val harness: String = Harnesses.DEFAULT,
    /** 会话是否已置顶（由 Go 共用中枢投影时直接携带，未启用中枢桥时默认为 false）。 */
    val pinned: Boolean = false,
    /** 侧栏「复制链接」的文本（由 Go 共用中枢按会话状态生成）；没有会话号时为空。 */
    val sessionLink: String = "",
) {
    /** 预览用界面语言说出来：核心写的按种类码出字，用户原话照原样。 */
    val shownPreview: String
        get() = coreSaid(previewCode, null, preview)

    /** 置顶的设置里记它用的键（[pinKey]）。 */
    val pinKey: String
        get() = pinKey(backend, id)

    companion object {
        /** 置顶记的键：带主机编号和 /，各台主机的置顶分得开。 */
        fun pinKey(backend: String, id: String): String = "$backend/$id"
    }
}

/** 存下来的条目在哪台远程主机上（`backend`）；旧版在手机 Linux 里跑的（没写或写 `local`）是 null，读到就丢弃。 */
internal fun JsonObject.hostBackend(): String? =
    str("backend")?.takeIf { it.isNotBlank() && it != "local" }

fun JsonObject.str(key: String): String? = (this[key] as? JsonPrimitive)?.contentOrNull

fun JsonObject.obj(key: String): JsonObject? = this[key] as? JsonObject

fun JsonObject.arr(key: String): JsonArray? = this[key] as? JsonArray

/** [key] 数组里的字符串，不是字符串的项跳过；没有这个键时为空。 */
fun JsonObject.strings(key: String): List<String> =
    arr(key).orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull }

/** [key] 数组里的对象，不是对象的项跳过；没有这个键时为空。 */
fun JsonObject.objects(key: String): List<JsonObject> =
    arr(key).orEmpty().mapNotNull { it as? JsonObject }

fun JsonObject.int(key: String): Int? = (this[key] as? JsonPrimitive)?.intOrNull

fun JsonObject.bool(key: String): Boolean? = (this[key] as? JsonPrimitive)?.booleanOrNull

fun JsonObject.long(key: String): Long? = (this[key] as? JsonPrimitive)?.longOrNull

fun JsonObject.double(key: String): Double? = (this[key] as? JsonPrimitive)?.doubleOrNull
