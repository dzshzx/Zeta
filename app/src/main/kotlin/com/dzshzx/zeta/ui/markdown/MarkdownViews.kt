package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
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
    contentKey: Int,
    modifier: Modifier,
) {
    var expanded by rememberSaveable(findItem, contentKey, blocks.size) { mutableStateOf(false) }
    val hidden = remember(blocks) { blocks.subList(STATIC_COLLAPSE_PREVIEW_BLOCKS, blocks.size) }
    val foundInHidden = currentFindLocation(remember(hidden) { listOf(hidden) }) != null
    val open = expanded || foundInHidden
    val shown =
        remember(blocks, open) {
            if (open) blocks else blocks.subList(0, STATIC_COLLAPSE_PREVIEW_BLOCKS)
        }
    Column(modifier) {
        MarkdownBlocks(shown, scope, Modifier.fillMaxWidth())
        if (!foundInHidden) {
            DisableSelection {
                FoldToggleRow(
                    text = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                    expanded = expanded,
                    contentPadding = PaddingValues(top = 8.dp, bottom = 2.dp),
                ) {
                    expanded = !expanded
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
    val document = rememberStaticDocument(content, style.inline)
    if (document == null && header == null && footer == null) return
    val scope = remember(style) { MarkdownScope(style, null) }
    val entries = remember(document, style) { document?.let { lazyEntries(it, style) } }
    val listModifier = if (fade) Modifier.overflowFade(listState, fadeColor) else Modifier
    val lazyContent: @Composable () -> Unit = {
        LazyColumn(
            state = listState,
            modifier = listModifier,
            contentPadding = contentPadding,
            overscrollEffect = null,
        ) {
            header?.invoke(this)
            if (entries != null) {
                items(entries, key = { it.key }, contentType = { it.contentType }) { entry ->
                    LazyEntryView(entry, scope)
                }
            }
            footer?.invoke(this)
        }
    }
    ProvideMarkdownLinks {
        CompositionLocalProvider(LocalFindItem provides null) {
            if (!selectable) {
                Column(modifier) { lazyContent() }
            } else if (edgeZone != null) {
                ProvideSelectionScrollViewport(
                    scrollable = listState,
                    modifier = modifier,
                    contentPadding = contentPadding,
                    edgeZone = edgeZone,
                ) {
                    TextSelectionContainer(scrollsInternally = true) { lazyContent() }
                }
            } else {
                ProvideSelectionScrollViewport(
                    scrollable = listState,
                    modifier = modifier,
                    contentPadding = contentPadding,
                ) {
                    TextSelectionContainer(scrollsInternally = true) { lazyContent() }
                }
            }
        }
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
    recordHandoff: Boolean = true,
    onRevealCompleteChange: (Boolean) -> Unit = {},
) {
    val style = rememberMarkdownStyle(tone)
    val reveal = state.revealCoordinator.takeIf { tone == MarkdownTone.Answer }
    val latestContentProvider = rememberUpdatedState(contentProvider)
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
    if (snapshot == null) {
        placeholder?.invoke()
        return
    }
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
    val scope =
        remember(style, reveal) {
            MarkdownScope(style, reveal)
        }
    ProvideMarkdownLinks {
        MarkdownBlocks(snapshot.document.blocks, scope, modifier, layered = reveal != null)
    }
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
internal fun rememberStaticDocument(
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

internal class LazyMarkdownEntry(
    val key: String,
    val block: MarkdownBlock?,
    val list: MarkdownList?,
    val item: MarkdownListItem?,
    val gapSp: Float,
    val gapDp: Dp?,
) {
    val contentType: Any
        get() = block?.let { it::class } ?: MarkdownListItem::class
}

internal fun lazyEntries(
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
                        "i${item.start}",
                        null,
                        block,
                        item,
                        if (index == 0) gap else 0f,
                        itemGap,
                    )
            }
        } else {
            out += LazyMarkdownEntry("b${block.start}", block, null, null, gap, null)
        }
        previous = block
    }
    return out
}

internal fun LazyListScope.lazyMarkdownItems(
    entries: List<LazyMarkdownEntry>,
    scope: MarkdownScope,
    keyPrefix: String = "",
    itemModifier: Modifier = Modifier,
) {
    items(
        entries,
        key = { "$keyPrefix:${it.key}" },
        contentType = { it.contentType },
    ) { entry ->
        LazyEntryView(entry, scope, itemModifier)
    }
}

@Composable
private fun LazyEntryView(
    entry: LazyMarkdownEntry,
    scope: MarkdownScope,
    modifier: Modifier = Modifier,
) {
    Column(modifier.fillMaxWidth()) {
        entry.gapDp?.let { Spacer(Modifier.height(it)) }
        GapSpacer(entry.gapSp)
        val block = entry.block
        val list = entry.list
        val item = entry.item
        when {
            block != null -> MarkdownBlockView(block, scope)
            list != null && item != null -> ListItemRow(list, item, scope)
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
