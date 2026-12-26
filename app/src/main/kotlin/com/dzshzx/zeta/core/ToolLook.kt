package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.coreSaid
import java.util.concurrent.ConcurrentHashMap
import kotlin.coroutines.resume
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.json.JsonObject

/** 5 类只读文件工具标识（`stat` 协议预留），对应 `helper/transcript/fileactivity.go`。 */
enum class FileActivityKind(val wire: String) {
    Read("read"),
    Grep("grep"),
    Glob("glob"),
    ListDirectory("list_directory"),
    Stat("stat");

    companion object {
        fun fromWire(value: String?): FileActivityKind? = entries.firstOrNull { it.wire == value }
    }
}

/** 5 类只读文件工具在步骤列表携带的轻量计数元数据（`<120B`），不含正文。 */
@Immutable
data class FileActivity(
    val kind: FileActivityKind,
    val startLine: Int = 0,
    val endLine: Int = 0,
    val totalLines: Int = 0,
    val matchCount: Int = 0,
    val fileCount: Int = 0,
    val entryCount: Int = 0,
    val truncated: Boolean = false,
) {
    companion object {
        fun of(o: JsonObject): FileActivity? {
            val kind = FileActivityKind.fromWire(o.str("kind")) ?: return null
            return FileActivity(
                kind = kind,
                startLine = o.int("start_line") ?: 0,
                endLine = o.int("end_line") ?: 0,
                totalLines = o.int("total_lines") ?: 0,
                matchCount = o.int("match_count") ?: 0,
                fileCount = o.int("file_count") ?: 0,
                entryCount = o.int("entry_count") ?: 0,
                truncated = o.bool("truncated") == true,
            )
        }
    }
}

/** `read` 输出解析出的一行源码及行号（`num <= 0` 表示无行号）。 */
@Immutable
data class FileActivityReadLine(
    val num: Int = 0,
    val text: String = "",
) {
    companion object {
        fun of(o: JsonObject): FileActivityReadLine =
            FileActivityReadLine(
                num = o.int("num") ?: 0,
                text = o.str("text").orEmpty(),
            )
    }
}

/** `grep` 输出解析出的一条命中（`line <= 0` 表示仅文件路径）。 */
@Immutable
data class FileActivityGrepEntry(
    val path: String = "",
    val line: Int = 0,
    val col: Int = 0,
    val text: String = "",
) {
    companion object {
        fun of(o: JsonObject): FileActivityGrepEntry =
            FileActivityGrepEntry(
                path = o.str("path").orEmpty(),
                line = o.int("line") ?: 0,
                col = o.int("col") ?: 0,
                text = o.str("text").orEmpty(),
            )
    }
}

/** `list_directory` 输出解析出的单个目录或文件项。 */
@Immutable
data class FileActivityDirEntry(
    val name: String = "",
    val isDir: Boolean = false,
    val meta: String = "",
    val raw: String = "",
) {
    companion object {
        fun of(o: JsonObject): FileActivityDirEntry =
            FileActivityDirEntry(
                name = o.str("name").orEmpty(),
                isDir = o.bool("is_dir") == true,
                meta = o.str("meta").orEmpty(),
                raw = o.str("raw").orEmpty(),
            )
    }
}

/** `stat` 输出解析出的一行键值对（或纯文本行）。 */
@Immutable
data class FileActivityStatField(
    val key: String = "",
    val value: String = "",
) {
    companion object {
        fun of(o: JsonObject): FileActivityStatField =
            FileActivityStatField(
                key = o.str("key").orEmpty(),
                value = o.str("value").orEmpty(),
            )
    }
}

/** 从 JSON 对象数组 [key] 单次遍历解码对象项，缺失或为空时返回 [emptyList]。 */
inline fun <T> JsonObject.mapObjects(key: String, transform: (JsonObject) -> T): List<T> {
    val arr = arr(key) ?: return emptyList()
    if (arr.isEmpty()) return emptyList()
    val out = ArrayList<T>(arr.size)
    for (item in arr) {
        if (item is JsonObject) out.add(transform(item))
    }
    return out
}

/**
 * 5 类只读文件工具输出经核心统一解析后的结构化视图，对应 `helper/transcript/fileactivity.go`。 [omitted] == 0
 * 表示完整列表；[omitted] > 0 表示前 [headCount] 项为头部，其余为尾部，中间省略 [omitted] 项。
 */
@Immutable
data class FileActivityView(
    val kind: FileActivityKind,
    val empty: Boolean = false,
    val readLines: List<FileActivityReadLine> = emptyList(),
    val grepEntries: List<FileActivityGrepEntry> = emptyList(),
    val globPaths: List<String> = emptyList(),
    val dirEntries: List<FileActivityDirEntry> = emptyList(),
    val statFields: List<FileActivityStatField> = emptyList(),
    val headCount: Int = 0,
    val omitted: Int = 0,
) {
    /** 估算缓存字节占用（供 [ToolDetailCache] 使用）。 */
    internal fun estimatedBytes(): Long {
        var n = 64L
        for (l in readLines) n += 24L + l.text.length.toLong() * 2L
        for (e in grepEntries) n += 32L + (e.path.length + e.text.length).toLong() * 2L
        for (p in globPaths) n += 16L + p.length.toLong() * 2L
        for (d in dirEntries) n +=
            32L + (d.name.length + d.meta.length + d.raw.length).toLong() * 2L
        for (f in statFields) n += 24L + (f.key.length + f.value.length).toLong() * 2L
        return n
    }

    companion object {
        fun of(o: JsonObject): FileActivityView? {
            val kind = FileActivityKind.fromWire(o.str("kind")) ?: return null
            if (o.bool("empty") == true) {
                return FileActivityView(kind = kind, empty = true)
            }
            val headCount = o.int("head_count") ?: 0
            val omitted = o.int("omitted") ?: 0
            return when (kind) {
                FileActivityKind.Read ->
                    FileActivityView(
                        kind = kind,
                        readLines = o.mapObjects("read_lines", FileActivityReadLine::of),
                        headCount = headCount,
                        omitted = omitted,
                    )
                FileActivityKind.Grep ->
                    FileActivityView(
                        kind = kind,
                        grepEntries = o.mapObjects("grep_entries", FileActivityGrepEntry::of),
                        headCount = headCount,
                        omitted = omitted,
                    )
                FileActivityKind.Glob ->
                    FileActivityView(
                        kind = kind,
                        globPaths = o.strings("glob_paths"),
                        headCount = headCount,
                        omitted = omitted,
                    )
                FileActivityKind.ListDirectory ->
                    FileActivityView(
                        kind = kind,
                        dirEntries = o.mapObjects("dir_entries", FileActivityDirEntry::of),
                        headCount = headCount,
                        omitted = omitted,
                    )
                FileActivityKind.Stat ->
                    FileActivityView(
                        kind = kind,
                        statFields = o.mapObjects("stat_fields", FileActivityStatField::of),
                        headCount = headCount,
                        omitted = omitted,
                    )
            }
        }
    }
}

/**
 * 一次工具调用的样子，核心按工具名和参数算好、随工具步骤和工具确认下发（helper/transcript 的 Look）。这边照着画，不认工具名；展开后的详情不在这里，要看时用
 * [toolDetail] 取。
 */
@Immutable
data class ToolLook(
    /** 图标类别（terminal、file、edit……），认不出的当 wrench。 */
    val icon: String = "",
    /** 一行标题，中枢已按界面语言重填。 */
    val title: String = "",
    /** [title] 在核心文字表里的种类码和参数；标题是原文时为空。 */
    val titleCode: String = "",
    val titleArgs: JsonObject? = null,
    /** 手机工具去掉 `mcp__phone__` 后的名字；不是手机工具时为空。 */
    val phoneTool: String = "",
    /** 手机工具的参数不在参数顶层时的那份（Antigravity 经 call_mcp_tool 调的）；直接调的为 null，参数就是整份参数。 */
    val phoneArgs: JsonObject? = null,
    /** 读写文件工具操作的文件路径（Read、Write、Edit、MultiEdit 等），别的不填。 */
    val path: String = "",
    /** 属于哪类操作（read、search、run……），时间轴按它合并相邻的同类步骤；不参与合并的为空。 */
    val act: String = "",
    /** 标题旁的一行小字：命令有说明时是命令本身。 */
    val hint: String = "",
    /** 结果的一句话（命令输出的最后一行、失败的原因），核心挑好的；没什么可说的为空。 */
    val outcome: String = "",
    /** 核心是否保存着该步骤/确认的展开详情文本，点开时按 `conv.tool_detail` 懒加载。 */
    val hasDetail: Boolean = false,
    val resultInDetail: Boolean = false,
    /** 核心生成的详情内容指纹（精简推送下区分同步骤同状态的中间更新与终稿）。 */
    val detailVer: String = "",
    /** 核心指示该步骤此刻可通过 `conv.task_output` 旁路实时查看尾日志。 */
    val liveOutput: Boolean = false,
    /** 命令非零退出时的退出码（仅命令非零退出时由核心下发）。 */
    val exitCode: Int? = null,
    /** 5 类只读文件工具（read/grep/glob/list_directory/stat）的轻量计数元数据。 */
    val fileActivity: FileActivity? = null,
    /** `run_gui_task` 结束态是否为 `needs_user`（精简推送清空 `result` 时仍可用于胶囊快捷续跑）。 */
    val guiNeedsUser: Boolean = false,
    /** `run_gui_task` 失败结果中的备用视觉端点 ID（精简推送清空 `result` 时仍可用于失败卡片重试）。 */
    val guiStandbyId: String = "",
    /** `run_gui_task` 失败结果中的备用视觉端点显示名。 */
    val guiStandbyName: String = "",
) {
    /** 标题用界面语言说出来；核心没给标题时是「工具」。 */
    fun titleSaid(): String =
        coreSaid(titleCode, titleArgs, title).ifBlank { CoreStrings.chatToolGeneric() }

    /** 手机工具的参数：[phoneArgs]，没有时是这一步的整份参数 [input]。 */
    fun phoneInput(input: JsonObject?): JsonObject = phoneArgs ?: input ?: JsonObject(emptyMap())

    companion object {
        /** 从工具步骤或工具确认的 JSON 里读出来，没写的字段当零值。 */
        fun of(o: JsonObject): ToolLook =
            ToolLook(
                icon = o.str("icon").orEmpty(),
                title = o.str("title").orEmpty(),
                titleCode = o.str("title_code").orEmpty(),
                titleArgs = o.obj("title_args"),
                phoneTool = o.str("phone_tool").orEmpty(),
                phoneArgs = o.obj("phone_args"),
                path = o.str("path").orEmpty(),
                act = o.str("act").orEmpty(),
                hint = o.str("hint").orEmpty(),
                outcome = o.str("outcome").orEmpty(),
                hasDetail = o.bool("has_detail") == true,
                resultInDetail = o.bool("result_in_detail") == true,
                detailVer = o.str("detail_ver").orEmpty(),
                liveOutput = o.bool("live_output") == true,
                exitCode = o.int("exit_code")?.takeIf { it != 0 },
                fileActivity = o.obj("file_activity")?.let(FileActivity::of),
                guiNeedsUser = o.bool("gui_needs_user") == true,
                guiStandbyId = o.str("gui_standby_id").orEmpty(),
                guiStandbyName = o.str("gui_standby_name").orEmpty(),
            )
    }
}

/** `tool.detail` 返回的展开详情（文本、按需延迟取回的完整 Diff、文件工具结构化视图与全量截断信息）。 */
@Immutable
data class ToolDetailData(
    val text: String,
    val diff: FileDiff? = null,
    /** [text] 里排在结果前面的那段（命令、参数），没接结果或核心没分开给时为空。 */
    val head: String = "",
    /** 纯工具输出正文（已剥离 [head]），无结果时为空。 */
    val result: String = "",
    /** 5 类只读文件工具输出经核心解析后的结构化视图（`full=false` 为预览，`full=true` 为全量）。 */
    val fileActivityView: FileActivityView? = null,
    /** 返回内容是否因上限（256 KiB / 2000 行）被截断。 */
    val truncated: Boolean = false,
    /** 原始总行数（未知时为 0）。 */
    val totalLines: Int = 0,
    /** 原始总字节数（未知时为 0）。 */
    val totalBytes: Int = 0,
    /** 是否来自降级路径（如会话未打开时回退参数）；为 true 时仅本次展示使用，不写入缓存。 */
    val degraded: Boolean = false,
)

/** `notice.detail` 返回的压缩摘要 Markdown 与统计元信息。 */
@Immutable
data class NoticeDetailData(
    val summary: String = "",
    val available: Boolean = false,
    val truncated: Boolean = false,
    val trigger: String = "",
    val preTokens: Long? = null,
    val postTokens: Long? = null,
    val postTokensExcludesSystem: Boolean = false,
    val coveredTurns: Int = 0,
)

internal data class ToolDetailCacheKey(
    val langTag: String,
    val subagentId: String,
    val stepId: String,
    val promptId: String,
    val resultInDetail: Boolean = false,
    val detailVer: String = "",
    val full: Boolean = false,
)

/** 工具详情内存缓存：按估算字节数做 8 MiB LRU 淘汰，防止 L3 全量检视长期驻留导致 OOM。 */
internal class ToolDetailCache(
    val maxBytes: Long = DEFAULT_MAX_BYTES,
) {
    private class Entry(val data: ToolDetailData, val bytes: Long)

    private val lock = Any()
    private val entries = LinkedHashMap<ToolDetailCacheKey, Entry>(16, 0.75f, true)
    private val lookup = ConcurrentHashMap<ToolDetailCacheKey, Entry>()
    private var usedBytes: Long = 0L

    val sizeBytes: Long
        get() = synchronized(lock) { usedBytes }

    val entryCount: Int
        get() = synchronized(lock) { entries.size }

    /** 无锁读取缓存但不改变 LRU 访问顺序，供 Compose 重组热路径避免争锁与无效链表改写。 */
    fun peek(key: ToolDetailCacheKey): ToolDetailData? = lookup[key]?.data

    /** 仅刷新既有缓存条目的 LRU 访问顺序，供热路径在 LaunchedEffect 中异步维护热度。 */
    fun touch(key: ToolDetailCacheKey) {
        if (!lookup.containsKey(key)) return
        synchronized(lock) { entries[key] }
    }

    fun get(key: ToolDetailCacheKey): ToolDetailData? = synchronized(lock) { entries[key]?.data }

    fun put(key: ToolDetailCacheKey, data: ToolDetailData) {
        if (data.degraded) return
        val bytes = estimateBytes(data)
        synchronized(lock) {
            entries.remove(key)?.let { usedBytes -= it.bytes }
            lookup.remove(key)
            if (bytes > maxBytes) return
            val entry = Entry(data, bytes)
            entries[key] = entry
            lookup[key] = entry
            usedBytes += bytes
            val iter = entries.entries.iterator()
            while (usedBytes > maxBytes && iter.hasNext()) {
                val eldest = iter.next()
                usedBytes -= eldest.value.bytes
                lookup.remove(eldest.key)
                iter.remove()
            }
        }
    }

    fun clear() {
        synchronized(lock) {
            entries.clear()
            lookup.clear()
            usedBytes = 0L
        }
    }

    companion object {
        const val DEFAULT_MAX_BYTES: Long = 8L * 1024L * 1024L

        internal fun estimateBytes(data: ToolDetailData): Long {
            var n =
                64L +
                    data.text.length.toLong() * 2L +
                    data.head.length.toLong() * 2L +
                    data.result.length.toLong() * 2L
            data.fileActivityView?.let { n += it.estimatedBytes() }
            val diff = data.diff
            if (diff != null) {
                n += 64L + diff.path.length.toLong() * 2L
                for (hunk in diff.hunks) {
                    for (line in hunk.lines) {
                        n += 32L + line.text.length.toLong() * 2L
                    }
                }
            }
            return n
        }
    }
}

/**
 * 工具调用展开后的详情（整份参数、命令、Write 的整个文件、计划正文与按需延迟取回的完整 Diff），经中枢的 `tool.detail` 按界面语言算， [onResult]
 * 在主线程上拿到。当绑定到已打开对话且给出 [stepId] 或 [promptId] 时仅上传会话与编号，不回传完整 [input]；离线或兼容场景回退 [name]、[input]。
 * [full] 为 true 时请求全量检视（256 KiB / 2000 行硬护栏并按需回读远端原始 JSONL）。
 */
fun HubBridge.toolDetail(
    conversation: Conversation? = null,
    stepId: String = "",
    subagentId: String = "",
    promptId: String = "",
    name: String = "",
    input: JsonObject? = null,
    full: Boolean = false,
    onResult: (ToolDetailData?) -> Unit,
) {
    conversations.toolDetail(
        conversation = conversation,
        stepId = stepId,
        subagentId = subagentId,
        promptId = promptId,
        name = name,
        input = input,
        full = full,
        onResult = onResult,
    )
}

/** 同上，挂起等结果。 */
suspend fun HubBridge.toolDetail(
    conversation: Conversation? = null,
    stepId: String = "",
    subagentId: String = "",
    promptId: String = "",
    name: String = "",
    input: JsonObject? = null,
    full: Boolean = false,
): ToolDetailData? = suspendCancellableCoroutine { cont ->
    toolDetail(conversation, stepId, subagentId, promptId, name, input, full) {
        if (cont.isActive) cont.resume(it)
    }
}

/** 按需经中枢 `notice.detail` 懒加载压缩提示的摘要 Markdown 与统计元信息，[onResult] 在主线程上拿到。 */
fun HubBridge.noticeDetail(
    conversation: Conversation?,
    noticeId: String,
    onResult: (NoticeDetailData?) -> Unit,
) {
    conversations.noticeDetail(conversation, noticeId, onResult)
}

/** 同上，挂起等结果。 */
suspend fun HubBridge.noticeDetail(
    conversation: Conversation?,
    noticeId: String,
): NoticeDetailData? = suspendCancellableCoroutine { cont ->
    noticeDetail(conversation, noticeId) { if (cont.isActive) cont.resume(it) }
}
