package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.gestures.animateScrollBy
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.InlineTrailingVisibility
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ChatPanelContentPadding
import com.dzshzx.zeta.ui.components.miuix.ChatPanelShape
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.InPanelSurface
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.MarkdownInlineStyle
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StreamingGfmParserSession
import com.dzshzx.zeta.ui.markdown.findSegments
import com.dzshzx.zeta.ui.markdown.rememberMarkdownStyle
import com.dzshzx.zeta.ui.markdown.staticMarkdownDocumentCache
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.conflate
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import top.yukonga.miuix.kmp.basic.InputField
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

fun Modifier.findViewport(find: ChatFindState): Modifier = onGloballyPositioned {
    find.viewport = it.boundsInRoot()
}

/**
 * 能查的段：提问的正文，和已经写完的回答排版后的文字（优先核心拆图后的 [AnswerItem.displayText]，和回答块画的是同一份）。
 * 工具步骤和思考折叠着，不查。写完的回答不再变，它的段按消息记下来，重算时只解析新来的（或改过的）回答。
 * 解析结果不放进回答显示共用的缓存：那里只放得下几十份，整个对话解析一遍会把屏上回答的挤掉，滚动时又要重新解析。 只在一个线程上用（查找的那个协程）。
 */
class FindSegments(private val inline: MarkdownInlineStyle) {
    /** 回答 id → 算段时的正文和段。 */
    private var answers = HashMap<String, Pair<String, List<FindSegment>>>()

    /** 提问 id → 分段时的正文和段。 */
    private var users = HashMap<String, Pair<String, List<FindSegment>>>()

    fun of(items: List<ChatItem>): List<FindSegment> {
        val keptAnswers = HashMap<String, Pair<String, List<FindSegment>>>()
        val keptUsers = HashMap<String, Pair<String, List<FindSegment>>>()
        val segments = ArrayList<FindSegment>()
        for (item in items) {
            if (item is UserItem && item.text.isNotEmpty()) {
                val entry =
                    users[item.id]?.takeIf { it.first == item.text }
                        ?: (item.text to
                            splitUserTextChunks(item.text).map { chunk ->
                                FindSegment(item.id, chunk.start, chunk.text)
                            })
                keptUsers[item.id] = entry
                segments += entry.second
            }
            val written =
                when {
                    item is AnswerItem && !item.streaming -> item.displayText
                    item is ThoughtItem && !item.streaming -> item.displayText
                    else -> null
                }
            if (written != null) {
                val entry =
                    answers[item.id]?.takeIf { it.first == written }
                        ?: (written to parse(item.id, written))
                keptAnswers[item.id] = entry
                segments += entry.second
            }
        }
        answers = keptAnswers
        users = keptUsers
        return segments
    }

    private fun parse(id: String, text: String): List<FindSegment> {
        if (text.isBlank()) return emptyList()
        val document =
            staticMarkdownDocumentCache.get(text, inline)
                ?: StreamingGfmParserSession()
                    // 只要文字，不用给代码着色
                    .parse(text, isComplete = true, style = inline.copy(syntax = null))
                    .document
        return document.findSegments().map { (block, content) -> FindSegment(id, block, content) }
    }
}

/**
 * 查找在聊天列表这边要做的事：内容或查找词变了就重算命中，跳到一处时把它滚进视野。 [leading] 是列表里排在消息前面的项数（“更早的记录”那行），[topInset]
 * 是盖在列表上面的顶栏高度，[bottomInsetPx] 在跳转时实时读取底栏遮挡高度。 跳转前调 [onJump]（停掉贴底跟随，不然新内容一来又被拽回底部）。
 */
@Composable
fun ChatFindDriver(
    find: ChatFindState,
    items: List<ChatItem>,
    listState: LazyListState,
    leading: Int,
    topInset: Dp,
    bottomInsetPx: () -> Int = { 0 },
    onJump: () -> Unit,
    resolveIndex: ((FindMatch) -> Int)? = null,
) {
    val inline = rememberMarkdownStyle(MarkdownTone.Answer).inline
    val latestItems by rememberUpdatedState(items)
    val latestLeading by rememberUpdatedState(leading)
    val latestBottomInsetPx by rememberUpdatedState(bottomInsetPx)
    val latestOnJump by rememberUpdatedState(onJump)
    val latestResolveIndex by rememberUpdatedState(resolveIndex)
    val shortcuts = LocalChatShortcutHost.current
    val jumpScope = rememberCoroutineScope()
    DisposableEffect(shortcuts, listState, jumpScope) {
        if (shortcuts == null) return@DisposableEffect onDispose {}
        val jumpHandler: (Int) -> Boolean = { delta ->
            val target =
                resolveAdjacentUserTurnIndex(
                    items = latestItems,
                    firstVisibleItemIndex = listState.firstVisibleItemIndex,
                    leading = latestLeading,
                    delta = delta,
                    resolveItemIndex =
                        latestResolveIndex?.let { resolve ->
                            { id -> resolve(FindMatch(id, 0, 0, 0)) }
                        },
                )
            if (target == null) {
                false
            } else {
                latestOnJump()
                jumpScope.launch { listState.animateScrollToItem(target) }
                true
            }
        }
        shortcuts.jumpUserTurnAction = jumpHandler
        onDispose {
            if (shortcuts.jumpUserTurnAction === jumpHandler) shortcuts.jumpUserTurnAction = null
        }
    }
    LaunchedEffect(find, find.active, inline) {
        if (!find.active) return@LaunchedEffect
        val segments = FindSegments(inline)
        snapshotFlow { ChatFind.normalize(find.input) to latestItems }
            .conflate()
            .collect { (query, list) ->
                val (found, order) =
                    withContext(Dispatchers.Default) { findMatches(segments, list, query) }
                // 命中会触发展开折叠气泡，须在更新 find.query 前暂停贴底跟随，避免同帧布局被拉回底部。
                if (found.isNotEmpty()) latestOnJump()
                find.update(query, found, order)
                delay(120)
            }
    }
    val density = LocalDensity.current
    LaunchedEffect(find, find.jumps) {
        if (find.jumps == 0) return@LaunchedEffect
        val match = find.current ?: return@LaunchedEffect
        val targetIndex =
            latestResolveIndex?.invoke(match)
                ?: latestItems
                    .indexOfFirst { it.id == match.itemId }
                    .let {
                        if (it < 0) -1 else it + latestLeading
                    }
        if (targetIndex < 0) return@LaunchedEffect
        latestOnJump()
        val top = with(density) { topInset.toPx() }
        val margin = with(density) { 24.dp.toPx() }
        scrollToMatch(
            find = find,
            match = match,
            listState = listState,
            index = targetIndex,
            topInset = top,
            bottomInsetPx = { latestBottomInsetPx() },
            margin = margin,
        )
    }
}

private fun findMatches(
    segments: FindSegments,
    list: List<ChatItem>,
    query: String,
): Pair<List<FindMatch>, Map<String, Int>> {
    if (query.isEmpty()) return emptyList<FindMatch>() to emptyMap()
    val found = ChatFind.matches(segments.of(list), query)
    if (found.isEmpty()) return found to emptyMap()
    return found to list.withIndex().associate { it.value.id to it.index }
}

private suspend fun scrollToMatch(
    find: ChatFindState,
    match: FindMatch,
    listState: LazyListState,
    index: Int,
    topInset: Float,
    bottomInsetPx: () -> Int,
    margin: Float,
) {
    if (listState.layoutInfo.visibleItemsInfo.none { it.index == index })
        listState.scrollToItem(index)
    val bounds =
        withTimeoutOrNull(1_000) {
            snapshotFlow { find.placedFor(match) }.filterNotNull().first()
        } ?: return
    val viewport = find.viewport ?: return
    val top = viewport.top + topInset
    val bottom = (viewport.bottom - bottomInsetPx()).coerceAtLeast(top)
    if (bounds.top >= top + margin && bounds.bottom <= bottom - margin) return
    listState.animateScrollBy(bounds.top - (top + (bottom - top) * 0.3f))
}

/**
 * 查找栏：查找时顶替输入栏。搜索输入胶囊，后面是命中计数和上一个、下一个、关闭；下面一行说明查的范围。 查的是整个对话：打开查找栏时界面把还没载入的更早记录一次载完，[earlierLeft]
 * 是还剩几条没载入， [earlierProblem] 是载不下去时的说明（这时只查载入了的）。
 */
@Composable
fun ChatFindBar(
    find: ChatFindState,
    earlierLeft: Int,
    earlierProblem: String?,
    modifier: Modifier = Modifier,
    backEnabled: Boolean = true,
) {
    BackHandler(enabled = backEnabled, onBack = find::close)
    val count = find.matches.size
    Box(modifier = modifier.fillMaxWidth()) {
        Box(modifier = Modifier.matchParentSize().chatPanelSurface())
        Column(
            modifier =
                Modifier.fillMaxWidth().clip(ChatPanelShape).padding(ChatPanelContentPadding),
        ) {
            InPanelSurface {
                ChatFindInputRow(find, count, earlierLeft, earlierProblem)
                ChatFindHintText(earlierLeft, earlierProblem)
            }
        }
    }
}

@Composable
private fun ChatFindInputRow(
    find: ChatFindState,
    count: Int,
    earlierLeft: Int,
    earlierProblem: String?,
) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        InputField(
            query = find.input,
            onQueryChange = { find.input = it },
            onSearch = { find.next() },
            expanded = true,
            onExpandedChange = {},
            modifier = Modifier.weight(1f),
            label = Strings.chatFindInChat(),
            color = colors.tonalFill,
        )
        val countVisible = find.query.isNotEmpty()
        val shownCountText =
            rememberRetained(
                if (countVisible) matchCountText(find.index, count, earlierLeft, earlierProblem)
                else null,
            )
        InlineTrailingVisibility(
            visible = countVisible,
            expandFrom = Alignment.End,
            label = "chat-find-count",
        ) {
            shownCountText?.let { text ->
                Text(
                    text = text,
                    style = MiuixTheme.textStyles.footnote1,
                    color =
                        if (count == 0) colors.onSurfaceVariantActions
                        else colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                    modifier =
                        Modifier.widthIn(max = 96.dp)
                            .padding(start = ZetaSpacing.Sm, end = ZetaSpacing.Xxs)
                            .semantics { liveRegion = LiveRegionMode.Polite },
                )
            }
        }
        BarButton(
            ZetaIcons.ChevronUp,
            Strings.chatPrevious(),
            enabled = count > 0,
            onClick = find::previous,
        )
        BarButton(
            ZetaIcons.ChevronDown,
            Strings.chatNext(),
            enabled = count > 0,
            onClick = find::next,
        )
        BarButton(
            MiuixSymbolIcons.Close1,
            Strings.chatCloseFind(),
            enabled = true,
            onClick = find::close,
        )
    }
}

@Composable
private fun ChatFindHintText(earlierLeft: Int, earlierProblem: String?) {
    Text(
        text =
            if (earlierProblem != null)
                Strings.chatFindHintEarlierFailed(earlierProblem, earlierLeft)
            else Strings.chatFindHint(),
        style = MiuixTheme.textStyles.footnote2,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        maxLines = 2,
        overflow = TextOverflow.Ellipsis,
        modifier =
            Modifier.padding(
                start = ZetaSpacing.MdPlus,
                end = ZetaSpacing.MdPlus,
                top = ZetaSpacing.XsPlus,
            ),
    )
}

private fun matchCountText(
    index: Int,
    count: Int,
    earlierLeft: Int,
    earlierProblem: String?,
): String =
    when {
        count > 0 -> "${index + 1}/$count"
        earlierLeft > 0 && earlierProblem == null -> Strings.chatFinding()
        else -> Strings.chatNoResults()
    }

@Composable
private fun BarButton(
    icon: ImageVector,
    description: String,
    enabled: Boolean,
    onClick: () -> Unit,
) =
    FlatIconButton(
        icon,
        description,
        size = IconButtonSize.Medium,
        enabled = enabled,
        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        onClick = onClick,
    )
