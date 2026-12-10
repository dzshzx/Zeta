package com.dzshzx.zeta.ui.markdown

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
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
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Text

/**
 * 已经写完的内容。解析在后台做，静态缓存命中时第一帧就是最终排版；没命中时先用正文样式显示原文占位， 解析完换成排版结果。内容或主题变了，新结果就绪前继续显示上一份排版。 [findItem]
 * 是这段内容属于哪条消息（给了才能被页面内查找高亮），[wrapCode] 是代码块默认是否自动折行。
 */
@Composable
fun StaticMarkdown(
    content: String,
    tone: MarkdownTone,
    modifier: Modifier = Modifier,
    findItem: String? = null,
    wrapCode: Boolean = false,
) {
    val style = rememberMarkdownStyle(tone)
    val document = rememberStaticDocument(content, style.inline)
    if (document == null) {
        Text(text = content, modifier = modifier, style = style.body)
        return
    }
    val scope = remember(style, wrapCode) { MarkdownScope(style, null, wrapCode) }
    ProvideMarkdownLinks {
        CompositionLocalProvider(LocalFindItem provides findItem) {
            MarkdownBlocks(document.blocks, scope, modifier)
        }
    }
}

/** 独立滚动视口里的长文档，自身是一个纵向懒加载列表：首帧只组合、测量视口里的几个块。解析完成前什么都不画 （几十 KiB 的原文占位本身排版就会卡）。顶层列表拆成每项一个条目。 */
@Composable
fun LazyStaticMarkdown(
    content: String,
    tone: MarkdownTone,
    modifier: Modifier = Modifier,
    contentPadding: PaddingValues = PaddingValues(),
    wrapCode: Boolean = false,
    listState: LazyListState = rememberLazyListState(),
) {
    val style = rememberMarkdownStyle(tone)
    val document = rememberStaticDocument(content, style.inline) ?: return
    val scope = remember(style, wrapCode) { MarkdownScope(style, null, wrapCode) }
    val entries = remember(document, style) { lazyEntries(document, style) }
    ProvideMarkdownLinks {
        CompositionLocalProvider(LocalFindItem provides null) {
            LazyColumn(
                modifier = modifier,
                state = listState,
                contentPadding = contentPadding,
                overscrollEffect = null,
            ) {
                items(entries, key = { it.key }, contentType = { it.contentType }) { entry ->
                    LazyEntryView(entry, scope)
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
    onRevealCompleteChange: (Boolean) -> Unit = {},
) {
    val style = rememberMarkdownStyle(tone)
    val reveal = state.revealCoordinator.takeIf { tone == MarkdownTone.Answer }
    val latestContentProvider = rememberUpdatedState(contentProvider)
    val latestStreamingState = rememberUpdatedState(isStreaming)
    LaunchedEffect(state, style.inline) {
        snapshotFlow { latestContentProvider.value() to latestStreamingState.value }
            .collect { (text, streaming) -> state.submit(text, streaming, style.inline) }
    }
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
    if (snapshot == null) return
    if (reveal != null) {
        val epoch = reveal.epoch
        LaunchedEffect(snapshot, epoch) {
            reveal.retain(leafKeys(snapshot.document))
            if (reveal.catchingUp) {
                // 等这份文档完成组合与排版
                withFrameNanos {}
                reveal.onDocumentShown(
                    snapshot.originalSource,
                    epoch,
                    latestContentProvider.value(),
                )
            }
        }
    }
    val scope =
        remember(style, reveal) {
            MarkdownScope(style, reveal, wrapCode = false)
        }
    ProvideMarkdownLinks {
        MarkdownBlocks(snapshot.document.blocks, scope, modifier, layered = reveal != null)
    }
}

/** 结束交接：不在流式、最近发布的是终态结果且原文等于当前内容时，再等一帧（终态文档排好版），有逐字显现时再等它收尾， 之后条件仍成立才回调 true；条件不成立时回调 false。 */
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

/** 静态内容的文档：缓存命中直接用，否则在后台解析；新结果就绪前保留上一份。 */
@Composable
private fun rememberStaticDocument(
    content: String,
    inline: MarkdownInlineStyle,
): MarkdownDocument? {
    val cached = remember(content, inline) { staticMarkdownDocumentCache.get(content, inline) }
    var parsed by remember { mutableStateOf<MarkdownDocument?>(null) }
    LaunchedEffect(content, inline) {
        parsed = cached ?: withContext(Dispatchers.Default) { parseStaticDocument(content, inline) }
    }
    return cached ?: parsed
}

/** 懒加载长文档的一个条目：一个顶层块，或顶层列表的一项；[gapSp] / [gapDp] 是它上方的留白。 */
private class LazyEntry(
    val key: String,
    val block: MarkdownBlock?,
    val list: MarkdownList?,
    val item: MarkdownListItem?,
    val gapSp: Float,
    val gapDp: Dp?,
) {
    /** 按块的种类复用条目的组合：段落只和段落、代码块只和代码块互相复用。 */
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
    Column {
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

/** 文档里参与逐字显现的块（文字块、块级公式）的显现键。 */
private fun leafKeys(document: MarkdownDocument): Set<Int> =
    HashSet<Int>().also { collectLeafKeys(document.blocks, it) }

private fun collectLeafKeys(blocks: List<MarkdownBlock>, into: MutableSet<Int>) {
    for (block in blocks) {
        when (block) {
            is MarkdownTextBlock,
            is MarkdownMath -> into += block.start
            is MarkdownQuote -> collectLeafKeys(block.blocks, into)
            is MarkdownAlert -> collectLeafKeys(block.blocks, into)
            is MarkdownList -> block.items.forEach { collectLeafKeys(it.blocks, into) }
            is MarkdownTable -> (block.header + block.rows.flatten()).forEach { into += it.start }
            is MarkdownRule -> Unit
        }
    }
}
