package com.dzshzx.zeta.ui.tasks

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmTextToken
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.SelectPill
import com.dzshzx.zeta.ui.components.miuix.TextTag
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.withInlineBlock
import com.dzshzx.zeta.ui.components.withInlineCode
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 「消息板」页所需的交互状态与回调，封装成值对象避免参数过多。 */
internal data class SwarmFeedCallbacks(
    val memberFilter: String,
    val channelFilter: String,
    val followingLatest: Boolean,
    val loadingEarlier: Boolean,
    val highlightedSeq: Int?,
    val statusHint: String?,
    val onSelectMember: (String) -> Unit,
    val onSelectChannel: (String) -> Unit,
    val onToggleFollow: () -> Unit,
    val onLoadEarlier: () -> Unit,
    val onLocateSeq: (Int) -> Unit,
)

/** 「消息板」页的列表项：筛选芯片条、可选提示条、加载更早按钮与帖子卡片列表。 */
internal fun LazyListScope.swarmFeedItems(
    board: SwarmPage,
    displayedMessages: List<SwarmMessage>,
    callbacks: SwarmFeedCallbacks,
) {
    val channels = board.visibleChannels
    item(key = "feed-filters") {
        val members = remember(board.members, board.messages) { memberFilterChoices(board) }
        SwarmFeedFilterSection(
            members = members,
            channels = channels,
            memberFilter = callbacks.memberFilter,
            channelFilter = callbacks.channelFilter,
            followingLatest = callbacks.followingLatest,
            onSelectMember = callbacks.onSelectMember,
            onSelectChannel = callbacks.onSelectChannel,
            onToggleFollow = callbacks.onToggleFollow,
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
    if (board.omitted > 0) {
        item(key = "feed-earlier") {
            SwarmLoadEarlierRow(
                omitted = board.omitted,
                loading = callbacks.loadingEarlier,
                onClick = callbacks.onLoadEarlier,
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
        return
    }
    itemsIndexed(
        displayedMessages,
        key = { index, msg -> if (msg.seq > 0) "msg:${msg.seq}" else "msg:unseq:$index" },
    ) { _, msg ->
        SwarmPostCard(
            msg = msg,
            highlighted = callbacks.highlightedSeq == msg.seq,
            onLocateSeq = callbacks.onLocateSeq,
        )
    }
}

private fun memberFilterChoices(board: SwarmPage): List<String> {
    val names = LinkedHashSet<String>()
    board.members.forEach { if (it.name.isNotBlank()) names += it.name }
    if (names.isEmpty()) {
        board.messages.forEach { if (it.agent.isNotBlank()) names += it.agent }
    }
    return names.toList()
}

@Composable
private fun SwarmFeedFilterSection(
    members: List<String>,
    channels: List<SwarmChannel>,
    memberFilter: String,
    channelFilter: String,
    followingLatest: Boolean,
    onSelectMember: (String) -> Unit,
    onSelectChannel: (String) -> Unit,
    onToggleFollow: () -> Unit,
) {
    Column(
        modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            val scroll = rememberScrollState()
            Row(
                modifier =
                    Modifier.weight(1f)
                        .overflowFade(scroll, Orientation.Horizontal)
                        .horizontalScroll(scroll),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SelectPill(
                    text = Strings.swarmFilterAll(),
                    selected = memberFilter.isEmpty(),
                    onClick = { onSelectMember("") },
                )
                members.forEach { name ->
                    SelectPill(
                        text = name,
                        selected = memberFilter.equals(name, ignoreCase = true),
                        onClick = {
                            val next =
                                if (memberFilter.equals(name, ignoreCase = true)) "" else name
                            onSelectMember(next)
                        },
                    )
                }
            }
            // 跟随最新是开关，不是又一个筛选项：用全应用唯一的开启态图标键，和筛选胶囊的选中样子分开
            FlatIconButton(
                icon = ZetaIcons.ArrowDown,
                contentDescription = Strings.swarmFollowLatest(),
                size = IconButtonSize.Medium,
                selected = followingLatest,
                tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                onClick = onToggleFollow,
            )
        }
        if (channels.isNotEmpty()) {
            SwarmChannelFilterRow(
                channels = channels,
                selectedChannel = channelFilter,
                onSelectChannel = onSelectChannel,
            )
        }
    }
}

@Composable
private fun SwarmChannelFilterRow(
    channels: List<SwarmChannel>,
    selectedChannel: String,
    onSelectChannel: (String) -> Unit,
) {
    val scroll = rememberScrollState()
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .overflowFade(scroll, Orientation.Horizontal)
                .horizontalScroll(scroll)
                .padding(horizontal = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val mainSelected = selectedChannel.equals("main", ignoreCase = true)
        SelectPill(
            text = "#main",
            selected = mainSelected,
            onClick = { onSelectChannel(if (mainSelected) "" else "main") },
        )
        channels.forEach { channel ->
            val selected = selectedChannel.equals(channel.name, ignoreCase = true)
            SelectPill(
                text = "#${channel.name}",
                selected = selected,
                onClick = { onSelectChannel(if (selected) "" else channel.name) },
            )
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
    // 左侧色条标出成员自己发的帖子，协调者的交办和频道变更不带。色条画在内容左边的留白里，带不带色条的卡片内容左缘一样
    val showAccentBar = !isBrief && msg.control == null

    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = 12.dp)
                .padding(bottom = 12.dp)
                .cardSurface(containerColor)
                .then(if (showAccentBar) Modifier.boardAccentBar(colors.primary) else Modifier)
                .padding(start = 16.dp, end = 16.dp, top = 13.dp, bottom = 14.dp),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            SwarmPostHeader(msg, isBrief)
            val fallbackControl =
                if (msg.text.isBlank()) {
                    msg.control?.let { ctrl ->
                        listOf(
                                ctrl.op.trim(),
                                ctrl.channel.trim().takeIf { it.isNotEmpty() }?.let { "#$it" },
                            )
                            .filterNotNull()
                            .filter { it.isNotEmpty() }
                            .joinToString(" ")
                    }
                } else {
                    null
                }
            if (msg.text.isNotBlank()) {
                Spacer(Modifier.height(8.dp))
                SwarmMessageBody(msg = msg, onLocateSeq = onLocateSeq)
            } else if (!fallbackControl.isNullOrBlank()) {
                Spacer(Modifier.height(8.dp))
                Text(
                    text = fallbackControl,
                    style = MiuixTheme.textStyles.body2,
                    color = colors.onSurfaceVariantSummary,
                )
            }
        }
    }
}

@Composable
private fun SwarmPostHeader(msg: SwarmMessage, isBrief: Boolean) {
    val colors = MiuixTheme.colorScheme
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

    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            // 发帖人和收件人排成一段字，排不下时从收件人往前省略：发帖人留到最后，后面的标签和右边的序号、时间不被挤掉
            val sender =
                remember(msg.agent, recipients, colors.onSurfaceVariantSummary) {
                    buildAnnotatedString {
                        append(msg.agent)
                        if (recipients.isNotEmpty()) {
                            withStyle(
                                SpanStyle(
                                    color = colors.onSurfaceVariantSummary,
                                    fontSize = 12.5.sp,
                                    fontWeight = FontWeight.Normal,
                                ),
                            ) {
                                append("  → $recipients")
                            }
                        }
                    }
                }
            Text(
                text = sender,
                style =
                    MiuixTheme.textStyles.body2.copy(
                        fontSize = 14.sp,
                        fontWeight = FontWeight.SemiBold,
                    ),
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            if (isBrief) {
                TextTag(Strings.swarmBriefTag())
            }
            if (customChannel != null) {
                TextTag("#$customChannel", Modifier.widthIn(max = 120.dp))
            }
        }
        Spacer(Modifier.width(8.dp))
        Text(
            text = seqTime,
            style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.sp),
            color = colors.onSurfaceVariantActions,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 120.dp),
        )
    }
}

@Composable
private fun SwarmMessageBody(msg: SwarmMessage, onLocateSeq: (Int) -> Unit) {
    val colors = MiuixTheme.colorScheme
    val annotated =
        remember(msg.tokens, msg.text, colors.primary, onLocateSeq) {
            buildSwarmBodyText(
                tokens = msg.tokens,
                fallbackText = msg.text,
                primary = colors.primary,
                onLocateSeq = onLocateSeq,
            )
        }
    val backdrop = rememberInlineCodeBackdrop(annotated)
    SelectionContainer {
        Text(
            text = annotated,
            style = MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, lineHeight = 21.sp),
            color = colors.onBackground,
            modifier = Modifier.fillMaxWidth().inlineCodeBackdrop(backdrop),
            onTextLayout = { backdrop?.onTextLayout(it) },
        )
    }
}

private fun buildSwarmBodyText(
    tokens: List<SwarmTextToken>,
    fallbackText: String,
    primary: Color,
    onLocateSeq: (Int) -> Unit,
): AnnotatedString {
    val mentionStyle = SpanStyle(color = primary, fontWeight = FontWeight.Medium)
    // 编号引用和行内代码同一种圆角底块，底色用主题色的淡底表示能点；按下时字变淡
    val seqStyles =
        TextLinkStyles(
            style = SpanStyle(color = primary, fontWeight = FontWeight.Medium),
            pressedStyle = SpanStyle(color = primary.copy(alpha = 0.6f)),
        )
    val seqFill = primary.copy(alpha = 0.12f)
    return buildAnnotatedString {
        if (tokens.isEmpty()) {
            append(fallbackText)
            return@buildAnnotatedString
        }
        tokens.forEach { token ->
            when (token.kind) {
                SwarmTextToken.CODE -> withInlineCode { append(token.text) }
                SwarmTextToken.MENTION -> withStyle(mentionStyle) { append(token.text) }
                SwarmTextToken.SEQ_REF ->
                    withLink(
                        LinkAnnotation.Clickable(
                            tag = "seq-${token.seq}",
                            styles = seqStyles,
                            linkInteractionListener = { onLocateSeq(token.seq) },
                        ),
                    ) {
                        withInlineBlock(SpanStyle(), fill = seqFill) { append(token.text) }
                    }
                else -> append(token.text)
            }
        }
    }
}
