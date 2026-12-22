package com.dzshzx.zeta.ui.chat

import android.os.SystemClock
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.RemoteFileListing
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PickerList
import com.dzshzx.zeta.ui.components.miuix.PickerRow
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.collectLatest
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
data class MentionFileEntry(
    val relativePath: String,
    val name: String,
    val isDir: Boolean = false,
)

@Immutable
data class ComposerMentionState(
    val query: String = "",
    val suggestions: List<MentionFileEntry> = emptyList(),
)

internal data class FileMentionTrigger(
    val atIndex: Int,
    val caretIndex: Int,
    val query: String,
)

internal class FileMentionController(
    val state: ComposerMentionState,
    val onPick: (MentionFileEntry) -> Unit,
)

internal val MentionIgnoredDirs = setOf(".git", "node_modules", "build", ".gradle")
internal const val MAX_MENTION_DEPTH = 2
internal const val MAX_MENTION_ENTRIES = 500
internal const val MENTION_CACHE_TTL_MS = 30_000L
internal const val MENTION_EMPTY_COOLDOWN_MS = 5_000L
internal const val MAX_MENTION_RESULTS = 20

/**
 * 解析输入框光标处的 `@<query>` 文件引用触发区间：
 * - 光标必须折叠且紧跟 `@<query>`；
 * - `<query>` 内不含空白字符；
 * - `@` 位于文首或紧跟空白字符之后（避免邮箱地址 `user@example.com` 误触发）。
 */
internal fun parseMentionTrigger(text: String, cursor: TextRange): FileMentionTrigger? {
    if (!cursor.collapsed || cursor.start <= 0 || cursor.start > text.length) return null
    var i = cursor.start - 1
    while (i >= 0) {
        val ch = text[i]
        if (ch.isWhitespace() || ch == '\u00A0') return null
        if (ch == '@') {
            val prev = if (i > 0) text[i - 1] else null
            if (prev != null && !prev.isWhitespace() && prev != '\u00A0') return null
            return FileMentionTrigger(
                atIndex = i,
                caretIndex = cursor.start,
                query = text.substring(i + 1, cursor.start),
            )
        }
        i--
    }
    return null
}

/** 用选中的 `@relativePath ` 替换触发区间并返回替换后的文本与光标位置。 */
internal fun applyFileMention(
    text: String,
    trigger: FileMentionTrigger,
    relativePath: String,
): Pair<String, Int> {
    val hasTrailingSpace = text.getOrNull(trigger.caretIndex) == ' '
    val inserted = if (hasTrailingSpace) "@$relativePath" else "@$relativePath "
    val nextText =
        text.substring(0, trigger.atIndex) + inserted + text.substring(trigger.caretIndex)
    val nextCaret = trigger.atIndex + 1 + relativePath.length + 1
    return nextText to nextCaret.coerceAtMost(nextText.length)
}

/**
 * 子序列模糊打分器：
 * - 阶梯权重严格满足：**文件名（basename）前缀 > 分段边界匹配 > 全路径子序列匹配**；
 * - 不匹配返回 `-1`。
 */
internal fun scoreMentionEntry(query: String, entry: MentionFileEntry): Int {
    val depth = entry.relativePath.count { it == '/' }
    val q = query.trim()
    if (q.isEmpty()) {
        return 10_000 - depth * 100 - if (entry.isDir) 1 else 0
    }
    val name = entry.name
    val path = entry.relativePath
    val dirPenalty = if (entry.isDir) 20 else 0
    // Tier 3: 文件名前缀命中（完全一致再加权）
    if (name.startsWith(q, ignoreCase = true)) {
        val exactBonus = if (name.length == q.length) 2_000 else 0
        return 30_000 + exactBonus - (name.length - q.length) * 4 - depth * 12 - dirPenalty
    }
    // Tier 2A: 任意分段边界开始的连续子串命中（文件名内边界高于目录段边界）
    val basenameSegIdx = findSegmentPrefixIndex(name, q)
    if (basenameSegIdx >= 0) {
        return 26_000 - basenameSegIdx * 10 - (name.length - q.length) * 3 - depth * 12 - dirPenalty
    }
    val pathSegIdx = findSegmentPrefixIndex(path, q)
    if (pathSegIdx >= 0) {
        return 22_000 - pathSegIdx * 6 - (path.length - q.length) * 2 - depth * 12 - dirPenalty
    }
    // Tier 2B: 文件名内子序列命中（驼峰/符号边界优先）
    val basenameMatch = matchSubsequence(q, name)
    if (basenameMatch != null) {
        val boundaryBonus = if (basenameMatch.allBoundaries) 2_000 else 0
        return 16_000 +
            boundaryBonus +
            basenameMatch.boundaries * 120 +
            basenameMatch.consecutive * 70 - basenameMatch.gaps * 8 - depth * 12 - dirPenalty
    }
    // Tier 1: 全路径子序列命中（连续与边界加权、分散空隙扣分）
    val pathMatch = matchSubsequence(q, path) ?: return -1
    val boundaryBonus = if (pathMatch.allBoundaries && pathMatch.gaps <= q.length) 1_500 else 0
    return 5_000 + boundaryBonus + pathMatch.boundaries * 100 + pathMatch.consecutive * 80 -
        pathMatch.gaps * 12 -
        depth * 10 -
        dirPenalty
}

private fun findSegmentPrefixIndex(target: String, query: String): Int {
    var pos = 0
    while (pos <= target.length - query.length) {
        val idx = target.indexOf(query, startIndex = pos, ignoreCase = true)
        if (idx < 0) return -1
        if (isSegmentBoundary(target, idx)) return idx
        pos = idx + 1
    }
    return -1
}

internal fun rankMentionEntries(
    query: String,
    entries: List<MentionFileEntry>,
    limit: Int = MAX_MENTION_RESULTS,
): List<MentionFileEntry> {
    if (entries.isEmpty() || limit <= 0) return emptyList()
    return entries
        .asSequence()
        .mapNotNull { entry ->
            val score = scoreMentionEntry(query, entry)
            if (score >= 0) entry to score else null
        }
        .sortedWith(
            compareByDescending<Pair<MentionFileEntry, Int>> { it.second }
                .thenBy { it.first.relativePath.length }
                .thenBy { it.first.relativePath.lowercase() },
        )
        .take(limit)
        .map { it.first }
        .toList()
}

private data class SubsequenceScore(
    val boundaries: Int,
    val consecutive: Int,
    val gaps: Int,
    val allBoundaries: Boolean,
)

private fun matchSubsequence(query: String, target: String): SubsequenceScore? {
    val qLen = query.length
    val tLen = target.length
    if (qLen == 0) return SubsequenceScore(0, 0, 0, allBoundaries = true)
    if (qLen > tLen) return null

    // 先验证是否存在从后往前可回溯的完整子序列，记录每个 query 字符最晚可匹配位置，以便在贪心选边界时保证后续仍可匹配完
    val latest = IntArray(qLen)
    var ti = tLen - 1
    for (qi in qLen - 1 downTo 0) {
        val want = query[qi].lowercaseChar()
        while (ti >= 0 && target[ti].lowercaseChar() != want) ti--
        if (ti < 0) return null
        latest[qi] = ti
        ti--
    }

    var searchFrom = 0
    var prevPos = -2
    var boundaries = 0
    var consecutive = 0
    var gaps = 0
    for (qi in 0 until qLen) {
        val want = query[qi].lowercaseChar()
        val limit = latest[qi]
        var firstPos = -1
        var boundaryPos = -1
        var consecutivePos = -1
        for (pos in searchFrom..limit) {
            if (target[pos].lowercaseChar() != want) continue
            if (firstPos < 0) firstPos = pos
            if (pos == prevPos + 1 && consecutivePos < 0) consecutivePos = pos
            if (isSegmentBoundary(target, pos)) {
                boundaryPos = pos
                break
            }
        }
        val chosen =
            when {
                boundaryPos >= 0 -> boundaryPos
                consecutivePos >= 0 -> consecutivePos
                else -> firstPos
            }
        if (chosen < 0) return null
        if (isSegmentBoundary(target, chosen)) boundaries++
        if (chosen == prevPos + 1) consecutive++
        else if (prevPos >= 0) gaps += (chosen - prevPos - 1)
        prevPos = chosen
        searchFrom = chosen + 1
    }
    return SubsequenceScore(
        boundaries = boundaries,
        consecutive = consecutive,
        gaps = gaps,
        allBoundaries = boundaries == qLen,
    )
}

private fun isSegmentBoundary(text: String, index: Int): Boolean {
    if (index == 0) return true
    val prev = text[index - 1]
    if (prev == '/' || prev == '\\' || prev == '_' || prev == '-' || prev == '.' || prev == ' ') {
        return true
    }
    val ch = text[index]
    return ch.isUpperCase() && prev.isLowerCase()
}

internal class FileMentionCache(
    private val clockMs: () -> Long = SystemClock::elapsedRealtime,
    private val ttlMs: Long = MENTION_CACHE_TTL_MS,
    private val emptyCooldownMs: Long = MENTION_EMPTY_COOLDOWN_MS,
    private val dispatcher: CoroutineDispatcher = Dispatchers.IO,
) {
    private data class CachedList(
        val fetchedAtMs: Long,
        val entries: List<MentionFileEntry>,
        val ttlMs: Long,
    )

    private val lock = Any()
    private val fetchScope = CoroutineScope(SupervisorJob() + dispatcher)
    private val store = LinkedHashMap<Pair<String, String>, CachedList>()
    private val inFlight = HashMap<Pair<String, String>, Deferred<List<MentionFileEntry>>>()

    fun get(backend: String, cwd: String): List<MentionFileEntry>? =
        synchronized(lock) {
            val key = backend to cwd
            val item = store[key] ?: return null
            if (clockMs() - item.fetchedAtMs >= item.ttlMs) {
                store.remove(key)
                return null
            }
            item.entries
        }

    fun put(backend: String, cwd: String, entries: List<MentionFileEntry>) {
        val entryTtl = if (entries.isEmpty()) emptyCooldownMs else ttlMs
        putWithTtl(backend, cwd, entries, entryTtl)
    }

    private fun putWithTtl(
        backend: String,
        cwd: String,
        entries: List<MentionFileEntry>,
        entryTtl: Long,
    ) {
        synchronized(lock) {
            if (store.size >= MAX_CACHED_ROOTS) {
                store.entries.firstOrNull()?.let { store.remove(it.key) }
            }
            store[backend to cwd] = CachedList(clockMs(), entries, entryTtl)
        }
    }

    /**
     * 同 `(backend, cwd)` 在途单飞去重：连续敲键触发多次 `collectLatest` 仅执行一次远程 BFS 抓取， 后来的敲键直接共享同一在途
     * [Deferred]；空目录或抓取失败写入短冷却（[emptyCooldownMs]）防重复刷屏。
     */
    suspend fun getOrFetch(
        backend: String,
        cwd: String,
        loader: suspend () -> List<MentionFileEntry>,
    ): List<MentionFileEntry> {
        get(backend, cwd)?.let {
            return it
        }
        val key = backend to cwd
        val deferred =
            synchronized(lock) {
                store[key]?.let { item ->
                    if (clockMs() - item.fetchedAtMs < item.ttlMs) return item.entries
                    store.remove(key)
                }
                inFlight[key]?.takeIf { !it.isCancelled }
                    ?: run {
                        lateinit var created: Deferred<List<MentionFileEntry>>
                        created =
                            fetchScope.async(dispatcher) {
                                val fetched =
                                    try {
                                        loader()
                                    } catch (ce: CancellationException) {
                                        throw ce
                                    } catch (_: Throwable) {
                                        emptyList()
                                    }
                                val entryTtl = if (fetched.isEmpty()) emptyCooldownMs else ttlMs
                                synchronized(lock) {
                                    if (store.size >= MAX_CACHED_ROOTS) {
                                        store.entries.firstOrNull()?.let { store.remove(it.key) }
                                    }
                                    store[key] = CachedList(clockMs(), fetched, entryTtl)
                                    if (inFlight[key] === created) inFlight.remove(key)
                                }
                                fetched
                            }
                        inFlight[key] = created
                        created.invokeOnCompletion {
                            synchronized(lock) {
                                if (inFlight[key] === created) inFlight.remove(key)
                            }
                        }
                        created
                    }
            }
        return deferred.await()
    }

    fun clear() =
        synchronized(lock) {
            store.clear()
            inFlight.values.forEach { it.cancel() }
            inFlight.clear()
        }

    private companion object {
        const val MAX_CACHED_ROOTS = 16
    }
}

private val SharedFileMentionCache = FileMentionCache()

internal suspend fun crawlRemoteMentionFiles(
    backend: String,
    cwd: String,
    fetch: suspend (backend: String, path: String) -> Result<RemoteFileListing>,
    maxDepth: Int = MAX_MENTION_DEPTH,
    maxEntries: Int = MAX_MENTION_ENTRIES,
): List<MentionFileEntry> {
    val root = cwd.trim().let { if (it.length > 1) it.trimEnd('/') else it }
    if (root.isEmpty()) return emptyList()
    val results = ArrayList<MentionFileEntry>()
    val queue = ArrayDeque<Triple<String, String, Int>>()
    queue.addLast(Triple(root, "", 0))
    while (queue.isNotEmpty() && results.size < maxEntries) {
        currentCoroutineContext().ensureActive()
        val (dirPath, relPrefix, depth) = queue.removeFirst()
        val listing = fetch(backend, dirPath).getOrNull() ?: continue
        for (entry in listing.entries) {
            if (results.size >= maxEntries) break
            if (entry.isDir && entry.name in MentionIgnoredDirs) continue
            val relPath = if (relPrefix.isEmpty()) entry.name else "$relPrefix/${entry.name}"
            results +=
                MentionFileEntry(relativePath = relPath, name = entry.name, isDir = entry.isDir)
            if (entry.isDir && depth < maxDepth) {
                val childPath = if (dirPath == "/") "/${entry.name}" else "$dirPath/${entry.name}"
                queue.addLast(Triple(childPath, relPath, depth + 1))
            }
        }
    }
    return results
}

private data class MentionSnapshot(
    val text: String,
    val cursor: TextRange,
    val backend: String,
    val cwd: String,
)

@Composable
internal fun rememberFileMention(
    conversation: Conversation,
    input: TextFieldState,
    bridge: HubBridge?,
    slashActive: Boolean,
    cache: FileMentionCache = SharedFileMentionCache,
): FileMentionController {
    var mentionState by remember(conversation, input) { mutableStateOf(ComposerMentionState()) }

    LaunchedEffect(conversation, input, bridge, slashActive) {
        if (bridge == null || slashActive) {
            mentionState = ComposerMentionState()
            return@LaunchedEffect
        }
        snapshotFlow {
            MentionSnapshot(
                text = input.text.toString(),
                cursor = input.selection,
                backend = conversation.backend,
                cwd = conversation.cwd,
            )
        }
            .collectLatest { snap ->
                val trigger = parseMentionTrigger(snap.text, snap.cursor)
                if (trigger == null || snap.backend.isBlank() || snap.cwd.isBlank()) {
                    mentionState = ComposerMentionState()
                    return@collectLatest
                }
                val entries =
                    cache.getOrFetch(snap.backend, snap.cwd) {
                        crawlRemoteMentionFiles(
                            backend = snap.backend,
                            cwd = snap.cwd,
                            fetch = { b, p -> bridge.files.listDir(b, p) },
                        )
                    }
                if (input.text.toString() != snap.text || input.selection != snap.cursor) {
                    return@collectLatest
                }
                val ranked = rankMentionEntries(trigger.query, entries, MAX_MENTION_RESULTS)
                mentionState = ComposerMentionState(query = trigger.query, suggestions = ranked)
            }
    }

    val onPick: (MentionFileEntry) -> Unit =
        remember(input) {
            { entry ->
                val currentText = input.text.toString()
                val currentCursor = input.selection
                val trigger = parseMentionTrigger(currentText, currentCursor)
                if (trigger != null) {
                    val (nextText, nextCaret) =
                        applyFileMention(currentText, trigger, entry.relativePath)
                    input.edit {
                        replace(0, length, nextText)
                        selection = TextRange(nextCaret.coerceIn(0, length))
                    }
                }
            }
        }
    return FileMentionController(state = mentionState, onPick = onPick)
}

private val MinMentionSuggestionsHeight = 32.dp

@Composable
internal fun ColumnScope.FileMentionSuggestions(
    suggestions: List<MentionFileEntry>,
    onPick: (MentionFileEntry) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    BoxWithConstraints(modifier = modifier.fillMaxWidth().weight(1f, fill = false)) {
        if (maxHeight < MinMentionSuggestionsHeight) return@BoxWithConstraints
        Column(Modifier.fillMaxWidth()) {
            PickerList(
                modifier =
                    Modifier.fillMaxWidth()
                        .weight(1f, fill = false)
                        .heightIn(max = 232.dp)
                        .padding(start = 6.dp, end = 6.dp, bottom = 4.dp),
            ) {
                items(
                    items = suggestions,
                    key = { it.relativePath },
                    contentType = { "mention_suggestion" },
                ) { entry ->
                    FileMentionRow(entry) { onPick(entry) }
                }
            }
            HorizontalDivider(
                modifier = Modifier.padding(horizontal = 6.dp),
                color = colors.dividerLine,
            )
            Spacer(Modifier.height(4.dp))
        }
    }
}

@Composable
private fun FileMentionRow(entry: MentionFileEntry, onClick: () -> Unit) {
    val parent = entry.relativePath.substringBeforeLast('/', missingDelimiterValue = "")
    val icon = if (entry.isDir) MiuixSymbolIcons.Folder else MiuixSymbolIcons.File
    PickerRow(
        title = "@${entry.name}",
        onClick = onClick,
        subtitle = parent.ifEmpty { null },
        icon = icon,
        titleColor = MiuixTheme.colorScheme.primary,
    )
}
