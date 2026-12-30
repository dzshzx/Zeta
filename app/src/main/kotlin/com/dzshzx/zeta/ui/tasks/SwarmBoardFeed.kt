package com.dzshzx.zeta.ui.tasks

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.collapsedTextPreview
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmTextToken
import com.dzshzx.zeta.core.safeCut
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.EditorialLineHeightStyle
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FilterPillRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.TextOverflowFoldToggle
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.rememberTextOverflowFoldState
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.withInlineBlock
import com.dzshzx.zeta.ui.components.withInlineCode
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val SWARM_COLLAPSED_LINES = 10
private const val SWARM_COLLAPSED_MAX_CHARS = 900

internal data class SwarmFeedCallbacks(
    val memberFilter: String,
    val channelFilter: String,
    val loadingEarlier: Boolean,
    val highlightedSeq: Int?,
    val statusHint: String?,
    val statusHintIsError: Boolean = false,
    val earlierError: String?,
    val onSelectMember: (String) -> Unit,
    val onSelectChannel: (String) -> Unit,
    val onLoadEarlier: () -> Unit,
    val onLocateSeq: (Int) -> Unit,
)

internal fun LazyListScope.swarmFeedItems(
    board: SwarmPage,
    displayedMessages: List<SwarmMessage>,
    suppressLoading: Boolean = false,
    callbacks: SwarmFeedCallbacks,
) {
    val channels = board.visibleChannels
    item(key = "feed-filters") {
        SwarmFeedFilterSection(
            members = board.filterChoices,
            channels = channels,
            memberFilter = callbacks.memberFilter,
            channelFilter = callbacks.channelFilter,
            onSelectMember = callbacks.onSelectMember,
            onSelectChannel = callbacks.onSelectChannel,
        )
    }
    if (!callbacks.statusHint.isNullOrBlank()) {
        item(key = "feed-hint") {
            ListNotice(
                text = callbacks.statusHint,
                tone = if (callbacks.statusHintIsError) StatusTone.Error else StatusTone.Neutral,
            )
        }
    }
    if (displayedMessages.isEmpty()) {
        if (!board.loaded && suppressLoading) return
        val filtered = callbacks.memberFilter.isNotEmpty() || callbacks.channelFilter.isNotEmpty()
        cardListGroup(key = "feed-empty") {
            item(key = "state") {
                when {
                    !board.loaded -> LoadingRow(CoreStrings.swarmLoading())
                    filtered -> EmptyRow(Strings.swarmFeedEmptyFiltered())
                    else -> EmptyRow(Strings.swarmFeedEmpty())
                }
            }
        }
        swarmEarlierItems(board, callbacks)
        return
    }
    itemsIndexed(
        displayedMessages,
        key = { index, msg ->
            if (msg.seq > 0) "msg:${msg.seq}"
            else "msg:unseq:${displayedMessages.lastIndex - index}"
        },
        contentType = { _, _ -> "swarm_msg" },
    ) { _, msg ->
        SwarmPostCard(
            msg = msg,
            highlighted = callbacks.highlightedSeq == msg.seq,
            onLocateSeq = callbacks.onLocateSeq,
        )
    }
    swarmEarlierItems(board, callbacks)
}

private fun LazyListScope.swarmEarlierItems(board: SwarmPage, callbacks: SwarmFeedCallbacks) {
    if (board.omitted <= 0) return
    item(key = "feed-earlier") {
        SwarmLoadEarlierRow(
            omitted = board.omitted,
            loading = callbacks.loadingEarlier,
            onClick = callbacks.onLoadEarlier,
        )
    }
    if (!callbacks.earlierError.isNullOrBlank()) {
        item(key = "feed-earlier-error") {
            ListNotice(text = callbacks.earlierError, tone = StatusTone.Error)
        }
    }
}

@Composable
private fun SwarmFeedFilterSection(
    members: List<String>,
    channels: List<SwarmChannel>,
    memberFilter: String,
    channelFilter: String,
    onSelectMember: (String) -> Unit,
    onSelectChannel: (String) -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth().padding(bottom = ZetaSpacing.SmPlus),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
    ) {
        FilterPillRow(
            memberFilter,
            onSelectMember,
            Modifier.fillMaxWidth(),
            ignoreCase = true,
            edgePadding = 12.dp,
        ) {
            option("", Strings.swarmFilterAll())
            members.forEach { option(it) }
        }
        if (channels.isNotEmpty()) {
            FilterPillRow(
                channelFilter,
                onSelectChannel,
                Modifier.fillMaxWidth(),
                ignoreCase = true,
                edgePadding = 12.dp,
            ) {
                option("main", "#main")
                channels.forEach { option(it.name, "#${it.name}") }
            }
        }
    }
}

@Composable
private fun SwarmLoadEarlierRow(omitted: Int, loading: Boolean, onClick: () -> Unit) {
    Box(
        modifier = Modifier.fillMaxWidth().padding(bottom = ZetaSpacing.SmPlus),
        contentAlignment = Alignment.Center,
    ) {
        ActionPill(
            text =
                if (loading) Strings.swarmLoadingEarlier() else Strings.swarmLoadEarlier(omitted),
            onClick = onClick,
            loading = loading,
        )
    }
}

@Composable
private fun SwarmPostCard(
    msg: SwarmMessage,
    highlighted: Boolean,
    onLocateSeq: (Int) -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    var everHighlighted by remember { mutableStateOf(highlighted) }
    if (highlighted) everHighlighted = true
    val containerColor =
        if (everHighlighted) {
            val animated by
                animateColorAsState(
                    targetValue =
                        if (highlighted) colors.primary.copy(alpha = 0.14f) else cardSurfaceColor(),
                    animationSpec = ZetaMotion.effectsStandard(),
                    label = "swarm-post-bg",
                )
            animated
        } else {
            cardSurfaceColor()
        }
    val isBrief = msg.kind.equals("brief", ignoreCase = true)

    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = ZetaSpacing.Md)
                .padding(bottom = ZetaSpacing.Md)
                .cardSurface(containerColor)
                .padding(
                    start = ZetaSpacing.Lg,
                    end = ZetaSpacing.Lg,
                    top = 13.dp,
                    bottom = ZetaSpacing.MdPlus,
                ),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            SwarmPostHeader(msg, isBrief)
            if (msg.text.isNotBlank()) {
                Spacer(Modifier.height(ZetaSpacing.Sm))
                SwarmMessageBody(msg = msg, onLocateSeq = onLocateSeq)
            }
        }
    }
}

@Composable
private fun SwarmPostHeader(msg: SwarmMessage, isBrief: Boolean) {
    val recipients = formatRecipients(msg)
    val customChannel =
        msg.channel.takeIf { it.isNotBlank() && !it.equals("main", ignoreCase = true) }
    val seqTime = buildString {
        append('#')
        append(msg.seq)
        val t = msg.shortTime.ifBlank { msg.time }
        if (t.isNotBlank()) {
            append(" · ")
            append(t)
        }
    }

    BoardMessageHeader(
        sender = msg.agent,
        recipients = recipients,
        time = seqTime,
        timeWidth = 120.dp,
        trailing = {
            if (isBrief) TextTag(Strings.swarmBriefTag())
            if (customChannel != null) TextTag("#$customChannel", Modifier.widthIn(max = 120.dp))
        },
    )
}

@Composable
private fun SwarmMessageBody(msg: SwarmMessage, onLocateSeq: (Int) -> Unit) {
    val colors = MiuixTheme.colorScheme
    val bodyStyle =
        MiuixTheme.textStyles.body2.copy(
            fontSize = 14.sp,
            lineHeight = 21.sp,
            lineHeightStyle = EditorialLineHeightStyle,
        )
    val textLen = msg.text.length
    val textHash = msg.text.hashCode()
    val saveKey = if (msg.seq > 0) msg.seq else textHash
    val baseFold =
        rememberTextOverflowFoldState(
            saveKey,
            textLen,
            textHash,
            truncated = false,
            visualResetKey = msg.tokens,
        )
    val expanded = baseFold.expanded
    // 折叠态流式截断构建预览，展开态跳过预览直接构建全文，避免双份构建与 O(T) 哈希
    val (annotated, truncated) =
        remember(msg.tokens, msg.text, colors.primary, onLocateSeq, expanded) {
            if (expanded) {
                buildSwarmBodyText(
                    tokens = msg.tokens,
                    fallbackText = msg.text,
                    primary = colors.primary,
                    onLocateSeq = onLocateSeq,
                ) to false
            } else {
                buildSwarmBodyPreview(
                    tokens = msg.tokens,
                    fallbackText = msg.text,
                    primary = colors.primary,
                    onLocateSeq = onLocateSeq,
                )
            }
        }
    val fold = remember(baseFold, truncated) { baseFold.withTruncated(truncated) }
    val backdrop = rememberInlineCodeBackdrop(annotated)
    val bodyModifier = Modifier.fillMaxWidth().inlineCodeBackdrop(backdrop)
    Column(Modifier.fillMaxWidth()) {
        if (!fold.expanded && fold.overflows) {
            Text(
                text = annotated,
                style = bodyStyle,
                color = colors.onBackground,
                maxLines = SWARM_COLLAPSED_LINES,
                overflow = TextOverflow.Ellipsis,
                modifier = bodyModifier,
                onTextLayout = {
                    backdrop?.onTextLayout(it)
                    if (!truncated) fold.updateVisualOverflow(it.hasVisualOverflow)
                },
            )
        } else {
            TextSelectionContainer(Modifier.fillMaxWidth()) {
                SelectableText(
                    text = annotated,
                    style = bodyStyle,
                    color = colors.onBackground,
                    modifier = bodyModifier,
                    onTextLayout = {
                        backdrop?.onTextLayout(it)
                        if (!truncated) {
                            fold.updateVisualOverflow(it.lineCount > SWARM_COLLAPSED_LINES)
                        }
                    },
                )
            }
        }
        TextOverflowFoldToggle(
            fold,
            contentPadding = PaddingValues(top = ZetaSpacing.XsPlus, bottom = ZetaSpacing.Xxs),
        )
    }
}

private class SwarmTokenStyles(primary: Color) {
    val mention = SpanStyle(color = primary, fontWeight = ZetaFontWeight.Label)
    val seq =
        TextLinkStyles(
            style = SpanStyle(color = primary, fontWeight = ZetaFontWeight.Label),
            pressedStyle = SpanStyle(color = primary.copy(alpha = 0.6f)),
        )
    val seqFill = primary.copy(alpha = 0.12f)
}

internal fun buildSwarmBodyPreview(
    tokens: List<SwarmTextToken>,
    fallbackText: String,
    primary: Color,
    onLocateSeq: (Int) -> Unit,
): Pair<AnnotatedString, Boolean> {
    if (tokens.isEmpty()) {
        val (preview, truncated) = collapsedTextPreview(fallbackText, SWARM_COLLAPSED_LINES)
        return AnnotatedString(preview) to truncated
    }
    val maxLines = SWARM_COLLAPSED_LINES + 6
    var lines = 0
    var chars = 0
    var truncated = false
    val styles = SwarmTokenStyles(primary)
    val text = buildAnnotatedString {
        for (i in tokens.indices) {
            val token = tokens[i]
            val piece = token.text
            if (piece.isEmpty()) continue
            val (cutAt, nextLines) =
                scanSwarmPiece(piece, lines, chars, maxLines, SWARM_COLLAPSED_MAX_CHARS)
            if (cutAt >= 0) {
                if (cutAt > 0) {
                    val head = piece.substring(0, cutAt)
                    if (token.kind == SwarmTextToken.SEQ_REF && cutAt < piece.length) {
                        append(head)
                    } else {
                        appendSwarmToken(token, head, styles, onLocateSeq)
                    }
                }
                truncated =
                    cutAt < piece.length ||
                        (i + 1..tokens.lastIndex).any { tokens[it].text.isNotEmpty() }
                break
            }
            appendSwarmToken(token, piece, styles, onLocateSeq)
            chars += piece.length
            lines = nextLines
        }
    }
    return text to truncated
}

/** 单遍扫描 [piece]：超限返回截断下标（>=0），否则返回 `-1` 与更新后的换行计数。 */
private fun scanSwarmPiece(
    piece: String,
    existingLines: Int,
    existingChars: Int,
    maxLines: Int,
    maxChars: Int,
): Pair<Int, Int> {
    var lines = existingLines
    for (i in piece.indices) {
        if (piece[i] == '\n') {
            lines++
            if (lines >= maxLines) return safeCut(piece, i) to lines
        }
        if (existingChars + i >= maxChars) {
            return safeCut(piece, i) to lines
        }
    }
    return -1 to lines
}

private fun buildSwarmBodyText(
    tokens: List<SwarmTextToken>,
    fallbackText: String,
    primary: Color,
    onLocateSeq: (Int) -> Unit,
): AnnotatedString {
    if (tokens.isEmpty()) return AnnotatedString(fallbackText)
    val styles = SwarmTokenStyles(primary)
    return buildAnnotatedString {
        tokens.forEach { token -> appendSwarmToken(token, token.text, styles, onLocateSeq) }
    }
}

private fun AnnotatedString.Builder.appendSwarmToken(
    token: SwarmTextToken,
    text: String,
    styles: SwarmTokenStyles,
    onLocateSeq: (Int) -> Unit,
) {
    when (token.kind) {
        SwarmTextToken.CODE -> withInlineCode { append(text) }
        SwarmTextToken.MENTION -> withStyle(styles.mention) { append(text) }
        SwarmTextToken.SEQ_REF ->
            withLink(
                LinkAnnotation.Clickable(
                    tag = "seq-${token.seq}",
                    styles = styles.seq,
                    linkInteractionListener = { onLocateSeq(token.seq) },
                ),
            ) {
                withInlineBlock(SpanStyle(), fill = styles.seqFill) { append(text) }
            }
        else -> append(text)
    }
}
