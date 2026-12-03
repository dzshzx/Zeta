package com.dzshzx.zeta.ui.tasks

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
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
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.NoticeBlock
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.inlineCodeBackdrop
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.rememberInlineCodeBackdrop
import com.dzshzx.zeta.ui.components.withInlineCode
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleBackground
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
    val channels = visibleChannels(board.channels)
    item(key = "feed-filters") {
        SwarmFeedFilterSection(
            members = memberFilterChoices(board),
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
            NoticeBlock(
                text = callbacks.statusHint,
                tone = StatusTone.Neutral,
                modifier = Modifier.padding(horizontal = 12.dp).padding(bottom = 12.dp),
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
        item(key = "feed-empty") {
            val filtered =
                callbacks.memberFilter.isNotEmpty() || callbacks.channelFilter.isNotEmpty()
            val text =
                when {
                    !board.loaded -> Strings.swarmLoading()
                    filtered -> Strings.swarmFeedEmptyFiltered()
                    else -> Strings.swarmFeedEmpty()
                }
            FooterHint(summary = text, modifier = Modifier.padding(top = 12.dp))
        }
        return
    }
    items(displayedMessages, key = { "msg:${it.seq}" }) { msg ->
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
            Row(
                modifier = Modifier.weight(1f).horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                FilterPill(
                    label = Strings.swarmFilterAll(),
                    selected = memberFilter.isEmpty(),
                    onClick = { onSelectMember("") },
                )
                members.forEach { name ->
                    FilterPill(
                        label = name,
                        selected = memberFilter.equals(name, ignoreCase = true),
                        onClick = {
                            val next =
                                if (memberFilter.equals(name, ignoreCase = true)) "" else name
                            onSelectMember(next)
                        },
                    )
                }
            }
            FollowLatestPill(active = followingLatest, onClick = onToggleFollow)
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
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        channels.forEach { channel ->
            val selected = selectedChannel.equals(channel.name, ignoreCase = true)
            FilterPill(
                label = "#${channel.name}",
                selected = selected,
                onClick = { onSelectChannel(if (selected) "" else channel.name) },
            )
        }
    }
}

@Composable
private fun FilterPill(label: String, selected: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    SwarmPill(
        label = label,
        emphasized = selected,
        background = if (selected) colors.primary else colors.surfaceContainer,
        textColor = if (selected) colors.onPrimary else colors.onBackground,
        onClick = onClick,
    )
}

@Composable
private fun FollowLatestPill(active: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    SwarmPill(
        label = if (active) "${Strings.swarmFollowLatest()} ✓" else Strings.swarmFollowLatest(),
        emphasized = active,
        background = if (active) colors.primary.copy(alpha = 0.14f) else colors.surfaceContainer,
        textColor = if (active) colors.primary else colors.onSurfaceVariantSummary,
        onClick = onClick,
    )
}

@Composable
private fun SwarmPill(
    label: String,
    emphasized: Boolean,
    background: Color,
    textColor: Color,
    onClick: () -> Unit,
) {
    Box(
        modifier =
            Modifier.clip(RoundedCornerShape(50))
                .squircleBackground(background, 16.dp)
                .clickable(onClick = onClick)
                .padding(horizontal = 14.dp, vertical = 7.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            style =
                MiuixTheme.textStyles.footnote1.copy(
                    fontSize = 13.sp,
                    fontWeight = if (emphasized) FontWeight.Medium else FontWeight.Normal,
                ),
            color = textColor,
            maxLines = 1,
        )
    }
}

@Composable
private fun SwarmLoadEarlierRow(omitted: Int, loading: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier =
                Modifier.clip(RoundedCornerShape(50))
                    .squircleBackground(colors.surfaceContainer, 18.dp)
                    .then(if (!loading) Modifier.clickable(onClick = onClick) else Modifier)
                    .padding(horizontal = 18.dp, vertical = 8.dp),
        ) {
            Text(
                text =
                    if (loading) Strings.swarmLoadingEarlier()
                    else Strings.swarmLoadEarlier(omitted),
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Medium,
                    ),
                color = if (loading) colors.disabledOnSecondaryVariant else colors.primary,
            )
        }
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
    val showAccentBar = !isBrief && msg.control == null
    val barColor = colors.primary

    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = 12.dp)
                .padding(bottom = 12.dp)
                .cardSurface(containerColor)
                .then(
                    if (showAccentBar) {
                        Modifier.drawBehind {
                            val strokeW = 3.dp.toPx()
                            val inset = 12.dp.toPx()
                            drawRoundRect(
                                color = barColor,
                                topLeft = Offset(10.dp.toPx(), inset),
                                size = Size(strokeW, (size.height - inset * 2).coerceAtLeast(0f)),
                                cornerRadius = CornerRadius(strokeW, strokeW),
                            )
                        }
                    } else {
                        Modifier
                    },
                )
                .padding(
                    start = if (showAccentBar) 22.dp else 16.dp,
                    end = 16.dp,
                    top = 13.dp,
                    bottom = 14.dp,
                ),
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
    val colors = MiuixTheme.colorScheme
    val recipients = formatRecipients(msg)
    val customChannel =
        msg.channel.takeIf { it.isNotBlank() && !it.equals("main", ignoreCase = true) }
    val seqTime = buildString {
        append('#')
        append(msg.seq)
        val t = formatBoardTime(msg.time)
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
            Text(
                text = msg.agent,
                style =
                    MiuixTheme.textStyles.body2.copy(
                        fontSize = 14.sp,
                        fontWeight = FontWeight.SemiBold,
                    ),
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (recipients.isNotEmpty()) {
                Text(
                    text = "→ $recipients",
                    style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.5.sp),
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
            }
            if (isBrief) {
                PostMetaTag(Strings.swarmBriefTag())
            }
            if (customChannel != null) {
                PostMetaTag("#$customChannel")
            }
        }
        Spacer(Modifier.width(8.dp))
        Text(
            text = seqTime,
            style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.sp),
            color = colors.onSurfaceVariantActions,
            maxLines = 1,
        )
    }
}

@Composable
private fun PostMetaTag(label: String) {
    val colors = MiuixTheme.colorScheme
    Box(
        modifier =
            Modifier.clip(RoundedCornerShape(6.dp))
                .squircleBackground(colors.fill8, 6.dp)
                .padding(horizontal = 6.dp, vertical = 2.dp),
    ) {
        Text(
            text = label,
            style = MiuixTheme.textStyles.footnote1.copy(fontSize = 11.sp),
            color = colors.onSurfaceVariantSummary,
            maxLines = 1,
        )
    }
}

@Composable
private fun SwarmMessageBody(msg: SwarmMessage, onLocateSeq: (Int) -> Unit) {
    val colors = MiuixTheme.colorScheme
    val annotated =
        remember(msg.text, msg.seqRefs, colors.primary, onLocateSeq) {
            buildSwarmBodyText(
                text = msg.text,
                seqRefs = msg.seqRefs.toSet(),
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
    text: String,
    seqRefs: Set<Int>,
    primary: Color,
    onLocateSeq: (Int) -> Unit,
): AnnotatedString {
    val tokens = tokenizeSwarmBody(text, seqRefs)
    val mentionStyle = SpanStyle(color = primary, fontWeight = FontWeight.Medium)
    val seqStyles =
        TextLinkStyles(
            style =
                SpanStyle(
                    color = primary,
                    background = primary.copy(alpha = 0.12f),
                    fontWeight = FontWeight.Medium,
                ),
            pressedStyle =
                SpanStyle(
                    color = primary,
                    background = primary.copy(alpha = 0.24f),
                    fontWeight = FontWeight.SemiBold,
                ),
        )
    return buildAnnotatedString {
        tokens.forEach { token ->
            when (token) {
                is SwarmTextToken.Plain -> append(token.text)
                is SwarmTextToken.InlineCode -> withInlineCode { append(token.code) }
                is SwarmTextToken.Mention -> withStyle(mentionStyle) { append(token.text) }
                is SwarmTextToken.SeqRef ->
                    withLink(
                        LinkAnnotation.Clickable(
                            tag = "seq-${token.seq}",
                            styles = seqStyles,
                            linkInteractionListener = { onLocateSeq(token.seq) },
                        ),
                    ) {
                        append(" ${token.label} ")
                    }
            }
        }
    }
}
