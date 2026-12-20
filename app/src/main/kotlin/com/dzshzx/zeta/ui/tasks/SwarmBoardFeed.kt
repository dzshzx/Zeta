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
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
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
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmTextToken
import com.dzshzx.zeta.core.safeCut
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.collapsedUserPreview
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FilterPillRow
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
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
    val earlierError: String?,
    val onSelectMember: (String) -> Unit,
    val onSelectChannel: (String) -> Unit,
    val onLoadEarlier: () -> Unit,
    val onLocateSeq: (Int) -> Unit,
)

internal fun LazyListScope.swarmFeedItems(
    board: SwarmPage,
    displayedMessages: List<SwarmMessage>,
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
                tone = StatusTone.Neutral,
            )
        }
    }
    if (displayedMessages.isEmpty()) {
        val filtered = callbacks.memberFilter.isNotEmpty() || callbacks.channelFilter.isNotEmpty()
        cardListGroup(key = "feed-empty") {
            item(key = "state") {
                when {
                    !board.loaded -> LoadingRow(Strings.swarmLoading())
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
            ListNotice(text = callbacks.earlierError, tone = StatusTone.Neutral)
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
        modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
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
        modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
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
    val targetBg = if (highlighted) colors.primary.copy(alpha = 0.14f) else cardSurfaceColor()
    val containerColor by animateColorAsState(targetBg, label = "swarm-post-bg")
    val isBrief = msg.kind.equals("brief", ignoreCase = true)

    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = 12.dp)
                .padding(bottom = 12.dp)
                .cardSurface(containerColor)
                .padding(start = 16.dp, end = 16.dp, top = 13.dp, bottom = 14.dp),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            SwarmPostHeader(msg, isBrief)
            if (msg.text.isNotBlank()) {
                Spacer(Modifier.height(8.dp))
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
    val bodyStyle = MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, lineHeight = 21.sp)
    val saveKey = if (msg.seq > 0) msg.seq else msg.text.hashCode()
    var expanded by rememberSaveable(saveKey) { mutableStateOf(false) }
    var visualOverflow by remember(saveKey, msg.text) { mutableStateOf(false) }
    // 折叠态流式截断构建预览，避免未展开时先全量构建超长 AnnotatedString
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
    val overflows = truncated || visualOverflow
    val backdrop = rememberInlineCodeBackdrop(annotated)
    val bodyModifier = Modifier.fillMaxWidth().inlineCodeBackdrop(backdrop)
    Column(Modifier.fillMaxWidth()) {
        if (!expanded && overflows) {
            Text(
                text = annotated,
                style = bodyStyle,
                color = colors.onBackground,
                maxLines = SWARM_COLLAPSED_LINES,
                overflow = TextOverflow.Ellipsis,
                modifier = bodyModifier,
                onTextLayout = {
                    backdrop?.onTextLayout(it)
                    if (!truncated) visualOverflow = it.hasVisualOverflow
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
                        if (!expanded && !truncated) {
                            visualOverflow = it.lineCount > SWARM_COLLAPSED_LINES
                        }
                    },
                )
            }
        }
        if (overflows || expanded) {
            DisableSelection {
                FoldToggleRow(
                    text = if (expanded) Strings.chatCollapse() else Strings.chatExpand(),
                    expanded = expanded,
                    contentPadding = PaddingValues(top = 6.dp, bottom = 2.dp),
                ) {
                    expanded = !expanded
                }
            }
        }
    }
}

private fun buildSwarmBodyPreview(
    tokens: List<SwarmTextToken>,
    fallbackText: String,
    primary: Color,
    onLocateSeq: (Int) -> Unit,
): Pair<AnnotatedString, Boolean> {
    if (tokens.isEmpty()) {
        val (preview, truncated) = collapsedUserPreview(fallbackText, SWARM_COLLAPSED_LINES)
        return AnnotatedString(preview) to truncated
    }
    val maxLines = SWARM_COLLAPSED_LINES + 6
    var lines = 0
    var chars = 0
    var truncated = false
    val mentionStyle = SpanStyle(color = primary, fontWeight = ZetaFontWeight.Label)
    val seqStyles =
        TextLinkStyles(
            style = SpanStyle(color = primary, fontWeight = ZetaFontWeight.Label),
            pressedStyle = SpanStyle(color = primary.copy(alpha = 0.6f)),
        )
    val seqFill = primary.copy(alpha = 0.12f)
    val text = buildAnnotatedString {
        for (i in tokens.indices) {
            val token = tokens[i]
            val piece = token.text
            if (piece.isEmpty()) continue
            val cutAt = findSwarmCut(piece, lines, chars, maxLines, SWARM_COLLAPSED_MAX_CHARS)
            if (cutAt >= 0) {
                if (cutAt > 0) {
                    val head = piece.substring(0, cutAt)
                    if (token.kind == SwarmTextToken.SEQ_REF && cutAt < piece.length) {
                        append(head)
                    } else {
                        appendSwarmToken(token, head, mentionStyle, seqStyles, seqFill, onLocateSeq)
                    }
                }
                truncated = cutAt < piece.length || i < tokens.lastIndex
                break
            }
            appendSwarmToken(token, piece, mentionStyle, seqStyles, seqFill, onLocateSeq)
            chars += piece.length
            for (ch in piece) if (ch == '\n') lines++
        }
    }
    return text to truncated
}

private fun findSwarmCut(
    piece: String,
    existingLines: Int,
    existingChars: Int,
    maxLines: Int,
    maxChars: Int,
): Int {
    var lines = existingLines
    for (i in piece.indices) {
        if (piece[i] == '\n') {
            lines++
            if (lines >= maxLines) return safeCut(piece, i)
        }
        if (existingChars + i >= maxChars) {
            return safeCut(piece, i + 1)
        }
    }
    return -1
}

private fun buildSwarmBodyText(
    tokens: List<SwarmTextToken>,
    fallbackText: String,
    primary: Color,
    onLocateSeq: (Int) -> Unit,
): AnnotatedString {
    val mentionStyle = SpanStyle(color = primary, fontWeight = ZetaFontWeight.Label)
    val seqStyles =
        TextLinkStyles(
            style = SpanStyle(color = primary, fontWeight = ZetaFontWeight.Label),
            pressedStyle = SpanStyle(color = primary.copy(alpha = 0.6f)),
        )
    val seqFill = primary.copy(alpha = 0.12f)
    return buildAnnotatedString {
        if (tokens.isEmpty()) {
            append(fallbackText)
            return@buildAnnotatedString
        }
        tokens.forEach { token ->
            appendSwarmToken(token, token.text, mentionStyle, seqStyles, seqFill, onLocateSeq)
        }
    }
}

private fun AnnotatedString.Builder.appendSwarmToken(
    token: SwarmTextToken,
    text: String,
    mentionStyle: SpanStyle,
    seqStyles: TextLinkStyles,
    seqFill: Color,
    onLocateSeq: (Int) -> Unit,
) {
    when (token.kind) {
        SwarmTextToken.CODE -> withInlineCode { append(text) }
        SwarmTextToken.MENTION -> withStyle(mentionStyle) { append(text) }
        SwarmTextToken.SEQ_REF ->
            withLink(
                LinkAnnotation.Clickable(
                    tag = "seq-${token.seq}",
                    styles = seqStyles,
                    linkInteractionListener = { onLocateSeq(token.seq) },
                ),
            ) {
                withInlineBlock(SpanStyle(), fill = seqFill) { append(text) }
            }
        else -> append(text)
    }
}
