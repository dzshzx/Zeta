package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.BasicText
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.ui.components.DefaultSelectionEdgeZone
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ContentFoldToggle
import com.dzshzx.zeta.ui.components.miuix.rememberContentFoldState
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.whileStarted
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext

private const val STATIC_RAW_FALLBACK_MAX_CHARS = 16_000
private const val STATIC_COLLAPSE_MIN_BLOCKS = 60
private const val STATIC_COLLAPSE_PREVIEW_BLOCKS = 24
private const val LAZY_PLACEHOLDER_MAX_CHARS = 2_000
private const val LAZY_PLACEHOLDER_MAX_LINES = 24
private const val VIRTUALIZE_LIST_MIN_ENTRIES = 6

@Composable
fun StaticMarkdown(
    content: String,
    tone: MarkdownTone,
    modifier: Modifier = Modifier,
    findItem: String? = null,
) {
    val style = rememberMarkdownStyle(tone)
    val document = rememberStaticDocument(content, style.inline)
    if (document == null) {
        val fallback =
            remember(content) {
                if (content.length > STATIC_RAW_FALLBACK_MAX_CHARS) {
                    content.clipChars(STATIC_RAW_FALLBACK_MAX_CHARS, "…")
                } else {
                    content
                }
            }
        SelectableText(
            text = fallback,
            modifier = modifier,
            style = style.body,
        )
        return
    }
    val scope = remember(style) { MarkdownScope(style, null) }
    ProvideMarkdownLinks {
        CompositionLocalProvider(LocalFindItem provides findItem) {
            if (document.blocks.size <= STATIC_COLLAPSE_MIN_BLOCKS) {
                MarkdownBlocks(document.blocks, scope, modifier)
            } else {
                CollapsibleStaticMarkdownBlocks(
                    blocks = document.blocks,
                    scope = scope,
                    findItem = findItem,
                    contentLength = content.length,
                    contentKey = content.hashCode(),
                    modifier = modifier,
                )
            }
        }
    }
}

@Composable
private fun CollapsibleStaticMarkdownBlocks(
    blocks: List<MarkdownBlock>,
    scope: MarkdownScope,
    findItem: String?,
    contentLength: Int,
    contentKey: Int,
    modifier: Modifier,
) {
    val findActive = activeTextFinder() != null
    val foundInHidden =
        if (findActive) {
            val hidden =
                remember(blocks) { blocks.subList(STATIC_COLLAPSE_PREVIEW_BLOCKS, blocks.size) }
            currentFindLocation(remember(hidden) { listOf(hidden) }) != null
        } else {
            false
        }
    val fold =
        rememberContentFoldState(
            findItem,
            contentLength,
            contentKey,
            blocks.size,
            collapsible = true,
            forcedOpen = foundInHidden,
        )
    val shown =
        remember(blocks, fold.open) {
            if (fold.open) blocks else blocks.subList(0, STATIC_COLLAPSE_PREVIEW_BLOCKS)
        }
    Column(modifier) {
        MarkdownBlocks(shown, scope, Modifier.fillMaxWidth())
        ContentFoldToggle(
            fold,
            contentPadding = PaddingValues(top = ZetaSpacing.Sm, bottom = ZetaSpacing.Xxs),
        )
    }
}

/** 已拆块的静态 Markdown 虚拟化句柄；不对外暴露底层块结构与样式作用域，统一由 [markdownItems] 挂载进 `LazyColumn`。 */
@Immutable
class VirtualizedMarkdownBlocks
internal constructor(
    internal val entries: List<LazyMarkdownEntry>,
    internal val scope: MarkdownScope,
)

/** 为长 Markdown 准备可挂进外部 `LazyColumn` 的虚拟化块列表；未解析完或块数少于 [minBlocks] 时返回 null，调用方据此决定整块渲染还是拆块挂载。 */
@Composable
fun rememberVirtualizedMarkdown(
    content: String,
    tone: MarkdownTone,
    minBlocks: Int = 1,
): VirtualizedMarkdownBlocks? =
    rememberVirtualizedMarkdown(content, rememberMarkdownStyle(tone), minBlocks)

@Composable
private fun rememberVirtualizedMarkdown(
    content: String,
    style: MarkdownStyle,
    minBlocks: Int = 1,
): VirtualizedMarkdownBlocks? {
    val document = rememberStaticDocument(content, style.inline) ?: return null
    val hasList = remember(document) { document.blocks.any { it is MarkdownList } }
    if (!hasList && document.blocks.size < minBlocks) return null
    val entries = remember(document, style) { lazyEntries(document, style) }
    if (document.blocks.size < minBlocks && entries.size < VIRTUALIZE_LIST_MIN_ENTRIES) {
        return null
    }
    val scope = remember(style) { MarkdownScope(style, null) }
    return remember(entries, scope) { VirtualizedMarkdownBlocks(entries, scope) }
}

/** 从已解析的 [MarkdownDocument] 直接构造虚拟化块列表（供主聊天列表同步复用已缓存或流式快照，避免重复组合解析）。 */
internal fun buildVirtualizedMarkdown(
    document: MarkdownDocument,
    style: MarkdownStyle,
    reveal: RevealCoordinator? = null,
    minBlocks: Int = 4,
): VirtualizedMarkdownBlocks? {
    val hasList = document.blocks.any { it is MarkdownList }
    if (!hasList && document.blocks.size < minBlocks) return null
    val entries = lazyEntries(document, style)
    if (document.blocks.size < minBlocks && entries.size < VIRTUALIZE_LIST_MIN_ENTRIES) {
        return null
    }
    val scope = MarkdownScope(style, reveal)
    return VirtualizedMarkdownBlocks(entries, scope)
}

/** 将 [rememberVirtualizedMarkdown] 或 [buildVirtualizedMarkdown] 产出的分块条目挂入外部 `LazyColumn`。 */
fun LazyListScope.markdownItems(
    blocks: VirtualizedMarkdownBlocks,
    keyPrefix: String = "",
    itemModifier: Modifier = Modifier,
    findItem: String? = null,
) {
    val entries = blocks.entries
    items(
        count = entries.size,
        key = { idx ->
            val entry = entries[idx]
            if (keyPrefix.isEmpty()) entry.key else "$keyPrefix:${entry.key}"
        },
        contentType = { idx -> entries[idx].contentType },
    ) { idx ->
        val entry = entries[idx]
        val nextStart = entries.getOrNull(idx + 1)?.startOffset
        val content: @Composable () -> Unit = {
            LazyEntryView(entry, blocks.scope, itemModifier, nextStart)
        }
        if (findItem != null) {
            CompositionLocalProvider(LocalFindItem provides findItem) { content() }
        } else {
            content()
        }
    }
}

/** 统一封装虚拟化 Markdown 列表所需的链接解析、页内查找隔离与可选的跨块框选容器，供 [LazyStaticMarkdown] 与外部混合列表共用。 */
@Composable
fun ProvideVirtualizedMarkdownHost(
    scrollable: ScrollableState,
    modifier: Modifier = Modifier,
    contentPadding: PaddingValues = PaddingValues(),
    edgeZone: Dp = DefaultSelectionEdgeZone,
    selectable: Boolean = true,
    onSelectionChange: ((Boolean) -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    ProvideMarkdownLinks {
        CompositionLocalProvider(LocalFindItem provides null) {
            if (!selectable) {
                Column(modifier) { content() }
            } else {
                ProvideSelectionScrollViewport(
                    scrollable = scrollable,
                    modifier = modifier,
                    contentPadding = contentPadding,
                    edgeZone = edgeZone,
                    onSelectionChange = onSelectionChange,
                ) {
                    TextSelectionContainer(
                        modifier = Modifier.fillMaxWidth(),
                        scrollsInternally = true,
                    ) {
                        content()
                    }
                }
            }
        }
    }
}

@Composable
fun LazyStaticMarkdown(
    content: String,
    tone: MarkdownTone,
    modifier: Modifier = Modifier,
    contentPadding: PaddingValues = PaddingValues(),
    listState: LazyListState = rememberLazyListState(),
    edgeZone: Dp? = null,
    selectable: Boolean = true,
    fade: Boolean = false,
    fadeColor: Color = Color.Unspecified,
    header: (LazyListScope.() -> Unit)? = null,
    footer: (LazyListScope.() -> Unit)? = null,
) {
    val style = rememberMarkdownStyle(tone)
    val blocks = rememberVirtualizedMarkdown(content, style, minBlocks = 0)
    if (blocks == null && header == null && footer == null) {
        if (content.isNotBlank()) {
            LazyMarkdownPlaceholder(content, style, contentPadding, modifier)
        }
        return
    }
    val listModifier = if (fade) Modifier.overflowFade(listState, fadeColor) else Modifier
    ProvideVirtualizedMarkdownHost(
        scrollable = listState,
        modifier = modifier,
        contentPadding = contentPadding,
        edgeZone = edgeZone ?: DefaultSelectionEdgeZone,
        selectable = selectable,
    ) {
        LazyColumn(
            state = listState,
            modifier = listModifier,
            contentPadding = contentPadding,
            overscrollEffect = null,
        ) {
            header?.invoke(this)
            if (blocks != null) {
                markdownItems(blocks, keyPrefix = "md")
            } else if (content.isNotBlank()) {
                item(key = "md:placeholder", contentType = "md_placeholder") {
                    LazyMarkdownPlaceholder(
                        content,
                        style,
                        PaddingValues(),
                        Modifier.fillMaxWidth(),
                    )
                }
            }
            footer?.invoke(this)
        }
    }
}

/** 异步解析首帧完成前的轻量纯文本占位：清语义避免干扰无障碍朗读与异步就绪断言，仅消除首次打开的空白闪烁。 */
@Composable
private fun LazyMarkdownPlaceholder(
    content: String,
    style: MarkdownStyle,
    contentPadding: PaddingValues,
    modifier: Modifier,
) {
    val preview =
        remember(content) {
            if (content.length > LAZY_PLACEHOLDER_MAX_CHARS) {
                content.clipChars(LAZY_PLACEHOLDER_MAX_CHARS, "…")
            } else {
                content
            }
        }
    Box(modifier.fillMaxWidth().padding(contentPadding).clearAndSetSemantics {}) {
        BasicText(
            text = preview,
            style = style.body,
            maxLines = LAZY_PLACEHOLDER_MAX_LINES,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/**
 * 正在流式输出、或刚结束还在收尾的回答。解析在后台按合并的目标进行，界面画最近发布的结果；回答语气逐字显现。 结束时等终态结果排好版、逐字显现收尾后回调
 * [onRevealCompleteChange] true，调用方据此换成静态排版。
 */
@Composable
fun StreamingMarkdown(
    state: StreamingMarkdownState,
    contentProvider: () -> String,
    isStreaming: Boolean,
    tone: MarkdownTone,
    modifier: Modifier = Modifier,
    placeholder: (@Composable () -> Unit)? = null,
    onRevealCompleteChange: (Boolean) -> Unit = {},
) {
    StreamingMarkdownImpl(
        state = state,
        contentProvider = contentProvider,
        isStreaming = isStreaming,
        tone = tone,
        modifier = modifier,
        placeholder = placeholder,
        recordHandoff = true,
        enableReveal = tone == MarkdownTone.Answer,
        onRevealCompleteChange = onRevealCompleteChange,
    )
}

/** 轻量流式预览入口（如思考尾窗）：始终保持流式解析、不启用逐字显现且不向静态交接缓存写入截断片段。 */
@Composable
fun StreamingMarkdownPreview(
    state: StreamingMarkdownState,
    contentProvider: () -> String,
    tone: MarkdownTone,
    modifier: Modifier = Modifier,
) {
    StreamingMarkdownImpl(
        state = state,
        contentProvider = contentProvider,
        isStreaming = true,
        tone = tone,
        modifier = modifier,
        placeholder = null,
        recordHandoff = false,
        enableReveal = false,
        onRevealCompleteChange = {},
    )
}

@Composable
private fun rememberDrivenStreamingMarkdown(
    state: StreamingMarkdownState,
    contentProvider: () -> String,
    isStreaming: Boolean,
    tone: MarkdownTone,
    recordHandoff: Boolean,
    enableReveal: Boolean,
    attachContent: Boolean,
    onRevealCompleteChange: (Boolean) -> Unit,
): Pair<MarkdownStyle, StreamingGfmSnapshot?> {
    val style = rememberMarkdownStyle(tone)
    val reveal = state.revealCoordinator.takeIf { enableReveal }
    val latestContentProvider = rememberUpdatedState(contentProvider)
    if (attachContent) {
        DisposableEffect(state) {
            state.attachContent()
            onDispose { state.detachContent() }
        }
    }
    SubmitMarkdown(state, contentProvider, isStreaming, style.inline)
    LaunchedEffect(state) { state.runParser() }
    if (reveal != null) {
        LifecycleResumeEffect(reveal) {
            reveal.onResume(latestContentProvider.value())
            onPauseOrDispose { reveal.onPause() }
        }
        LaunchedEffect(reveal) { reveal.run() }
    }
    val snapshot = state.snapshot
    RevealCompletion(state, snapshot, contentProvider, isStreaming, reveal, onRevealCompleteChange)
    if (snapshot == null) return style to null
    val lastRecorded = remember(state) { arrayOfNulls<StreamingGfmSnapshot>(1) }
    if (recordHandoff && lastRecorded[0] !== snapshot) {
        SideEffect {
            lastRecorded[0] = snapshot
            staticMarkdownDocumentCache.recordHandoff(state, snapshot)
        }
    }
    if (reveal != null) {
        val epoch = reveal.epoch
        SideEffect { reveal.retain(snapshot.document) }
        if (reveal.awaitingResumeShow) {
            LaunchedEffect(reveal, epoch) {
                snapshotFlow { state.snapshot }
                    .filterNotNull()
                    .first { shown ->
                        if (!reveal.awaitingResumeShow) return@first true
                        withFrameNanos {}
                        reveal.onDocumentShown(
                            shown.originalSource,
                            epoch,
                            latestContentProvider.value(),
                        )
                        !reveal.awaitingResumeShow
                    }
            }
        }
    }
    return style to snapshot
}

/**
 * 无界面流式 Markdown 驱动：供主聊天列表在块级虚拟化模式下挂载于 `LazyColumn` 外侧，避免首块滚出视口时卸载 [StreamingMarkdownState]
 * 或中断逐字显现与交接缓存记录。
 */
@Composable
internal fun StreamingMarkdownDriver(
    state: StreamingMarkdownState,
    contentProvider: () -> String,
    isStreaming: Boolean,
    tone: MarkdownTone,
    recordHandoff: Boolean = true,
    enableReveal: Boolean = tone == MarkdownTone.Answer,
    onRevealCompleteChange: (Boolean) -> Unit = {},
) {
    rememberDrivenStreamingMarkdown(
        state = state,
        contentProvider = contentProvider,
        isStreaming = isStreaming,
        tone = tone,
        recordHandoff = recordHandoff,
        enableReveal = enableReveal,
        attachContent = true,
        onRevealCompleteChange = onRevealCompleteChange,
    )
}

/** 纯渲染流式 Markdown 内容：仅读取 [state].snapshot，不启动解析驱动、生命周期监听或显现协程。 */
@Composable
internal fun StreamingMarkdownContent(
    state: StreamingMarkdownState,
    tone: MarkdownTone,
    modifier: Modifier = Modifier,
    placeholder: (@Composable () -> Unit)? = null,
    enableReveal: Boolean = true,
) {
    val snapshot = state.snapshot
    if (snapshot == null || (snapshot.document.blocks.isEmpty() && placeholder != null)) {
        placeholder?.invoke()
        return
    }
    val style = rememberMarkdownStyle(tone)
    val reveal = state.revealCoordinator.takeIf { enableReveal }
    val scope =
        remember(style, reveal) {
            MarkdownScope(style, reveal)
        }
    ProvideMarkdownLinks {
        MarkdownBlocks(snapshot.document.blocks, scope, modifier, layered = true)
    }
}

@Composable
private fun StreamingMarkdownImpl(
    state: StreamingMarkdownState,
    contentProvider: () -> String,
    isStreaming: Boolean,
    tone: MarkdownTone,
    modifier: Modifier,
    placeholder: (@Composable () -> Unit)?,
    recordHandoff: Boolean,
    enableReveal: Boolean,
    onRevealCompleteChange: (Boolean) -> Unit,
) {
    rememberDrivenStreamingMarkdown(
        state = state,
        contentProvider = contentProvider,
        isStreaming = isStreaming,
        tone = tone,
        recordHandoff = recordHandoff,
        enableReveal = enableReveal,
        attachContent = false,
        onRevealCompleteChange = onRevealCompleteChange,
    )
    StreamingMarkdownContent(
        state = state,
        tone = tone,
        modifier = modifier,
        placeholder = placeholder,
        enableReveal = enableReveal,
    )
}

@Composable
private fun SubmitMarkdown(
    state: StreamingMarkdownState,
    contentProvider: () -> String,
    streaming: Boolean,
    inline: MarkdownInlineStyle,
) {
    // 只有这个无界面的订阅者随正文追加重组。解析完成后再更新排版，后台和被遮住时暂停读正文。
    val content = whileStarted(contentProvider)
    SideEffect { state.submit(content, streaming, inline) }
}

@Composable
private fun RevealCompletion(
    state: StreamingMarkdownState,
    snapshot: StreamingGfmSnapshot?,
    contentProvider: () -> String,
    isStreaming: Boolean,
    reveal: RevealCoordinator?,
    onRevealCompleteChange: (Boolean) -> Unit,
) {
    val callback by rememberUpdatedState(onRevealCompleteChange)
    if (isStreaming) {
        LaunchedEffect(Unit) { callback(false) }
        return
    }
    val latestContentProvider = rememberUpdatedState(contentProvider)
    LaunchedEffect(state, snapshot, reveal) {
        snapshotFlow { latestContentProvider.value() }
            .collectLatest { targetContent ->
                val shown = state.snapshot
                val finished =
                    shown != null && shown.isComplete && shown.originalSource == targetContent
                if (!finished) {
                    callback(false)
                    return@collectLatest
                }
                withFrameNanos {}
                reveal?.drained?.first { it }
                val latest = state.snapshot
                callback(
                    latest != null &&
                        latest.isComplete &&
                        latest.originalSource == latestContentProvider.value(),
                )
            }
    }
}

@Composable
private fun rememberStaticDocument(
    content: String,
    inline: MarkdownInlineStyle,
): MarkdownDocument? {
    val handoff =
        remember(content, inline) { staticMarkdownDocumentCache.peekHandoff(content, inline) }
    val cached =
        remember(content, inline, handoff) {
            staticMarkdownDocumentCache.get(content, inline)
                ?: handoff?.takeIf { it.isComplete }?.document
        }
    var parsed by remember(content, inline) { mutableStateOf<MarkdownDocument?>(null) }
    if (cached == null) {
        LaunchedEffect(content, inline) {
            parsed = withContext(Dispatchers.Default) { parseStaticDocument(content, inline) }
        }
    }
    return cached ?: parsed ?: handoff?.document
}

@Immutable
internal class LazyMarkdownEntry(
    val key: String,
    val startOffset: Int,
    val block: MarkdownBlock?,
    val list: MarkdownList?,
    val item: MarkdownListItem?,
    val gapSp: Float,
    val gapDp: Dp?,
) {
    val contentType: String =
        when (block) {
            null -> "md:ListItem"
            is MarkdownParagraph -> "md:Paragraph"
            is MarkdownHeading -> "md:Heading"
            is MarkdownCodeBlock -> "md:CodeBlock"
            is MarkdownTableCell -> "md:TableCell"
            is MarkdownQuote -> "md:Quote"
            is MarkdownAlert -> "md:Alert"
            is MarkdownList -> "md:List"
            is MarkdownTable -> "md:Table"
            is MarkdownMath -> "md:Math"
            is MarkdownRule -> "md:Rule"
            is MarkdownCarousel -> "md:Carousel"
            is MarkdownImageBlock -> "md:ImageBlock"
            is MarkdownMediaBlock -> "md:MediaBlock"
            is MarkdownEmbedBlock -> "md:EmbedBlock"
        }
}

private fun lazyEntries(
    document: MarkdownDocument,
    style: MarkdownStyle,
): List<LazyMarkdownEntry> {
    val out = ArrayList<LazyMarkdownEntry>()
    var previous: MarkdownBlock? = null
    for (block in document.blocks) {
        val gap = previous?.let { blockGap(it, block, style, BlockGaps.Normal) } ?: 0f
        if (block is MarkdownList) {
            block.items.forEachIndexed { index, item ->
                val itemGap =
                    if (index == 0) null else itemGap(block, block.items[index - 1], item, style)
                out +=
                    LazyMarkdownEntry(
                        key = "i${item.start}",
                        startOffset = item.start,
                        block = null,
                        list = block,
                        item = item,
                        gapSp = if (index == 0) gap else 0f,
                        gapDp = itemGap,
                    )
            }
        } else {
            out +=
                LazyMarkdownEntry(
                    key = "b${block.start}",
                    startOffset = block.start,
                    block = block,
                    list = null,
                    item = null,
                    gapSp = gap,
                    gapDp = null,
                )
        }
        previous = block
    }
    return out
}

@Composable
private fun LazyEntryView(
    entry: LazyMarkdownEntry,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
    nextEntryStart: Int? = null,
) {
    val reveal = scope.reveal
    val entryModifier =
        if (reveal == null) {
            modifier.fillMaxWidth()
        } else {
            val activeReveal by
                remember(reveal, entry.startOffset, nextEntryStart) {
                    derivedStateOf {
                        reveal.isBlockActivelyRevealing(entry.startOffset, nextEntryStart)
                    }
                }
            if (activeReveal) modifier.fillMaxWidth().graphicsLayer() else modifier.fillMaxWidth()
        }
    val block = entry.block
    val list = entry.list
    val item = entry.item
    if (entry.gapDp == null && entry.gapSp == 0f) {
        when {
            block != null -> Box(entryModifier) { MarkdownBlockView(block, scope) }
            list != null && item != null -> ListItemRow(list, item, scope, entryModifier)
        }
    } else {
        Column(entryModifier) {
            entry.gapDp?.let { Spacer(Modifier.height(it)) }
            GapSpacer(entry.gapSp)
            when {
                block != null -> MarkdownBlockView(block, scope)
                list != null && item != null -> ListItemRow(list, item, scope)
            }
        }
    }
}

internal fun leafKeys(document: MarkdownDocument): Set<Int> =
    HashSet<Int>().also { collectLeafKeys(document.blocks, it) }

private fun collectLeafKeys(blocks: List<MarkdownBlock>, into: MutableSet<Int>) {
    for (block in blocks) {
        when (block) {
            is MarkdownTextBlock,
            is MarkdownMath -> into += block.start
            is MarkdownQuote -> collectLeafKeys(block.blocks, into)
            is MarkdownAlert -> collectLeafKeys(block.blocks, into)
            is MarkdownList -> block.items.forEach { collectLeafKeys(it.blocks, into) }
            is MarkdownTable -> {
                block.header.forEach { into += it.start }
                block.rows.forEach { row -> row.forEach { into += it.start } }
            }
            is MarkdownCarousel -> block.slides.forEach { collectLeafKeys(it, into) }
            is MarkdownRule,
            is MarkdownImageBlock,
            is MarkdownMediaBlock,
            is MarkdownEmbedBlock -> Unit
        }
    }
}
