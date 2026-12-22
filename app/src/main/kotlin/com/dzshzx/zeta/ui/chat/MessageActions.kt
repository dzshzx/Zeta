package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.Turn
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.core.voice.ReadAloud
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.AnchoredCardPopup
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SolidSurface
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.markdownToPlainText
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleClip
import top.yukonga.miuix.kmp.squircle.squircleSurface
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
class TurnIndex(list: List<Turn>) {
    val byUser: Map<String, Turn> = list.associateBy { it.user.id }
    val byLast: Map<String, Turn> =
        list.mapNotNull { turn -> turn.user.roundLast?.let { it to turn } }.toMap()
    val last: Turn? = list.lastOrNull()
}

@Immutable
internal data class TurnStatsData(
    val text: String,
    val turn: UsageTurnView? = null,
)

@Composable
internal fun rememberTurnStatsData(
    itemId: String,
    turns: TurnIndex,
    conversation: Conversation,
): TurnStatsData? {
    val turn = turns.byLast[itemId] ?: return null
    val key = turn.user.turnId ?: turn.user.id
    val data =
        remember(key, conversation) {
            derivedStateOf {
                val text =
                    conversation.usage.turnStats[key]?.ifEmpty { null }
                        ?: return@derivedStateOf null
                val detail = conversation.usage.turns.firstOrNull { it.turnId == key }
                TurnStatsData(text = text, turn = detail)
            }
        }
    return whileStarted { data.value }
}

@Composable
internal fun TurnStatsButton(
    data: TurnStatsData,
    onOpenUsage: () -> Unit,
    modifier: Modifier = Modifier,
    bottomMarginPx: () -> Int = { 0 },
) {
    var open by remember { mutableStateOf(false) }
    Box(modifier = modifier) {
        TurnStatsPill(
            text = data.text,
            onClick = { open = !open },
            active = open,
        )
        AnchoredCardPopup(
            show = open,
            onDismiss = { open = false },
            anchorCorner = ZetaCorner.Control,
            bottomMarginPx = bottomMarginPx,
        ) {
            TurnStatsPopoverContent(
                data = data,
                onOpenUsage = {
                    open = false
                    onOpenUsage()
                },
            )
        }
    }
}

@Composable
internal fun TurnStatsPill(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    active: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    val tint = colors.onSurfaceVariantSummary.copy(alpha = 0.78f)
    val fill = if (active) colors.onBackground.copy(alpha = 0.06f) else Color.Transparent
    val stateLabel = if (active) Strings.chatCollapse() else Strings.chatExpand()
    Row(
        modifier =
            modifier
                .heightIn(min = 32.dp)
                .squircleSurface(fill, ZetaCorner.Control)
                .semantics { stateDescription = stateLabel }
                .clickable(
                    role = Role.Button,
                    onClickLabel = Strings.composerTurnStatsAction(),
                    onClick = onClick,
                )
                .padding(horizontal = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(
            imageVector = ZetaIcons.SpeedGauge,
            contentDescription = null,
            modifier = Modifier.size(14.dp),
            tint = tint,
        )
        Text(
            text = text,
            style =
                MiuixTheme.textStyles.footnote1.copy(
                    fontSize = 12.sp,
                    lineHeight = 18.sp,
                    fontFeatureSettings = "tnum",
                ),
            color = tint,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun TurnStatsPopoverContent(
    data: TurnStatsData,
    onOpenUsage: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val turn = data.turn
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            modifier = Modifier.weight(1f, fill = false),
        ) {
            Icon(
                imageVector = ZetaIcons.SpeedGauge,
                contentDescription = null,
                modifier = Modifier.size(14.dp),
                tint = colors.onBackground,
            )
            Text(
                text = Strings.composerUsageTitle(),
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = 13.sp,
                        lineHeight = 18.sp,
                        fontWeight = ZetaFontWeight.ItemTitle,
                    ),
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (turn != null && turn.n > 0) {
            Spacer(Modifier.width(12.dp))
            Text(
                text = Strings.composerTurnNumber(turn.n.toString()),
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = 12.sp,
                        lineHeight = 18.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
    HorizontalDivider(
        modifier = Modifier.padding(top = 8.dp, bottom = 10.dp),
        thickness = SolidSurface.StrokeWidth,
    )
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        val hasStructured =
            turn != null &&
                (turn.duration.isNotEmpty() ||
                    turn.ttft.isNotEmpty() ||
                    turn.speed.isNotEmpty() ||
                    turn.thoughtTokens > 0L ||
                    turn.cost.isNotEmpty())
        if (hasStructured) {
            if (turn.duration.isNotEmpty()) {
                StatLine(Strings.composerTurnDuration(), turn.duration)
            }
            if (turn.ttft.isNotEmpty()) {
                StatLine(Strings.composerTTFT(), turn.ttft)
            }
            if (turn.speed.isNotEmpty()) {
                StatLine(Strings.composerOutputSpeed(), turn.speed)
            }
            if (turn.thoughtTokens > 0L) {
                StatLine(CoreStrings.exportThinking(), formatTokens(turn.thoughtTokens))
            }
            if (turn.cost.isNotEmpty()) {
                StatLine(Strings.composerCost(), turn.cost)
            }
        } else {
            Text(
                text = data.text,
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontSize = 12.sp,
                        lineHeight = 18.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = colors.onBackground,
            )
        }
    }
    HorizontalDivider(
        modifier = Modifier.padding(top = 10.dp, bottom = 4.dp),
        thickness = SolidSurface.StrokeWidth,
    )
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 36.dp)
                .squircleClip(ZetaCorner.Control)
                .clickable(role = Role.Button, onClick = onOpenUsage)
                .padding(horizontal = 4.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = Strings.composerViewAllUsage(),
            style =
                MiuixTheme.textStyles.footnote1.copy(
                    fontSize = 12.sp,
                    fontWeight = ZetaFontWeight.Label,
                ),
            color = colors.primary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Icon(
            imageVector = MiuixSymbolIcons.ChevronForward,
            contentDescription = null,
            modifier = Modifier.size(15.dp),
            tint = colors.primary,
        )
    }
}

@Stable
class MessageActions(
    private val conversations: ConversationStore,
) {
    fun branch(turn: Turn) = conversations.branch(turn.user.id)
}

/** 挂在 [itemId] 下面的那一轮的操作键（分支）；[itemId] 不是哪一轮的最后一项时什么都不画。最后一轮还在进行时不出现；不可操作时变灰。 */
@Composable
fun TurnActionButtons(
    itemId: String,
    turns: TurnIndex,
    conversation: Conversation,
    actions: MessageActions,
) {
    val turn = turns.byLast[itemId] ?: return
    val busy = whileStarted { conversation.busy }
    if (turn === turns.last && busy) return
    val enabled = whileStarted {
        !conversation.busy && !conversation.loadingHistory && !conversation.blockedByExternal
    }
    if (turn.user.forkable) {
        ActionButton(ZetaIcons.Branch, Strings.composerBranch(), enabled) { actions.branch(turn) }
    }
}

private val ChatActionTouchSlot = 48.dp

private val ChatActionBarStartOffset = (ChatActionTouchSlot - IconButtonSize.Small.icon) / 2

/** 消息操作栏按钮的透明 48dp 水平槽：视觉保持 30dp 按压圆与 16dp 图标，确保相邻按钮触控与无障碍框均达到 48×48dp 且互不挤压。 */
@Composable
internal fun ChatActionSlot(content: @Composable () -> Unit) {
    Box(Modifier.width(ChatActionTouchSlot), contentAlignment = Alignment.Center) { content() }
}

@Composable
fun ReadAloudButton(answer: AnswerItem) {
    val context = LocalContext.current
    val reading by
        ReadAloud.state.collectAsStateWithLifecycle(minActiveState = Lifecycle.State.STARTED)
    val active = reading.id == answer.id
    ChatActionSlot {
        FlatIconButton(
            icon = if (active) ZetaIcons.Stop else MiuixSymbolIcons.VolumeUp,
            contentDescription =
                if (active) Strings.chatStopReadAloud() else Strings.chatReadAloud(),
            size = IconButtonSize.Small,
            selected = active,
            tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        ) {
            ReadAloud.toggle(context, answer.id, answer.text)
        }
    }
}

@Composable
internal fun ChatActionBar(
    modifier: Modifier = Modifier,
    trailing: (@Composable () -> Unit)? = null,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier = modifier.fillMaxWidth().offset(x = -ChatActionBarStartOffset),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        content()
        if (trailing != null) {
            Spacer(Modifier.width(4.dp))
            Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                trailing()
            }
        }
    }
}

@Composable
fun TurnActionRow(
    itemId: String,
    turns: TurnIndex,
    conversation: Conversation,
    actions: MessageActions,
    onOpenUsage: () -> Unit,
    bottomMarginPx: () -> Int = { 0 },
) {
    if (itemId !in turns.byLast) return
    val inset = LocalChatItemInsets.current.text
    val statsData = rememberTurnStatsData(itemId, turns, conversation)
    ChatActionBar(
        modifier = Modifier.padding(start = inset, end = inset, top = 2.dp, bottom = 4.dp),
        trailing =
            statsData?.let {
                {
                    TurnStatsButton(
                        data = it,
                        onOpenUsage = onOpenUsage,
                        bottomMarginPx = bottomMarginPx,
                    )
                }
            },
    ) {
        TurnActionButtons(itemId, turns, conversation, actions)
    }
}

@Composable
internal fun MessageCopyMoreButton(
    text: String,
    onSelectText: (() -> Unit)?,
    modifier: Modifier = Modifier,
    bottomMarginPx: () -> Int = { 0 },
) {
    val context = LocalContext.current
    val lang = UiLanguage.current
    var open by remember { mutableStateOf(false) }
    val entries =
        remember(text, onSelectText, context, lang) {
            listOf(
                MenuEntry(
                    items =
                        listOfNotNull(
                            MenuItem(
                                text = Strings.chatCopyPlainText(),
                                icon = MiuixSymbolIcons.Copy,
                                onClick = { copyText(context, "text", markdownToPlainText(text)) },
                            ),
                            MenuItem(
                                text = Strings.chatCopyMarkdown(),
                                icon = MiuixSymbolIcons.Copy,
                                onClick = { copyText(context, "text", text) },
                            ),
                            onSelectText?.let { openSheet ->
                                MenuItem(
                                    text = Strings.chatSelectText(),
                                    icon = MiuixSymbolIcons.SelectAll,
                                    onClick = openSheet,
                                )
                            },
                        ),
                ),
            )
        }
    Box(modifier = modifier.width(ChatActionTouchSlot), contentAlignment = Alignment.Center) {
        FlatIconButton(
            icon = MiuixSymbolIcons.More,
            contentDescription = Strings.chatCopyOptions(),
            size = IconButtonSize.Small,
            tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        ) {
            open = true
        }
        AnchoredMenu(
            show = open,
            entries = entries,
            onDismiss = { open = false },
            bottomMarginPx = bottomMarginPx,
        )
    }
}

@Composable
private fun ActionButton(
    icon: ImageVector,
    description: String,
    enabled: Boolean,
    onClick: () -> Unit,
) = ChatActionSlot {
    FlatIconButton(
        icon,
        description,
        size = IconButtonSize.Small,
        enabled = enabled,
        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        onClick = onClick,
    )
}
