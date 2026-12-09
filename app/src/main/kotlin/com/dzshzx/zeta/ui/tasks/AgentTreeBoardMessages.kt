package com.dzshzx.zeta.ui.tasks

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
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.conv.AgentTreeFilterChoice
import com.dzshzx.zeta.core.conv.AgentTreeMessage
import com.dzshzx.zeta.core.conv.AgentTreeMessageContent
import com.dzshzx.zeta.core.conv.AgentTreePage
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.SelectPill
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.cardSurface
import com.dzshzx.zeta.ui.components.miuix.cardSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.zetaSquircleSurface
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.statusColor
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.tintFill
import com.dzshzx.zeta.ui.components.tonalFill
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 「汇报与交接」页签的状态与交互回调。 */
internal data class AgentTreeMessagesCallbacks(
    val nodeFilter: String,
    val followingLatest: Boolean,
    val expandedContents: Map<String, AgentTreeMessageContent>,
    val loadingKeys: Set<String>,
    val errorByKey: Map<String, String>,
    val onSelectNode: (String) -> Unit,
    val onToggleFollow: () -> Unit,
    val onExpandMessage: (AgentTreeMessage) -> Unit,
    val onCollapseMessage: (String) -> Unit,
)

/** 「汇报与交接」页签列表项：节点筛选芯片栏 + 跟随最新开关 + 消息卡片流。 */
internal fun LazyListScope.agentTreeMessageItems(
    board: AgentTreePage,
    callbacks: AgentTreeMessagesCallbacks,
) {
    item(key = "msg-filters") {
        AgentTreeMessageFilterBar(
            choices = board.filterChoices,
            nodeFilter = callbacks.nodeFilter,
            followingLatest = callbacks.followingLatest,
            onSelectNode = callbacks.onSelectNode,
            onToggleFollow = callbacks.onToggleFollow,
        )
    }
    if (board.messages.isEmpty()) {
        cardListGroup(key = "msg-empty") {
            item(key = "state") {
                when {
                    !board.loaded -> LoadingRow(Strings.agentTreeLoading())
                    callbacks.nodeFilter.isNotEmpty() ->
                        EmptyRow(Strings.agentTreeMessagesEmptyFiltered())
                    else -> EmptyRow(Strings.agentTreeMessagesEmpty())
                }
            }
        }
        return
    }
    val onExpandMessage = callbacks.onExpandMessage
    val onCollapseMessage = callbacks.onCollapseMessage
    items(board.messages, key = { "msg:${agentMessageKey(it)}" }) { msg ->
        val key = agentMessageKey(msg)
        AgentTreeMessageCard(
            msg = msg,
            expanded = callbacks.expandedContents[key],
            loading = key in callbacks.loadingKeys,
            error = callbacks.errorByKey[key],
            onExpand = { onExpandMessage(msg) },
            onCollapse = { onCollapseMessage(key) },
        )
    }
}

@Composable
private fun AgentTreeMessageFilterBar(
    choices: List<AgentTreeFilterChoice>,
    nodeFilter: String,
    followingLatest: Boolean,
    onSelectNode: (String) -> Unit,
    onToggleFollow: () -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(bottom = 10.dp),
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
                text = Strings.agentTreeFilterAll(),
                selected = nodeFilter.isEmpty(),
                onClick = { onSelectNode("") },
            )
            choices.forEach { (id, label) ->
                val selected = nodeFilter == id
                SelectPill(
                    text = label,
                    selected = selected,
                    onClick = { onSelectNode(if (selected) "" else id) },
                )
            }
        }
        FlatIconButton(
            icon = ZetaIcons.ArrowDown,
            contentDescription = Strings.agentTreeFollowLatest(),
            size = IconButtonSize.Medium,
            selected = followingLatest,
            tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            onClick = onToggleFollow,
        )
    }
}

private fun messageKindAccentTone(msg: AgentTreeMessage): StatusTone? {
    val fromHub = hubBoardTone(msg.kindTone)
    if (fromHub != null) {
        return fromHub.takeIf { it != StatusTone.Neutral && it != StatusTone.Disabled }
    }
    return when (msg.kind.trim().lowercase()) {
        "delegate" -> StatusTone.Running
        "report" -> StatusTone.Success
        "error" -> StatusTone.Error
        "notice" -> StatusTone.Warning
        else -> null
    }
}

@Composable
private fun AgentTreeMessageCard(
    msg: AgentTreeMessage,
    expanded: AgentTreeMessageContent?,
    loading: Boolean,
    error: String?,
    onExpand: () -> Unit,
    onCollapse: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val accentTone = messageKindAccentTone(msg)
    val accentColor = accentTone?.let { statusColor(it) }
    val bodyText = expanded?.content?.ifBlank { msg.preview } ?: msg.preview

    Box(
        modifier =
            Modifier.fillMaxWidth()
                .padding(horizontal = 12.dp)
                .padding(bottom = 12.dp)
                .cardSurface(cardSurfaceColor())
                .then(if (accentColor != null) Modifier.boardAccentBar(accentColor) else Modifier)
                .padding(start = 16.dp, end = 16.dp, top = 13.dp, bottom = 14.dp),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            AgentTreeMessageHeader(msg = msg, accentTone = accentTone)
            if (msg.title.isNotBlank()) {
                Spacer(Modifier.height(6.dp))
                Text(
                    text = msg.title,
                    style =
                        MiuixTheme.textStyles.body2.copy(
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold,
                        ),
                    color = colors.onBackground,
                )
            }
            if (bodyText.isNotBlank()) {
                Spacer(Modifier.height(8.dp))
                SelectionContainer {
                    Text(
                        text = bodyText,
                        style =
                            MiuixTheme.textStyles.body2.copy(
                                fontSize = 14.sp,
                                lineHeight = 21.sp,
                            ),
                        color = colors.onBackground,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
            if (!error.isNullOrBlank()) {
                Spacer(Modifier.height(8.dp))
                Text(
                    text = Strings.agentTreeLoadMessageFailed(error),
                    style = MiuixTheme.textStyles.footnote1,
                    color = statusTextColor(StatusTone.Error),
                )
            }
            AgentTreeMessageFooter(
                truncated = msg.truncated,
                expanded = expanded,
                loading = loading,
                onExpand = onExpand,
                onCollapse = onCollapse,
            )
        }
    }
}

@Composable
private fun AgentTreeMessageHeader(msg: AgentTreeMessage, accentTone: StatusTone?) {
    val colors = MiuixTheme.colorScheme
    val from = msg.fromLabel.ifBlank { msg.fromId }
    val to = msg.toLabel.ifBlank { msg.toId }
    val timeText = msg.shortTime.ifBlank { msg.time }

    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            MessageKindBadge(text = msg.kindText.ifBlank { msg.kind }, tone = accentTone)
            val route =
                remember(from, to, colors.onSurfaceVariantSummary) {
                    buildAnnotatedString {
                        append(from)
                        if (to.isNotBlank() && to != from) {
                            withStyle(
                                SpanStyle(
                                    color = colors.onSurfaceVariantSummary,
                                    fontSize = 12.5.sp,
                                    fontWeight = FontWeight.Normal,
                                ),
                            ) {
                                append(" → $to")
                            }
                        }
                    }
                }
            Text(
                text = route,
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
        }
        if (timeText.isNotBlank()) {
            Spacer(Modifier.width(8.dp))
            Text(
                text = timeText,
                style = MiuixTheme.textStyles.footnote1.copy(fontSize = 12.sp),
                color = colors.onSurfaceVariantActions,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = 96.dp),
            )
        }
    }
}

@Composable
private fun MessageKindBadge(text: String, tone: StatusTone?) {
    val colors = MiuixTheme.colorScheme
    val bg =
        if (tone != null) colors.tintFill(statusColor(tone), if (colors.isDark) 0.18f else 0.11f)
        else colors.tonalFill
    val fg = if (tone != null) statusTextColor(tone) else colors.onSurfaceVariantSummary
    Box(
        modifier =
            Modifier.height(20.dp)
                .zetaSquircleSurface(bg, ZetaCorner.Compact)
                .padding(horizontal = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style = MiuixTheme.textStyles.footnote2.copy(fontWeight = FontWeight.Medium),
            color = fg,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun AgentTreeMessageFooter(
    truncated: Boolean,
    expanded: AgentTreeMessageContent?,
    loading: Boolean,
    onExpand: () -> Unit,
    onCollapse: () -> Unit,
) {
    if (!truncated && expanded == null) return
    Spacer(Modifier.height(10.dp))
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (expanded != null) {
            ActionPill(text = Strings.agentTreeCollapseMessage(), onClick = onCollapse)
            if (expanded.truncated) {
                Text(
                    text = Strings.agentTreeMessageTruncatedNote(),
                    style = MiuixTheme.textStyles.footnote1,
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
        } else {
            ActionPill(
                text =
                    if (loading) Strings.agentTreeLoadingMessage()
                    else Strings.agentTreeExpandMessage(),
                loading = loading,
                onClick = onExpand,
            )
        }
    }
}
