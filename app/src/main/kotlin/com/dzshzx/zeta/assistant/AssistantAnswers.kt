package com.dzshzx.zeta.assistant

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.AnswerBlock
import com.dzshzx.zeta.ui.chat.ChatActionBar
import com.dzshzx.zeta.ui.chat.ChatItemInsets
import com.dzshzx.zeta.ui.chat.LocalChatItemInsets
import com.dzshzx.zeta.ui.chat.NoticeRow
import com.dzshzx.zeta.ui.chat.ThoughtBlock
import com.dzshzx.zeta.ui.chat.WorkStepRow
import com.dzshzx.zeta.ui.chat.collapsedUserPreview
import com.dzshzx.zeta.ui.chat.followBottom
import com.dzshzx.zeta.ui.chat.rememberFollowBottom
import com.dzshzx.zeta.ui.chat.workIcon
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.userBubble
import com.dzshzx.zeta.ui.markdown.LazyMarkdownEntry
import com.dzshzx.zeta.ui.markdown.LocalFindItem
import com.dzshzx.zeta.ui.markdown.MarkdownScope
import com.dzshzx.zeta.ui.markdown.MarkdownStyle
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.ProvideMarkdownLinks
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import com.dzshzx.zeta.ui.markdown.lazyEntries
import com.dzshzx.zeta.ui.markdown.lazyMarkdownItems
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.markdown.rememberStaticDocument
import kotlinx.coroutines.delay
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val ReplyInset = 16.dp
private const val SplitMarkdownMinBlocks = 12
private const val QuestionCollapsedLines = 8
private const val SettleFollowMs = 260L

private sealed interface PreparedReplyEntry {
    data class Single(val entry: ReplyEntry) : PreparedReplyEntry

    data class Split(
        val key: String,
        val entries: List<LazyMarkdownEntry>,
        val copyText: String?,
    ) : PreparedReplyEntry
}

/**
 * 回答区：上面是一问一答排下来的虚拟化滚动区，下面靠右一个「在 Zeta 中继续」。回答只在这里读（[reply]），流式出字时外面那一列不重组。
 *
 * 量给 [SheetState] 的两项：滚动视口的高度（[SheetState.viewport]）和按 [LazyListLayoutInfo.estimateContentHeight]
 * 估算的回答内容高度（[SheetState.content]），面板据此按需长高而不必全量测量屏外项。
 */
@Composable
internal fun ReplyArea(
    sheet: SheetState,
    reply: () -> ReplyView?,
    palette: AssistantPalette,
    onOpen: () -> Unit,
    onRelease: (SheetRelease) -> Unit,
    modifier: Modifier = Modifier,
) {
    val appear = remember { Animatable(0f) }
    LaunchedEffect(appear) {
        appear.animateTo(1f, tween(210, delayMillis = 45, easing = EmphasizedEasing))
    }
    val listState = rememberLazyListState()
    val cache = remember { StreamingMarkdownStateCache() }
    val markdownStyle = rememberMarkdownStyle(MarkdownTone.Answer)
    val markdownScope = remember(markdownStyle) { MarkdownScope(markdownStyle, null) }
    val view = reply()
    DiscardFinishedAnswers(cache, view?.entries)
    val prepared = rememberPreparedReplies(view?.entries, cache, markdownStyle)
    // 流式输出及终态显现（cache.states 非空）期间持续跟底；转静后保留短暂收尾窗口，确保 ChatActionBar 与末尾状态/错误行滚入视口
    val activeStream = view?.busy == true || cache.states.isNotEmpty()
    var settling by remember { mutableStateOf(activeStream) }
    var settleToken by remember { mutableIntStateOf(0) }
    val follow = rememberFollowBottom(listState, active = activeStream || settling)
    var selecting by remember { mutableStateOf(false) }
    val questions = view?.questions ?: 0
    val tailKey = view?.entries?.lastOrNull()?.key
    val prevQuestions = remember { intArrayOf(questions) }
    val prevTailKey = remember { arrayOf(tailKey) }
    LaunchedEffect(activeStream, questions, tailKey) {
        var triggerSettle = false
        if (activeStream) settling = true
        if (questions > prevQuestions[0]) {
            follow.resume()
            triggerSettle = true
        }
        prevQuestions[0] = questions
        if (tailKey != prevTailKey[0]) {
            if (tailKey != null) triggerSettle = true
            prevTailKey[0] = tailKey
        }
        if (triggerSettle && !activeStream) {
            settling = true
            settleToken++
        }
    }
    LaunchedEffect(activeStream, settling, settleToken) {
        if (activeStream || !settling) return@LaunchedEffect
        delay(SettleFollowMs)
        settling = false
    }
    LaunchedEffect(sheet, listState) {
        snapshotFlow {
            val viewport = sheet.viewport
            if (!sheet.open || !sheet.autoExpand || viewport <= 0) null
            else
                listState.layoutInfo.estimateContentHeight(
                    canScrollBackward = listState.canScrollBackward,
                    canScrollForward = listState.canScrollForward,
                    viewport = viewport,
                    tolerance = sheet.metrics.tolerance,
                )
        }
            .collect { height -> if (height != null) sheet.content = height }
    }
    Column(
        modifier =
            modifier.fillMaxWidth().graphicsLayer {
                alpha = appear.value
                translationY = (1f - appear.value) * 14.dp.toPx()
            },
    ) {
        ProvideSelectionScrollViewport(
            scrollable = listState,
            edgeZone = 36.dp,
            onSelectionChange = { active ->
                selecting = active
                follow.onSelectionChange(active)
            },
            modifier = Modifier.weight(1f).fillMaxWidth(),
        ) {
            val replyInsets = ChatItemInsets(text = ReplyInset, card = ReplyInset)
            CompositionLocalProvider(LocalChatItemInsets provides replyInsets) {
                ProvideMarkdownLinks {
                    CompositionLocalProvider(LocalFindItem provides null) {
                        TextSelectionContainer(
                            modifier = Modifier.fillMaxWidth(),
                            scrollsInternally = true,
                        ) {
                            val blockModifier = Modifier.padding(horizontal = ReplyInset)
                            LazyColumn(
                                state = listState,
                                modifier =
                                    Modifier.fillMaxWidth()
                                        .onSizeChanged { sheet.viewport = it.height }
                                        .sheetDrag(sheet, listState, onRelease)
                                        .followBottom(follow, listState),
                                contentPadding = PaddingValues(top = 2.dp, bottom = 8.dp),
                                overscrollEffect = null,
                            ) {
                                prepared.forEach { item ->
                                    when (item) {
                                        is PreparedReplyEntry.Single -> {
                                            item(
                                                key = item.entry.key,
                                                contentType = item.entry::class,
                                            ) {
                                                ReplyRow(
                                                    item.entry,
                                                    cache,
                                                    palette,
                                                    onExpandQuestion = follow::pause,
                                                    externalSelecting = selecting,
                                                )
                                            }
                                        }
                                        is PreparedReplyEntry.Split -> {
                                            item(
                                                key = "${item.key}:top",
                                                contentType = "split_spacer",
                                            ) {
                                                Spacer(Modifier.height(4.dp))
                                            }
                                            lazyMarkdownItems(
                                                entries = item.entries,
                                                scope = markdownScope,
                                                keyPrefix = item.key,
                                                itemModifier = blockModifier,
                                            )
                                            if (item.copyText != null) {
                                                item(
                                                    key = "${item.key}:actions",
                                                    contentType = "split_actions",
                                                ) {
                                                    DisableSelection {
                                                        ChatActionBar(
                                                            modifier =
                                                                Modifier.padding(
                                                                    start = ReplyInset,
                                                                    end = ReplyInset,
                                                                    top = 6.dp,
                                                                    bottom = 6.dp,
                                                                ),
                                                        ) {
                                                            CopyIconButton(
                                                                text = item.copyText,
                                                                size = IconButtonSize.Small,
                                                                tint =
                                                                    MiuixTheme.colorScheme
                                                                        .onSurfaceVariantSummary,
                                                            )
                                                        }
                                                    }
                                                }
                                            } else {
                                                item(
                                                    key = "${item.key}:bottom",
                                                    contentType = "split_spacer",
                                                ) {
                                                    Spacer(Modifier.height(6.dp))
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
        Row(
            modifier = Modifier.fillMaxWidth().padding(end = 12.dp, bottom = 2.dp),
            horizontalArrangement = Arrangement.End,
        ) {
            AccentTextButton(Strings.assistantContinueInZeta(), onOpen)
        }
    }
}

@Composable
private fun rememberPreparedReplies(
    entries: List<ReplyEntry>?,
    cache: StreamingMarkdownStateCache,
    style: MarkdownStyle,
): List<PreparedReplyEntry> {
    // 曾在本次展示中走过流式渲染的条目锁定为 Single，避免收尾清缓存时整条 key 切换导致滚动跳变、选区丢失或先折后展
    val pinnedSingle = remember { HashSet<String>() }
    if (entries.isNullOrEmpty()) return emptyList()
    return entries.map { entry ->
        key(entry.key) {
            when (entry) {
                is ReplyEntry.Answer ->
                    prepareStaticReplyEntry(
                        entry = entry,
                        id = entry.item.id,
                        content = entry.item.displayText,
                        streaming = entry.item.streaming,
                        hasImages = !entry.item.answerImages?.groups.isNullOrEmpty(),
                        copyText =
                            entry.item.text.takeIf { !entry.item.streaming && it.isNotBlank() },
                        cache = cache,
                        pinnedSingle = pinnedSingle,
                        style = style,
                    )
                is ReplyEntry.Thought ->
                    prepareStaticReplyEntry(
                        entry = entry,
                        id = entry.item.id,
                        content = entry.item.displayText,
                        streaming = entry.item.streaming,
                        hasImages = false,
                        copyText = null,
                        cache = cache,
                        pinnedSingle = pinnedSingle,
                        style = style,
                    )
                else -> PreparedReplyEntry.Single(entry)
            }
        }
    }
}

@Composable
private fun prepareStaticReplyEntry(
    entry: ReplyEntry,
    id: String,
    content: String,
    streaming: Boolean,
    hasImages: Boolean,
    copyText: String?,
    cache: StreamingMarkdownStateCache,
    pinnedSingle: MutableSet<String>,
    style: MarkdownStyle,
): PreparedReplyEntry {
    if (streaming || cache.states.containsKey(id)) {
        pinnedSingle += id
        return PreparedReplyEntry.Single(entry)
    }
    if (hasImages || content.isBlank() || id in pinnedSingle) {
        return PreparedReplyEntry.Single(entry)
    }
    val document = rememberStaticDocument(content, style.inline)
    val lazyBlocks =
        remember(document, style) {
            document
                ?.takeIf { it.blocks.size > SplitMarkdownMinBlocks }
                ?.let {
                    lazyEntries(it, style)
                }
        }
    return if (lazyBlocks != null) {
        PreparedReplyEntry.Split(entry.key, lazyBlocks, copyText)
    } else {
        PreparedReplyEntry.Single(entry)
    }
}

@Composable
internal fun DiscardFinishedAnswers(
    cache: StreamingMarkdownStateCache,
    entries: List<ReplyEntry>?,
) {
    val streaming =
        remember(entries) {
            entries.orEmpty().mapNotNullTo(HashSet()) { entry ->
                when (entry) {
                    is ReplyEntry.Answer -> entry.item.id.takeIf { entry.item.streaming }
                    is ReplyEntry.Thought -> entry.item.id.takeIf { entry.item.streaming }
                    else -> null
                }
            }
        }
    LaunchedEffect(cache, streaming) { cache.discardWhenUnused(streaming) }
}

@Composable
private fun ReplyRow(
    entry: ReplyEntry,
    cache: StreamingMarkdownStateCache,
    palette: AssistantPalette,
    onExpandQuestion: () -> Unit,
    externalSelecting: Boolean,
) {
    when (entry) {
        is ReplyEntry.Question -> QuestionRow(entry, palette, onExpandQuestion)
        is ReplyEntry.Work -> WorkRow(entry.item)
        is ReplyEntry.Answer ->
            AnswerBlock(
                entry.item,
                cache,
                wrapSelection = false,
                externalSelectionActive = externalSelecting,
            )
        is ReplyEntry.Thought ->
            ThoughtBlock(
                entry.item,
                cache,
                wrapSelection = false,
                externalSelectionActive = externalSelecting,
            )
        is ReplyEntry.Problem -> NoticeRow(entry.item, wrapSelection = false)
        is ReplyEntry.Status -> StatusRow(entry)
    }
}

private val QuestionShape =
    SquircleShape(
        topStart = ZetaCorner.Card,
        topEnd = ZetaCorner.Card,
        bottomEnd = ZetaCorner.Micro,
        bottomStart = ZetaCorner.Card,
    )

@Composable
private fun QuestionRow(
    question: ReplyEntry.Question,
    palette: AssistantPalette,
    onExpandQuestion: () -> Unit,
) {
    val bubble = MiuixTheme.colorScheme.userBubble
    Column(
        modifier = Modifier.fillMaxWidth().padding(horizontal = ReplyInset, vertical = 4.dp),
        horizontalAlignment = Alignment.End,
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        question.screen?.let { screen ->
            Row(
                modifier =
                    Modifier.widthIn(max = 260.dp)
                        .clip(SquircleShape(ZetaCorner.Nested))
                        .background(bubble)
                        .padding(start = 6.dp, end = 10.dp, top = 5.dp, bottom = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ScreenThumbnail(screen.thumbnail, palette)
                Text(
                    text = screen.app,
                    fontSize = 14.sp,
                    lineHeight = 19.sp,
                    color = palette.secondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(start = 8.dp),
                )
            }
        }
        if (question.text.isNotEmpty()) {
            val textLen = question.text.length
            val textHash = question.text.hashCode()
            var expanded by
                rememberSaveable(question.key, textLen, textHash) { mutableStateOf(false) }
            val (previewText, truncated) =
                remember(question.text) {
                    collapsedUserPreview(question.text, QuestionCollapsedLines)
                }
            var visualOverflow by
                remember(question.key, textLen, textHash) { mutableStateOf(false) }
            val overflows = truncated || visualOverflow
            val textStyle =
                MiuixTheme.textStyles.body1.copy(
                    lineHeight = 23.sp,
                    lineHeightStyle = EditorialLineHeightStyle,
                )
            Column(
                modifier =
                    Modifier.widthIn(max = 316.dp)
                        .clip(QuestionShape)
                        .background(bubble)
                        .padding(horizontal = 14.dp, vertical = 9.dp),
            ) {
                SelectableText(
                    text = if (expanded) question.text else previewText,
                    style = textStyle,
                    color = MiuixTheme.colorScheme.onBackground,
                    maxLines = if (expanded) Int.MAX_VALUE else QuestionCollapsedLines,
                    overflow = if (expanded) TextOverflow.Clip else TextOverflow.Ellipsis,
                    onTextLayout = {
                        if (!expanded && !truncated) visualOverflow = it.hasVisualOverflow
                    },
                )
                if (overflows || expanded) {
                    DisableSelection {
                        FoldToggleRow(
                            text = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                            expanded = expanded,
                            contentPadding = PaddingValues(top = 8.dp, bottom = 2.dp),
                        ) {
                            if (!expanded) onExpandQuestion()
                            expanded = !expanded
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun WorkRow(item: WorkItem) {
    var open by rememberSaveable(item.id) { mutableStateOf(false) }
    FoldBlock(
        open = open,
        modifier = Modifier.padding(horizontal = ReplyInset),
        level = FoldHeaderLevel.Step,
        header = {
            FoldHeaderRow(
                icon = workIcon(item.steps.lastOrNull { it.running }),
                title = WorkSummary.text(item),
                expanded = open,
                onClick = { open = !open },
                level = FoldHeaderLevel.Step,
                active = item.running,
            )
        },
    ) {
        Column { item.steps.forEach { step -> WorkStepRow(step, onOpenSubagent = null) } }
    }
}

@Composable
private fun StatusRow(status: ReplyEntry.Status) {
    FoldHeaderRow(
        icon = if (status.attention) ZetaIcons.ShieldAlert else ZetaIcons.Lightbulb,
        title = status.text,
        expanded = null,
        onClick = null,
        modifier = Modifier.padding(horizontal = ReplyInset),
        level = FoldHeaderLevel.Step,
        active = status.active || status.attention,
    )
}
