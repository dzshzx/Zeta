package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.UserItem

/** 外接 / 蓝牙键盘聊天快捷键动作。 */
enum class ChatShortcutAction {
    Send,
    OpenSessionSearch,
    NewChat,
    OpenFind,
    Escape,
    PrevUserTurn,
    NextUserTurn,
}

/** `Escape` 按优先级依次关闭的活动目标。 */
enum class EscapeAction {
    DismissFullScreenEditor,
    DismissOverlay,
    CloseFind,
    ClosePane,
    StopStreaming,
    None,
}

/** 纯键盘事件映射：仅在 `KeyDown` 触发，不依赖物理键盘即可单元测试。 */
internal fun resolveChatShortcut(
    key: Key,
    type: KeyEventType,
    isCtrlPressed: Boolean,
    isMetaPressed: Boolean,
    isAltPressed: Boolean,
    isShiftPressed: Boolean,
): ChatShortcutAction? {
    if (type != KeyEventType.KeyDown) return null
    val primaryMod = (isCtrlPressed || isMetaPressed) && !isAltPressed
    val altOnly = isAltPressed && !isCtrlPressed && !isMetaPressed
    val plain = !isCtrlPressed && !isMetaPressed && !isAltPressed
    return when {
        primaryMod && !isShiftPressed && (key == Key.Enter || key == Key.NumPadEnter) ->
            ChatShortcutAction.Send
        primaryMod && !isShiftPressed && key == Key.K -> ChatShortcutAction.OpenSessionSearch
        primaryMod && !isShiftPressed && key == Key.N -> ChatShortcutAction.NewChat
        primaryMod && !isShiftPressed && key == Key.F -> ChatShortcutAction.OpenFind
        altOnly && !isShiftPressed && key == Key.DirectionUp -> ChatShortcutAction.PrevUserTurn
        altOnly && !isShiftPressed && key == Key.DirectionDown -> ChatShortcutAction.NextUserTurn
        plain && !isShiftPressed && key == Key.Escape -> ChatShortcutAction.Escape
        else -> null
    }
}

/** `Escape` 优先级：全屏编辑器 → 活动弹层 → 页内查找栏 → 会话侧栏 → 停止当前流式回复。 */
internal fun resolveEscapeAction(
    fullScreenEditorOpen: Boolean = false,
    hasOverlay: Boolean = false,
    findOpen: Boolean = false,
    paneOpen: Boolean = false,
    streaming: Boolean = false,
): EscapeAction =
    when {
        fullScreenEditorOpen -> EscapeAction.DismissFullScreenEditor
        hasOverlay -> EscapeAction.DismissOverlay
        findOpen -> EscapeAction.CloseFind
        paneOpen -> EscapeAction.ClosePane
        streaming -> EscapeAction.StopStreaming
        else -> EscapeAction.None
    }

/** 计算 `Alt+Up`（[delta] < 0）或 `Alt+Down`（[delta] > 0）跳转的上一轮 / 下一轮用户消息在 LazyColumn 中的下标。 */
internal fun resolveAdjacentUserTurnIndex(
    items: List<ChatItem>,
    firstVisibleItemIndex: Int,
    leading: Int,
    delta: Int,
    resolveItemIndex: ((String) -> Int)? = null,
): Int? {
    if (delta == 0 || items.isEmpty()) return null
    val userIndices = items.mapIndexedNotNull { idx, item ->
        if (item is UserItem) {
            val resolved = resolveItemIndex?.invoke(item.id)
            when {
                resolved == null -> idx + leading
                resolved >= 0 -> resolved
                else -> null
            }
        } else {
            null
        }
    }
    if (userIndices.isEmpty()) return null
    return if (delta < 0) {
        userIndices.lastOrNull { it < firstVisibleItemIndex }
    } else {
        userIndices.firstOrNull { it > firstVisibleItemIndex }
    }
}

internal data class ChatShortcutHandlers(
    val onSend: () -> Boolean = { false },
    val onOpenSessionSearch: () -> Boolean = { false },
    val onNewChat: () -> Boolean = { false },
    val onOpenFind: () -> Boolean = { false },
    val onEscape: () -> Boolean = { false },
    val onPrevUserTurn: () -> Boolean = { false },
    val onNextUserTurn: () -> Boolean = { false },
)

/** 在祖先节点捕获硬件键盘快捷键（预览阶段，早于 `BasicTextField` 默认回车插入换行）。 */
internal fun Modifier.chatKeyboardShortcuts(handlers: ChatShortcutHandlers): Modifier =
    onPreviewKeyEvent { event ->
        if (event.nativeKeyEvent.repeatCount != 0) return@onPreviewKeyEvent false
        val action =
            resolveChatShortcut(
                key = event.key,
                type = event.type,
                isCtrlPressed = event.isCtrlPressed,
                isMetaPressed = event.isMetaPressed,
                isAltPressed = event.isAltPressed,
                isShiftPressed = event.isShiftPressed,
            ) ?: return@onPreviewKeyEvent false
        when (action) {
            ChatShortcutAction.Send -> handlers.onSend()
            ChatShortcutAction.OpenSessionSearch -> handlers.onOpenSessionSearch()
            ChatShortcutAction.NewChat -> handlers.onNewChat()
            ChatShortcutAction.OpenFind -> handlers.onOpenFind()
            ChatShortcutAction.Escape -> handlers.onEscape()
            ChatShortcutAction.PrevUserTurn -> handlers.onPrevUserTurn()
            ChatShortcutAction.NextUserTurn -> handlers.onNextUserTurn()
        }
    }

/** 聊天主体快捷键门控：有上层页面、侧栏、聊天弹层或全屏编辑器遮挡时不得穿透触发底层发送/查找/跳轮。 */
internal fun canDispatchChatShortcut(
    pagesOpen: Boolean,
    paneOpen: Boolean,
    hasOverlay: Boolean,
    fullScreenEditorOpen: Boolean,
): Boolean = !pagesOpen && !paneOpen && !hasOverlay && !fullScreenEditorOpen

/** 窗口级快捷键协调器：由 `MainActivity` 挂载在根节点，聊天输入栏与列表按生命周期注册动作。 */
@Stable
internal class ChatShortcutHost {
    var sendAction: (() -> Boolean)? = null
    var openFindAction: (() -> Boolean)? = null
    var escapeChatAction: (() -> Boolean)? = null
    var jumpUserTurnAction: ((delta: Int) -> Boolean)? = null
    var isChatBlockedByOverlay: (() -> Boolean)? = null
}

internal val LocalChatShortcutHost = staticCompositionLocalOf<ChatShortcutHost?> { null }

/** `Ctrl/Meta+K` 唤醒会话侧栏后自动展开并聚焦侧栏搜索框的一次性信号。 */
internal object SessionSearchFocus {
    var request by mutableIntStateOf(0)
        private set

    fun trigger() {
        request++
    }

    fun consume(seen: Int) {
        if (request == seen) request = 0
    }
}
