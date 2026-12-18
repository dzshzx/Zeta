package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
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
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.imageMediaType
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.voice.ReadAloud
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberRetained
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
    val count: Int = list.size
    val byUser: Map<String, Turn> = list.associateBy { it.user.id }
    val byLast: Map<String, Turn> =
        list.mapNotNull { turn -> turn.user.roundLast?.let { it to turn } }.toMap()
    val last: Turn? = list.lastOrNull()
}

/** 按末尾偏移把聊天列表中的 [turn] 对齐到 [usage] 中已结算的对应轮次。 */
internal fun usageTurnFor(
    turn: Turn,
    usage: UsageView,
    turnCount: Int,
    busy: Boolean,
    isLast: Boolean,
): UsageTurnView? {
    if (isLast && busy) return null
    val total = usage.turnCount
    val turns = usage.turns
    if (total <= 0 || turns.isEmpty()) return null
    val inFlightOffset = if (busy && (usage.earlier || total < turnCount)) 1 else 0
    val n = total - turn.laterTurns + inFlightOffset
    // 中枢按新在前倒序下发（首项为最新轮次），优先 O(1) 命中倒序与正序下标，异常时再回退线性查找。
    return turns.getOrNull(turns[0].n - n)?.takeIf { it.n == n }
        ?: turns.getOrNull(n - 1)?.takeIf { it.n == n }
        ?: turns.firstOrNull { it.n == n }
}

/** 优先展示首字延迟与输出速度，缺失计时数据时回退到该轮耗时。 */
internal fun turnStatsText(turn: UsageTurnView): String {
    val hasTtft = turn.ttft.isNotEmpty()
    val hasSpeed = turn.speed.isNotEmpty()
    return when {
        hasTtft && hasSpeed -> "${turn.ttft} · ${turn.speed}"
        hasTtft -> turn.ttft
        hasSpeed -> turn.speed
        else -> turn.duration
    }
}

@Composable
internal fun rememberTurnStats(
    itemId: String,
    turns: TurnIndex,
    conversation: Conversation,
): String? {
    val turn = turns.byLast[itemId] ?: return null
    val usage = conversation.usage
    val busy = conversation.busy || conversation.rewinding
    return remember(turn, turns.count, turns.last, usage, busy) {
        usageTurnFor(
                turn = turn,
                usage = usage,
                turnCount = turns.count,
                busy = busy,
                isLast = turn === turns.last,
            )
            ?.let(::turnStatsText)
            ?.ifEmpty { null }
    }
}

@Composable
fun TurnStatsPill(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            modifier
                .clip(CircleShape)
                .background(colors.fill8, CircleShape)
                .clickable(
                    role = Role.Button,
                    onClickLabel = Strings.composerUsageTitle(),
                    onClick = onClick,
                )
                .padding(horizontal = 8.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = text,
            style =
                MiuixTheme.textStyles.footnote2.copy(
                    fontSize = 11.sp,
                    lineHeight = 14.sp,
                    fontFeatureSettings = "tnum",
                ),
            color = colors.onSurfaceVariantSummary,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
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
        modifier = modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            modifier = Modifier.offset(x = -IconButtonSize.Small.inset),
            verticalAlignment = Alignment.CenterVertically,
            content = content,
        )
        if (trailing != null) {
            Spacer(Modifier.width(8.dp))
            Box(Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) {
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
    onOpenUsage: (() -> Unit)? = null,
) {
    if (itemId !in turns.byLast) return
    val inset = LocalChatItemInsets.current.text
    val statsText =
        if (onOpenUsage != null) rememberTurnStats(itemId, turns, conversation) else null
    ChatActionBar(
        modifier = Modifier.padding(start = inset, end = inset, top = 2.dp, bottom = 4.dp),
        trailing =
            if (statsText != null && onOpenUsage != null) {
                { TurnStatsPill(text = statsText, onClick = onOpenUsage) }
            } else null,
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
