package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.Turn
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.AnchoredCardPopup
import com.dzshzx.zeta.ui.components.miuix.AnchoredMenu
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.HorizontalDivider
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleIndication
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.markdownToPlainText
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleBackground
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
class TurnIndex(list: List<Turn>) {
    val byUser: Map<String, Turn> = list.associateBy { it.user.id }
    val byLast: Map<String, Turn> =
        list.mapNotNull { turn -> turn.user.roundLast?.let { it to turn } }.toMap()
    val last: Turn? = list.lastOrNull()
}

/** 稳定引用的 [TurnIndex] 持有者：新消息推进 `roundLast` 时仅通知实际变化的历史/当轮 `itemId` 订阅者。 */
@Stable
class TurnIndexHolder(initial: TurnIndex) {
    var value by mutableStateOf(initial)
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
): TurnStatsData? = rememberTurnStatsDataForTurn(turns.byLast[itemId], conversation)

@Composable
internal fun rememberTurnStatsData(
    itemId: String,
    turnsHolder: TurnIndexHolder,
    conversation: Conversation,
): TurnStatsData? {
    val turn by
        remember(itemId, turnsHolder) { derivedStateOf { turnsHolder.value.byLast[itemId] } }
    return rememberTurnStatsDataForTurn(turn, conversation)
}

@Composable
private fun rememberTurnStatsDataForTurn(
    turn: Turn?,
    conversation: Conversation,
): TurnStatsData? {
    val target = turn ?: return null
    val key = target.user.turnId ?: target.user.id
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
    val bgMod =
        if (active) {
            Modifier.squircleBackground(
                colors.onBackground.copy(alpha = 0.06f),
                ZetaCorner.Control.dp,
            )
        } else {
            Modifier
        }
    val stateLabel = if (active) Strings.chatCollapse() else Strings.chatExpand()
    Row(
        modifier =
            modifier
                .heightIn(min = 32.dp)
                .then(bgMod)
                .semantics { stateDescription = stateLabel }
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = rememberSquircleIndication(ZetaCorner.Control),
                    role = Role.Button,
                    onClickLabel = Strings.composerTurnStatsAction(),
                    onClick = onClick,
                )
                .padding(horizontal = ZetaSpacing.XsPlus),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Icon(
            imageVector = ZetaIcons.SpeedGauge,
            contentDescription = null,
            modifier = Modifier.size(ZetaIconSize.Sm),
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
            horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.XsPlus),
            modifier = Modifier.weight(1f, fill = false),
        ) {
            Icon(
                imageVector = ZetaIcons.SpeedGauge,
                contentDescription = null,
                modifier = Modifier.size(ZetaIconSize.Sm),
                tint = colors.onBackground,
            )
            Text(
                text = Strings.composerUsageTitle(),
                style = ZetaType.Label.copy(fontWeight = ZetaFontWeight.ItemTitle),
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (turn != null && turn.n > 0) {
            Spacer(Modifier.width(ZetaSpacing.Md))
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
        modifier = Modifier.padding(top = ZetaSpacing.Sm, bottom = ZetaSpacing.SmPlus),
    )
    Column(verticalArrangement = Arrangement.spacedBy(ZetaSpacing.XsPlus)) {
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
        modifier = Modifier.padding(top = ZetaSpacing.SmPlus, bottom = ZetaSpacing.Xs),
    )
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 36.dp)
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = rememberSquircleIndication(ZetaCorner.Control),
                    role = Role.Button,
                    onClick = onOpenUsage,
                )
                .padding(horizontal = ZetaSpacing.Xs, vertical = ZetaSpacing.XsPlus),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = Strings.composerViewAllUsage(),
            style = ZetaType.Caption.copy(fontWeight = ZetaFontWeight.Label),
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

private data class TurnActionButtonState(
    val busy: Boolean,
    val enabled: Boolean,
)

/** 挂在 [itemId] 下面的那一轮的操作键（分支）；[itemId] 不是哪一轮的最后一项时什么都不画。最后一轮还在进行时不出现；不可操作时变灰。 */
@Composable
fun TurnActionButtons(
    itemId: String,
    turns: TurnIndex,
    conversation: Conversation,
    actions: MessageActions,
) {
    val turn = turns.byLast[itemId] ?: return
    if (!turn.user.forkable) return
    val state = whileStarted {
        TurnActionButtonState(
            busy = conversation.busy,
            enabled =
                !conversation.busy &&
                    !conversation.loadingHistory &&
                    !conversation.blockedByExternal,
        )
    }
    if (turn === turns.last && state.busy) return
    ActionButton(ZetaIcons.Branch, Strings.composerBranch(), state.enabled) { actions.branch(turn) }
}

@Composable
fun TurnActionButtons(
    itemId: String,
    turnsHolder: TurnIndexHolder,
    conversation: Conversation,
    actions: MessageActions,
) {
    val turn by
        remember(itemId, turnsHolder) { derivedStateOf { turnsHolder.value.byLast[itemId] } }
    val currentTurn = turn ?: return
    if (!currentTurn.user.forkable) return
    val isLast by
        remember(itemId, turnsHolder) {
            derivedStateOf {
                turnsHolder.value.last?.user?.id == turnsHolder.value.byLast[itemId]?.user?.id
            }
        }
    val state = whileStarted {
        TurnActionButtonState(
            busy = conversation.busy,
            enabled =
                !conversation.busy &&
                    !conversation.loadingHistory &&
                    !conversation.blockedByExternal,
        )
    }
    if (isLast && state.busy) return
    ActionButton(ZetaIcons.Branch, Strings.composerBranch(), state.enabled) {
        actions.branch(currentTurn)
    }
}

@Composable
internal fun ChatActionBar(
    modifier: Modifier = Modifier,
    trailing: (@Composable () -> Unit)? = null,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier = modifier.fillMaxWidth().offset(x = -IconButtonSize.Small.inset),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        content()
        if (trailing != null) {
            Spacer(Modifier.width(ZetaSpacing.Xs))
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
        modifier =
            Modifier.padding(
                start = inset,
                end = inset,
                top = ZetaSpacing.Xxs,
                bottom = ZetaSpacing.Xs,
            ),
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
fun TurnActionRow(
    itemId: String,
    turnsHolder: TurnIndexHolder,
    conversation: Conversation,
    actions: MessageActions,
    onOpenUsage: () -> Unit,
    bottomMarginPx: () -> Int = { 0 },
) {
    val isTurnLast by
        remember(itemId, turnsHolder) { derivedStateOf { itemId in turnsHolder.value.byLast } }
    if (!isTurnLast) return
    val inset = LocalChatItemInsets.current.text
    val statsData = rememberTurnStatsData(itemId, turnsHolder, conversation)
    ChatActionBar(
        modifier =
            Modifier.padding(
                start = inset,
                end = inset,
                top = ZetaSpacing.Xxs,
                bottom = ZetaSpacing.Xs,
            ),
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
        TurnActionButtons(itemId, turnsHolder, conversation, actions)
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
    var open by remember { mutableStateOf(false) }
    Box(modifier = modifier) {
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
            entries = {
                listOf(
                    MenuEntry(
                        items =
                            listOfNotNull(
                                MenuItem(
                                    text = Strings.chatCopyPlainText(),
                                    icon = MiuixSymbolIcons.Copy,
                                    onClick = {
                                        copyText(context, "text", markdownToPlainText(text))
                                    },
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
            },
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
) =
    FlatIconButton(
        icon,
        description,
        size = IconButtonSize.Small,
        enabled = enabled,
        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        onClick = onClick,
    )
