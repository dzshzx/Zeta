package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupPositionProvider
import androidx.compose.ui.window.PopupProperties
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.Attachments
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.CodeRewind
import com.dzshzx.zeta.core.ComposerDraft
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.CoreImage
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.SessionImage
import com.dzshzx.zeta.core.Turn
import com.dzshzx.zeta.core.UsageTurnView
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.imageMediaType
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.voice.ReadAloud
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ClearGlass
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.clearGlass
import com.dzshzx.zeta.ui.components.miuix.clearGlassShape
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.whileStarted
import java.util.Base64
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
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
internal fun rememberTurnStats(
    itemId: String,
    turns: TurnIndex,
    conversation: Conversation,
): String? = rememberTurnStatsData(itemId, turns, conversation)?.text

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

private val TurnStatsShape = SquircleShape(ZetaCorner.Control)
private val TurnStatsPopoverShape = clearGlassShape(18.dp)

@Composable
internal fun TurnStatsButton(
    data: TurnStatsData,
    onOpenUsage: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var open by remember { mutableStateOf(false) }
    Box(modifier = modifier) {
        TurnStatsPill(
            text = data.text,
            onClick = { open = !open },
            active = open,
        )
        if (open) {
            TurnStatsPopover(
                data = data,
                onDismissRequest = { open = false },
                onOpenUsage = {
                    open = false
                    onOpenUsage()
                },
            )
        }
    }
}

@Composable
fun TurnStatsPill(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    active: Boolean = false,
) {
    val colors = MiuixTheme.colorScheme
    val tint = colors.onSurfaceVariantSummary.copy(alpha = 0.78f)
    val fill = if (active) colors.onBackground.copy(alpha = 0.06f) else Color.Transparent
    Row(
        modifier =
            modifier
                .height(IconButtonSize.Small.box)
                .clip(TurnStatsShape)
                .background(fill, TurnStatsShape)
                .clickable(
                    role = Role.Button,
                    onClickLabel = Strings.composerUsageTitle(),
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
private fun TurnStatsPopover(
    data: TurnStatsData,
    onDismissRequest: () -> Unit,
    onOpenUsage: () -> Unit,
) {
    val density = LocalDensity.current
    val positionProvider = remember(density) { TurnStatsPositionProvider(density) }
    val colors = MiuixTheme.colorScheme
    val ink = rememberWorkInk()
    val turn = data.turn
    Popup(
        popupPositionProvider = positionProvider,
        onDismissRequest = onDismissRequest,
        properties = PopupProperties(focusable = true),
    ) {
        Column(
            modifier =
                Modifier.widthIn(min = 248.dp, max = 316.dp)
                    .clearGlass(
                        shape = TurnStatsPopoverShape,
                        fill = ClearGlass.floatPanelFill(),
                        stroke = ClearGlass.middleStroke(),
                        shadow = ClearGlass.shadow(),
                    )
                    .padding(horizontal = 16.dp, vertical = 14.dp),
        ) {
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
                    )
                }
            }
            Box(
                Modifier.fillMaxWidth()
                    .padding(top = 8.dp, bottom = 10.dp)
                    .height(0.5.dp)
                    .background(ink.border),
            )
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                val hasStructured =
                    turn != null &&
                        (turn.duration.isNotEmpty() ||
                            turn.ttft.isNotEmpty() ||
                            turn.speed.isNotEmpty() ||
                            turn.cost.isNotEmpty())
                if (hasStructured) {
                    if (turn.duration.isNotEmpty()) {
                        StatLine(Strings.tasksElapsedTook(), turn.duration)
                    }
                    if (turn.ttft.isNotEmpty()) {
                        StatLine(Strings.composerTTFT(), turn.ttft)
                    }
                    if (turn.speed.isNotEmpty()) {
                        StatLine(Strings.composerOutputSpeed(), turn.speed)
                    }
                    if (turn.cost.isNotEmpty()) {
                        StatLine(Strings.composerCost(), turn.cost)
                    }
                    if (turn.detail.isNotEmpty()) {
                        Text(
                            text = turn.detail,
                            style =
                                MiuixTheme.textStyles.footnote2.copy(
                                    fontSize = 11.5.sp,
                                    lineHeight = 16.sp,
                                    fontFeatureSettings = "tnum",
                                ),
                            color = colors.onSurfaceVariantSummary,
                            modifier = Modifier.padding(top = 2.dp),
                        )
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
            Box(
                Modifier.fillMaxWidth()
                    .padding(top = 10.dp, bottom = 8.dp)
                    .height(0.5.dp)
                    .background(ink.border),
            )
            Row(
                modifier =
                    Modifier.fillMaxWidth()
                        .clip(TurnStatsShape)
                        .clickable(role = Role.Button, onClick = onOpenUsage)
                        .padding(vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = Strings.composerTotals(),
                    style =
                        MiuixTheme.textStyles.footnote1.copy(
                            fontSize = 12.sp,
                            fontWeight = ZetaFontWeight.Label,
                        ),
                    color = colors.primary,
                    maxLines = 1,
                )
                Icon(
                    imageVector = MiuixSymbolIcons.Forward,
                    contentDescription = null,
                    modifier = Modifier.size(13.dp),
                    tint = colors.primary,
                )
            }
        }
    }
}

private class TurnStatsPositionProvider(density: Density) : PopupPositionProvider {
    private val marginPx = with(density) { 12.dp.roundToPx() }
    private val verticalGapPx = with(density) { 8.dp.roundToPx() }

    override fun calculatePosition(
        anchorBounds: IntRect,
        windowSize: IntSize,
        layoutDirection: LayoutDirection,
        popupContentSize: IntSize,
    ): IntOffset {
        val minX = marginPx
        val maxX = (windowSize.width - popupContentSize.width - marginPx).coerceAtLeast(minX)
        val preferredX =
            if (layoutDirection == LayoutDirection.Rtl) {
                anchorBounds.right - popupContentSize.width
            } else {
                anchorBounds.left
            }
        val x = preferredX.coerceIn(minX, maxX)
        val aboveY = anchorBounds.top - popupContentSize.height - verticalGapPx
        val belowY = anchorBounds.bottom + verticalGapPx
        val y =
            if (
                aboveY >= marginPx ||
                    belowY + popupContentSize.height > windowSize.height - marginPx
            ) {
                aboveY.coerceAtLeast(marginPx)
            } else {
                belowY.coerceAtMost(
                    (windowSize.height - popupContentSize.height - marginPx).coerceAtLeast(
                        marginPx,
                    ),
                )
            }
        return IntOffset(x, y)
    }
}

enum class DeleteScope {
    ConversationAndCode,
    ConversationOnly,
    CodeOnly,
}

sealed interface RewindConfirmKind {
    data class Regenerate(val restoreCode: Boolean = true) : RewindConfirmKind

    data class Delete(val scope: DeleteScope = DeleteScope.ConversationAndCode) : RewindConfirmKind
}

sealed interface RewindResolution {
    data class Regenerate(val restoreCode: Boolean) : RewindResolution

    data class DeleteConversation(val restoreCode: Boolean) : RewindResolution

    data object RestoreCodeOnly : RewindResolution
}

@Stable
class PendingConfirm(val turn: Turn, initialKind: RewindConfirmKind) {
    var kind: RewindConfirmKind by mutableStateOf(initialKind)
    var changes: CodeRewind.Changes? by mutableStateOf(null)

    val isRegenerate: Boolean
        get() = kind is RewindConfirmKind.Regenerate

    fun resolve(): RewindResolution {
        val hasChanges = changes != null
        return when (val current = kind) {
            is RewindConfirmKind.Regenerate ->
                RewindResolution.Regenerate(restoreCode = hasChanges && current.restoreCode)
            is RewindConfirmKind.Delete ->
                if (hasChanges && current.scope == DeleteScope.CodeOnly) {
                    RewindResolution.RestoreCodeOnly
                } else {
                    RewindResolution.DeleteConversation(
                        restoreCode =
                            hasChanges && current.scope == DeleteScope.ConversationAndCode,
                    )
                }
        }
    }
}

sealed interface MessageActionFlow {
    data object Idle : MessageActionFlow

    data class Editing(val turn: Turn) : MessageActionFlow

    data class Confirming(val confirm: PendingConfirm) : MessageActionFlow
}

@Stable
class MessageActions(
    private val conversations: ConversationStore,
    private val bridge: HubBridge?,
    private val platform: PlatformCoordinator,
    private val conversation: Conversation,
    private val draft: ComposerDraft,
    private val scope: CoroutineScope,
) {
    var flow: MessageActionFlow by mutableStateOf(MessageActionFlow.Idle)
        private set

    val editing: Turn?
        get() = (flow as? MessageActionFlow.Editing)?.turn

    val confirm: PendingConfirm?
        get() = (flow as? MessageActionFlow.Confirming)?.confirm

    private class Saved(
        val text: String,
        val attachments: List<Attachment>,
        val uploads: List<FileUpload>,
    )

    private var saved: Saved? = null

    fun visible(items: List<ChatItem>): List<ChatItem> {
        val target = editing?.user?.id ?: return items
        val index = items.indexOfFirst { it.id == target }
        return if (index < 0) items else items.subList(0, index + 1)
    }

    fun beginEdit(turn: Turn) {
        if (!conversation.canRewind) return
        if (flow is MessageActionFlow.Editing) cancelEdit()
        saved =
            Saved(draft.input.text.toString(), draft.attachments.toList(), draft.uploads.toList())
        flow = MessageActionFlow.Editing(turn)
        draft.input.setTextAndPlaceCursorAtEnd(turn.user.text)
        draft.attachments.clear()
        draft.uploads.clear()
        turn.user.files.forEach(draft.uploads::addPath)
        val images = turn.user.images
        if (images.isNotEmpty())
            scope.launch {
                val restored =
                    withContext(Dispatchers.IO) {
                        images.map { reattach(bridge, conversation.backend, it) }
                    }
                if (editing !== turn) return@launch
                draft.attachments.addAll(draft.putBackImages(restored.filterNotNull()))
                if (restored.any { it == null }) {
                    platform.toast(Strings.composerImagesNotRestored(), long = true)
                }
            }
    }

    fun cancelEdit() {
        val before = saved ?: return
        if (flow is MessageActionFlow.Editing) flow = MessageActionFlow.Idle
        saved = null
        draft.input.setTextAndPlaceCursorAtEnd(before.text)
        draft.attachments.clear()
        draft.attachments.addAll(before.attachments)
        draft.uploads.clear()
        draft.uploads.addAll(before.uploads)
    }

    /** 发出改好的消息。现在还不能改写（这一轮没结束之类）时返回 false，内容留给输入框。 */
    fun submitEdit(text: String, attachments: List<Attachment>, files: List<String>): Boolean {
        val turn = editing ?: return false
        if (!conversation.canRewind) {
            platform.toast(Strings.composerWaitTurnEnd())
            return false
        }
        flow = MessageActionFlow.Idle
        saved = null
        conversation.rewrite(turn.user, text, attachments, files)
        return true
    }

    fun askRegenerate(turn: Turn) = ask(PendingConfirm(turn, RewindConfirmKind.Regenerate()))

    fun askDelete(turn: Turn) = ask(PendingConfirm(turn, RewindConfirmKind.Delete()))

    private fun ask(pending: PendingConfirm) {
        if (flow is MessageActionFlow.Editing) cancelEdit()
        flow = MessageActionFlow.Confirming(pending)
        conversation.previewCodeRewind(pending.turn.user) { pending.changes = it }
    }

    fun dismissConfirm() {
        if (flow is MessageActionFlow.Confirming) flow = MessageActionFlow.Idle
    }

    fun confirmed() {
        val pending = confirm ?: return
        flow = MessageActionFlow.Idle
        val user = pending.turn.user
        when (val resolution = pending.resolve()) {
            RewindResolution.RestoreCodeOnly -> conversation.restoreCode(user)
            is RewindResolution.DeleteConversation ->
                if (resolution.restoreCode) conversation.restoreCode(user, drop = true)
                else conversation.dropFrom(user)
            is RewindResolution.Regenerate -> conversation.regenerate(user, resolution.restoreCode)
        }
    }

    fun branch(turn: Turn) = conversations.branch(turn.user.id)
}

/** 挂在 [itemId] 下面的那一轮的操作键（重新生成、删除、分支）；[itemId] 不是哪一轮的最后一项时什么都不画。 最后一轮还在进行时不出现；有别的事在进行时变灰。 */
@Composable
fun TurnActionButtons(
    itemId: String,
    turns: TurnIndex,
    conversation: Conversation,
    actions: MessageActions,
) {
    val turn = turns.byLast[itemId] ?: return
    if (turn === turns.last && (conversation.busy || conversation.rewinding)) return
    val enabled = conversation.canRewind && actions.editing == null
    if (turn.user.rewindable) {
        ActionButton(MiuixSymbolIcons.Refresh, Strings.composerRegenerate(), enabled) {
            actions.askRegenerate(turn)
        }
        ActionButton(MiuixSymbolIcons.Delete, Strings.composerDeleteTurn(), enabled) {
            actions.askDelete(turn)
        }
    }
    if (turn.user.forkable) {
        ActionButton(ZetaIcons.Branch, Strings.composerBranch(), enabled) { actions.branch(turn) }
    }
}

@Composable
fun ReadAloudButton(answer: AnswerItem) {
    val context = LocalContext.current
    val reading by ReadAloud.state.collectAsState()
    val active = reading.id == answer.id
    FlatIconButton(
        icon = if (active) ZetaIcons.Stop else MiuixSymbolIcons.VolumeUp,
        contentDescription = if (active) Strings.chatStopReadAloud() else Strings.chatReadAloud(),
        size = IconButtonSize.Small,
        selected = active,
        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
    ) {
        ReadAloud.toggle(context, answer.id, answer.text)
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
) {
    if (itemId !in turns.byLast) return
    val inset = LocalChatItemInsets.current.text
    val statsData = rememberTurnStatsData(itemId, turns, conversation)
    ChatActionBar(
        modifier = Modifier.padding(start = inset, end = inset, top = 2.dp, bottom = 4.dp),
        trailing = statsData?.let { { TurnStatsButton(data = it, onOpenUsage = onOpenUsage) } },
    ) {
        TurnActionButtons(itemId, turns, conversation, actions)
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

@Composable
fun EditStrip(turn: Turn, onCancel: () -> Unit, modifier: Modifier = Modifier) {
    val colors = MiuixTheme.colorScheme
    ChatStrip(modifier = modifier) {
        Icon(
            MiuixSymbolIcons.Edit,
            contentDescription = null,
            modifier = Modifier.size(14.dp),
            tint = colors.primary,
        )
        Spacer(Modifier.width(6.dp))
        Text(
            text = Strings.composerEditing(),
            style = MiuixTheme.textStyles.footnote1,
            fontWeight = ZetaFontWeight.Label,
            color = colors.primary,
        )
        Spacer(Modifier.width(8.dp))
        SmallNote(
            if (turn.laterTurns > 0) Strings.composerEditReplacesLater()
            else Strings.composerEditReplacesReply(),
            maxLines = 1,
            modifier = Modifier.weight(1f),
        )
        ChatStripAction(MiuixSymbolIcons.Close1, Strings.composerCancelEdit(), onClick = onCancel)
    }
}

@Composable
fun MessageActionDialogs(actions: MessageActions) {
    val pending = actions.confirm
    val last = rememberRetained(pending)
    val changes = last?.changes
    ConfirmDialog(
        show = pending != null,
        title =
            if (last?.isRegenerate != false) Strings.composerRegenerateTitle()
            else Strings.composerDeleteTurnTitle(),
        summary = last?.let(::confirmSummary),
        confirmText = confirmButtonText(last),
        destructive = last?.isRegenerate == false,
        onConfirm = actions::confirmed,
        onDismissRequest = actions::dismissConfirm,
        options = if (last == null || changes == null) null else ({ CodeRestoreChoice(last) }),
    )
}

private fun confirmButtonText(confirm: PendingConfirm?): String =
    when (val kind = confirm?.kind) {
        null,
        is RewindConfirmKind.Regenerate -> Strings.composerRegenerate()
        is RewindConfirmKind.Delete ->
            if (confirm.changes != null && kind.scope == DeleteScope.CodeOnly) {
                Strings.composerRestoreCode()
            } else {
                Strings.composerDelete()
            }
    }

private fun confirmSummary(confirm: PendingConfirm): String {
    val later = confirm.turn.laterTurns
    val turns =
        when {
            confirm.isRegenerate && later > 0 -> Strings.composerRegenerateLater(later)
            confirm.isRegenerate -> Strings.composerRegenerateOnly()
            later > 0 -> Strings.composerDeleteLater(later)
            else -> Strings.composerDeleteOnly()
        }
    val files =
        confirm.changes?.let {
            "\n" +
                Strings.composerFilesChangedSince(
                    it.files.size,
                    it.insertions.toString(),
                    it.deletions.toString(),
                )
        }
    return turns + files.orEmpty()
}

@Composable
private fun CodeRestoreChoice(confirm: PendingConfirm) {
    Column {
        when (val kind = confirm.kind) {
            is RewindConfirmKind.Regenerate ->
                DialogOptionRow(
                    title = Strings.composerRestoreCodeToo(),
                    checked = kind.restoreCode,
                    onCheckedChange = { confirm.kind = RewindConfirmKind.Regenerate(it) },
                    kind = DialogOptionKind.Checkbox,
                )
            is RewindConfirmKind.Delete ->
                listOf(
                        Strings.composerDeleteAndRestore() to DeleteScope.ConversationAndCode,
                        Strings.composerDeleteConversationOnly() to DeleteScope.ConversationOnly,
                        Strings.composerRestoreCodeOnly() to DeleteScope.CodeOnly,
                    )
                    .forEach { (title, scope) ->
                        DialogOptionRow(
                            title = title,
                            checked = kind.scope == scope,
                            onCheckedChange = { confirm.kind = RewindConfirmKind.Delete(scope) },
                        )
                    }
        }
    }
}

private fun reattach(
    bridge: HubBridge?,
    backend: String,
    ref: ImageRef,
): Attachment? = runCatching {
    val (mediaType, data) =
        when (ref) {
            is InlineImage ->
                (imageMediaType(Base64.getMimeDecoder().decode(ref.base64)) ?: "image/jpeg") to
                    ref.base64
            is SessionImage,
            is CoreImage -> {
                val reply = ImageStore.fetch(bridge, backend, ref) ?: return null
                (reply.str("media_type") ?: return null) to (reply.str("data") ?: return null)
            }
            else -> return null
        }
    Attachments.restore(
        UUID.randomUUID().toString(),
        mediaType,
        Base64.getMimeDecoder().decode(data),
        ref.original,
    )
}
    .getOrNull()
