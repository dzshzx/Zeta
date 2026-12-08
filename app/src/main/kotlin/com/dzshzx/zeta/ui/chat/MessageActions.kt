package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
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
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.imageMediaType
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.core.voice.ReadAloud
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.miuix.ChatStrip
import com.dzshzx.zeta.ui.components.miuix.ChatStripAction
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DialogOptionKind
import com.dzshzx.zeta.ui.components.miuix.DialogOptionRow
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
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

/*
 * 聊天页的消息操作，交互照 Eta：
 * - 用户消息长按：复制、收藏为常用指令（见 SavedPromptsUi.kt）、编辑、删除。编辑时原文放回输入框，被编辑的消息描边，它之后的内容先藏起来，发出后替换；
 * - 每段回答下方：复制、朗读；一轮的最后一段回答还有重新生成、删除这一轮、分支。
 * 改写和删除都在原会话上剪（会话号不变），分支另开新会话，都由核心做；哪一轮能做什么、操作行挂在哪一项照核心标在用户消息上的（见 core/Rewind.kt）。
 */

/** 各轮的操作，按用户消息和操作行所在的那一项查。 */
@Immutable
class TurnIndex(list: List<Turn>) {
    val byUser: Map<String, Turn> = list.associateBy { it.user.id }
    val byLast: Map<String, Turn> =
        list.mapNotNull { turn -> turn.user.roundLast?.let { it to turn } }.toMap()
    val last: Turn? = list.lastOrNull()
}

/** 删除一轮且之后改过代码时的三选一范围。 */
enum class DeleteScope {
    ConversationAndCode,
    ConversationOnly,
    CodeOnly,
}

/** 确认弹窗的操作种类与用户勾选的代码还原策略。 */
sealed interface RewindConfirmKind {
    data class Regenerate(val restoreCode: Boolean = true) : RewindConfirmKind

    data class Delete(val scope: DeleteScope = DeleteScope.ConversationAndCode) : RewindConfirmKind
}

/** 确认后实际提交给对话核心的执行决议。 */
sealed interface RewindResolution {
    data class Regenerate(val restoreCode: Boolean) : RewindResolution

    data class DeleteConversation(val restoreCode: Boolean) : RewindResolution

    data object RestoreCodeOnly : RewindResolution
}

/**
 * 等确认的重新生成或删除。这条消息之后改过文件（[changes]，问过 Claude Code 才知道）时，和 TUI 的 /rewind 一样可以一起还原代码， 删除时也可以只还原代码。
 */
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

/** 单对话内互斥的消息操作流转态：编辑旧消息与确认删除/重新生成不可同时进行。 */
sealed interface MessageActionFlow {
    data object Idle : MessageActionFlow

    data class Editing(val turn: Turn) : MessageActionFlow

    data class Confirming(val confirm: PendingConfirm) : MessageActionFlow
}

/** 一个对话的消息操作状态：正在编辑哪条或在等哪个确认。编辑时借这个对话的输入栏草稿 [draft] 放被编辑的消息。随对话重建。 */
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

    /** 正在编辑的那一轮。 */
    val editing: Turn?
        get() = (flow as? MessageActionFlow.Editing)?.turn

    /** 正在等待确认的重新生成或删除。 */
    val confirm: PendingConfirm?
        get() = (flow as? MessageActionFlow.Confirming)?.confirm

    /** 开始编辑前输入框里的东西，取消编辑时放回去。 */
    private class Saved(
        val text: String,
        val attachments: List<Attachment>,
        val uploads: List<FileUpload>,
    )

    private var saved: Saved? = null

    /** 编辑时只显示到被编辑的那条为止：发出后它和之后的内容都会被替换（照 Eta）。 */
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
                        images.map { reattach(bridge, platform, conversation.backend, it) }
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
            is RewindResolution.Regenerate ->
                // 原样重发这一轮的提问：文字、图片、附件路径都由核心从那条消息取
                conversation.regenerate(user, resolution.restoreCode)
        }
    }

    /** 从这一轮之后分支（conv.fork 认这一轮里的任何一项）。 */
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

/**
 * 回答下方复制键后面的朗读键：点了用系统的朗读引擎念这段回答（Markdown 换成念得顺的文字，见 core/voice），
 * 正在念时换成主题色的停止键，再点停下。退到后台、锁屏后接着念，通知上也能停。
 */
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

/** 不以回答结尾的一轮（停在工具步骤或出错提示上），操作键单独占一行，和回答下方的对齐。 */
@Composable
fun TurnActionRow(
    itemId: String,
    turns: TurnIndex,
    conversation: Conversation,
    actions: MessageActions,
) {
    if (itemId !in turns.byLast) return
    val inset = LocalChatItemInsets.current.text
    Row(
        modifier =
            Modifier.padding(start = inset, top = 2.dp, bottom = 4.dp)
                .offset(x = -IconButtonSize.Small.inset),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        TurnActionButtons(itemId, turns, conversation, actions)
    }
}

/** 和回答下方的复制键一个样子：30dp 的平按钮，15dp 的次要色图标。 */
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

/** 输入卡片上方的编辑提示条（样子同排队条）：说明发出后会替换什么，× 取消编辑。 */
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
            fontWeight = FontWeight.Medium,
            color = colors.primary,
        )
        Spacer(Modifier.width(8.dp))
        Text(
            text =
                if (turn.laterTurns > 0) Strings.composerEditReplacesLater()
                else Strings.composerEditReplacesReply(),
            style = MiuixTheme.textStyles.footnote1,
            color = colors.onSurfaceVariantSummary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        ChatStripAction(MiuixSymbolIcons.Close1, Strings.composerCancelEdit(), onClick = onCancel)
    }
}

/**
 * 重新生成和删除前的确认。两样都会丢掉内容（会话记录里还在，但界面和 Claude 都不再看到），所以先问。 这条消息之后改过文件时多给还原代码的选择，和 TUI 的 /rewind
 * 一样：删除时三选一（一起还原、只删对话、只还原代码），重新生成时勾选。
 */
@Composable
fun MessageActionDialogs(actions: MessageActions) {
    val pending = actions.confirm
    // 对话框收起的动画里还要显示原来的文字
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

/** 确认框的说明：会丢掉哪些对话，这条消息之后改过文件时再说改了多少。 */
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

/** 还原代码的选择：重新生成时勾选；删除时三选一（一起还原、只删对话、只还原代码）。 */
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

/** 把消息里的一张图片还原成能再发出去的附件（编辑、重新生成时用）；取不回来返回 null。耗时，别在主线程调用。 */
private fun reattach(
    bridge: HubBridge?,
    platform: PlatformCoordinator,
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
                val reply = ImageStore.fetch(bridge, platform, backend, ref) ?: return null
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
