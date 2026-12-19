package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.whileStarted
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext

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
        SelectableText(
            text = content,
            modifier = modifier,
            style = style.body,
        )
        return
    }
    val scope = remember(style) { MarkdownScope(style, null) }
    ProvideMarkdownLinks {
        CompositionLocalProvider(LocalFindItem provides findItem) {
            MarkdownBlocks(document.blocks, scope, modifier)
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
) {
    val style = rememberMarkdownStyle(tone)
    val document = rememberStaticDocument(content, style.inline) ?: return
    val scope = remember(style) { MarkdownScope(style, null) }
    val entries = remember(document, style) { lazyEntries(document, style) }
    ProvideMarkdownLinks {
        CompositionLocalProvider(LocalFindItem provides null) {
            ProvideSelectionScrollViewport(
                scrollable = listState,
                modifier = modifier,
                contentPadding = contentPadding,
            ) {
                TextSelectionContainer(scrollsInternally = true) {
                    LazyColumn(
                        state = listState,
                        contentPadding = contentPadding,
                        overscrollEffect = null,
                    ) {
                        items(entries, key = { it.key }, contentType = { it.contentType }) { entry
                            ->
                            LazyEntryView(entry, scope)
                        }
                    }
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
    if (lastRecorded[0] !== snapshot) {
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

private class LazyEntry(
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

private fun lazyEntries(document: MarkdownDocument, style: MarkdownStyle): List<LazyEntry> {
    val out = ArrayList<LazyEntry>()
    var previous: MarkdownBlock? = null
    for (block in document.blocks) {
        val gap = previous?.let { blockGap(it, block, style, BlockGaps.Normal) } ?: 0f
        if (block is MarkdownList) {
            block.items.forEachIndexed { index, item ->
                val itemGap =
                    if (index == 0) null else itemGap(block, block.items[index - 1], item, style)
                out +=
                    LazyEntry(
                        "i${item.start}",
                        null,
                        block,
                        item,
                        if (index == 0) gap else 0f,
                        itemGap,
                    )
            }
        } else {
            out += LazyEntry("b${block.start}", block, null, null, gap, null)
        }
        previous = block
    }
    return out
}

@Composable
private fun LazyEntryView(entry: LazyEntry, scope: MarkdownScope) {
    Column(Modifier.fillMaxWidth()) {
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
