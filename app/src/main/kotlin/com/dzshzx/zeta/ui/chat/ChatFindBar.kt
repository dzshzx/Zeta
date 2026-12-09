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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.miuix.ChatPanelContentPadding
import com.dzshzx.zeta.ui.components.miuix.ChatPanelShape
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.OnGlassPanel
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.chatPanelSurface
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
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import top.yukonga.miuix.kmp.basic.InputField
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 聊天列表在根坐标里的范围，查找跳转时据此判断命中处在不在视野里。 */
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

    fun of(items: List<ChatItem>): List<FindSegment> {
        val kept = HashMap<String, Pair<String, List<FindSegment>>>()
        val segments = ArrayList<FindSegment>()
        for (item in items) {
            if (item is UserItem && item.text.isNotEmpty())
                segments += FindSegment(item.id, 0, item.text)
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
                kept[item.id] = entry
                segments += entry.second
            }
        }
        // 不在列表里的（删掉、剪掉的）跟着丢掉
        answers = kept
        return segments
    }

    private fun parse(id: String, text: String): List<FindSegment> {
        if (text.isBlank()) return emptyList()
        val document =
            staticMarkdownDocumentCache.get(text, inline)
                ?: StreamingGfmParserSession()
                    .parse(text, isComplete = true, style = inline)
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
) {
    val inline = rememberMarkdownStyle(MarkdownTone.Answer).inline
    val latestItems by rememberUpdatedState(items)
    val latestLeading by rememberUpdatedState(leading)
    val latestBottomInsetPx by rememberUpdatedState(bottomInsetPx)
    // 打字和流式输出时节流而不是防抖：一直有新内容时也能定时算一遍
    LaunchedEffect(find, find.active, inline) {
        if (!find.active) return@LaunchedEffect
        val segments = FindSegments(inline)
        snapshotFlow { ChatFind.normalize(find.input) to latestItems }
            .conflate()
            .collect { (query, list) ->
                // 命中和条目的先后（换选中哪个时用）都在后台算，主线程只收结果
                val (found, order) =
                    withContext(Dispatchers.Default) { findMatches(segments, list, query) }
                find.update(query, found, order)
                delay(120)
            }
    }
    val density = LocalDensity.current
    val latestOnJump by rememberUpdatedState(onJump)
    LaunchedEffect(find, find.jumps) {
        if (find.jumps == 0) return@LaunchedEffect
        val match = find.current ?: return@LaunchedEffect
        val position = latestItems.indexOfFirst { it.id == match.itemId }
        if (position < 0) return@LaunchedEffect
        latestOnJump()
        val top = with(density) { topInset.toPx() }
        val margin = with(density) { 24.dp.toPx() }
        scrollToMatch(
            find = find,
            match = match,
            listState = listState,
            index = position + latestLeading,
            topInset = top,
            bottomInsetPx = { latestBottomInsetPx() },
            margin = margin,
        )
    }
}

/** 查 [query] 的命中，和各条目在列表里的位置（有命中时才算）。 */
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

/**
 * 把命中处 [match]（在列表第 [index] 项）滚进视野：不在屏上的先滚到那条消息，等它排好版报上位置，再把命中处挪到视野上部三分之一处。 [topInset]
 * 是盖在列表上面的顶栏高度，[bottomInsetPx] 实时读取盖在列表底部的底栏高度，命中处离视野上下边不到 [margin] 时也挪。
 */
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
        Box(modifier = Modifier.matchParentSize().graphicsLayer().chatPanelSurface())
        Column(
            modifier =
                Modifier.fillMaxWidth().clip(ChatPanelShape).padding(ChatPanelContentPadding),
        ) {
            OnGlassPanel {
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
        // 一直是展开（编辑）状态：出现时就拿到焦点，搜索键跳到下一个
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
        if (find.query.isNotEmpty()) {
            Text(
                text = matchCountText(find.index, count, earlierLeft, earlierProblem),
                style = MiuixTheme.textStyles.footnote1,
                color =
                    if (count == 0) colors.onSurfaceVariantActions
                    else colors.onSurfaceVariantSummary,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = 96.dp).padding(start = 8.dp, end = 2.dp),
            )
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
            // 载入更早记录的进度不写在这里：列表顶上的胶囊和命中计数（「正在查找」）已经说了；这行平时只有一行，
            // 不因为载入中变成两行把搜索框顶上去
            if (earlierProblem != null)
                Strings.chatFindHintEarlierFailed(earlierProblem, earlierLeft)
            else Strings.chatFindHint(),
        style = MiuixTheme.textStyles.footnote2,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        modifier = Modifier.padding(start = 14.dp, end = 14.dp, top = 6.dp),
    )
}

/** 查找栏里的命中计数：第几个/共几个；没有命中时看更早的记录还载不载。 */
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

/** 查找栏的小按钮。 */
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
