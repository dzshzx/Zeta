package com.dzshzx.zeta.assistant

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.AnswerBlock
import com.dzshzx.zeta.ui.chat.ChatItemInsets
import com.dzshzx.zeta.ui.chat.LocalChatItemInsets
import com.dzshzx.zeta.ui.chat.NoticeRow
import com.dzshzx.zeta.ui.chat.ThoughtBlock
import com.dzshzx.zeta.ui.chat.WorkStepRow
import com.dzshzx.zeta.ui.chat.rememberFollowBottom
import com.dzshzx.zeta.ui.chat.workIcon
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberSelectableTextBlock
import com.dzshzx.zeta.ui.components.selectableTextBlock
import com.dzshzx.zeta.ui.components.userBubble
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownStateCache
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val ReplyInset = 16.dp

/**
 * 回答区：上面是一问一答排下来的滚动区，下面靠右一个「在 Zeta 中继续」。回答只在这里读（[reply]），流式出字时外面那一列不重组。
 *
 * 量给 [SheetState] 的两项：滚动视口的高度（[SheetState.viewport]）和回答内容放开最小高度约束后的自然高度（[SheetState.content]），
 * 面板据此按需长高。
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
    val scroll = rememberScrollState()
    val cache = remember { StreamingMarkdownStateCache() }
    val view = reply()
    DiscardFinishedAnswers(cache, view?.entries)
    val follow = rememberFollowBottom(scroll, active = view?.busy == true)
    val questions = view?.questions ?: 0
    LaunchedEffect(questions) { follow.resume() }
    Column(
        modifier =
            modifier.fillMaxWidth().graphicsLayer {
                alpha = appear.value
                translationY = (1f - appear.value) * 14.dp.toPx()
            },
    ) {
        ProvideSelectionScrollViewport(
            scrollable = scroll,
            edgeZone = 36.dp,
            onPauseFollow = follow::pause,
            modifier = Modifier.weight(1f).fillMaxWidth(),
        ) {
            Box(
                modifier =
                    Modifier.fillMaxWidth()
                        .onSizeChanged { sheet.viewport = it.height }
                        .sheetDrag(sheet, scroll, onRelease)
                        .verticalScroll(scroll),
            ) {
                val replyInsets = ChatItemInsets(text = ReplyInset, card = ReplyInset)
                CompositionLocalProvider(LocalChatItemInsets provides replyInsets) {
                    Column(
                        modifier =
                            Modifier.fillMaxWidth()
                                .layout { measurable, constraints ->
                                    // 滚动区会把视口高度当最小高度传下来，放开它量到的才是回答本身的高度
                                    val placeable =
                                        measurable.measure(constraints.copy(minHeight = 0))
                                    sheet.content = placeable.height
                                    val height = maxOf(placeable.height, constraints.minHeight)
                                    layout(placeable.width, height) { placeable.place(0, 0) }
                                }
                                .padding(top = 2.dp, bottom = 8.dp),
                    ) {
                        view?.entries?.forEach { entry ->
                            key(entry.key) { ReplyRow(entry, cache, palette) }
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
) {
    when (entry) {
        is ReplyEntry.Question -> QuestionRow(entry, palette)
        is ReplyEntry.Work -> WorkRow(entry.item)
        is ReplyEntry.Answer -> AnswerBlock(entry.item, cache)
        is ReplyEntry.Thought -> ThoughtBlock(entry.item, cache)
        is ReplyEntry.Problem -> NoticeRow(entry.item)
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
private fun QuestionRow(question: ReplyEntry.Question, palette: AssistantPalette) {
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
            TextSelectionContainer(
                modifier =
                    Modifier.widthIn(max = 316.dp)
                        .clip(QuestionShape)
                        .background(bubble)
                        .padding(horizontal = 14.dp, vertical = 9.dp),
            ) {
                val selectable = rememberSelectableTextBlock()
                Text(
                    text = question.text,
                    style =
                        MiuixTheme.textStyles.body1.copy(
                            lineHeight = 23.sp,
                            lineHeightStyle = EditorialLineHeightStyle,
                        ),
                    color = MiuixTheme.colorScheme.onBackground,
                    modifier = Modifier.selectableTextBlock(selectable),
                    onTextLayout = { selectable?.onTextLayout(it) },
                )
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
