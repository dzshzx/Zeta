package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.UserPrompt

enum class StatusSheetTab {
    Todos,
    Agents,
}

/**
 * 聊天页互斥弹层与全屏流转态：同一时刻至多打开一个，避免多个弹窗或滑入页重叠。 [RemoteDirPicker] 携带单调递增的 [RemoteDirPicker.openKey]
 * 驱动目录选择器重置，[EndConfirm] 在打开瞬间锁定确认文案，[LocalCwd] 保存本机目录输入框草稿。
 */
sealed interface ChatOverlay {
    data object None : ChatOverlay

    data object McpPanel : ChatOverlay

    data object LaunchOptions : ChatOverlay

    data class EndConfirm(val confirm: ActionConfirm) : ChatOverlay

    data class RemoteDirPicker(val openKey: Int) : ChatOverlay

    data object Relogin : ChatOverlay

    data object Usage : ChatOverlay

    data object HostCpu : ChatOverlay

    data class LocalCwd(val draft: String) : ChatOverlay

    data class StatusSheet(val initialTab: StatusSheetTab) : ChatOverlay

    data object AgentDisplayViewer : ChatOverlay
}

class RemoteCwdKeyCounter(initial: Int = 0) {
    var current: Int = initial
        private set

    fun next(): Int = ++current
}

@Stable
class ChatFlowState(private val remoteCwdKeys: RemoteCwdKeyCounter = RemoteCwdKeyCounter()) {
    var overlay: ChatOverlay by mutableStateOf(ChatOverlay.None)
        private set

    var remoteCwdOpenKey: Int by mutableIntStateOf(remoteCwdKeys.current)
        private set

    var minimizedPromptRequestId: String? by mutableStateOf(null)
        private set

    fun openMcp() {
        overlay = ChatOverlay.McpPanel
    }

    fun openLaunch() {
        overlay = ChatOverlay.LaunchOptions
    }

    fun openEndConfirm(confirm: ActionConfirm) {
        overlay = ChatOverlay.EndConfirm(confirm)
    }

    fun openRemoteDirPicker(): Int {
        val nextKey = remoteCwdKeys.next()
        remoteCwdOpenKey = nextKey
        overlay = ChatOverlay.RemoteDirPicker(nextKey)
        return nextKey
    }

    fun openRelogin() {
        overlay = ChatOverlay.Relogin
    }

    fun openUsage() {
        overlay = ChatOverlay.Usage
    }

    fun openHostCpu() {
        overlay = ChatOverlay.HostCpu
    }

    fun openLocalCwd(initialCwd: String) {
        overlay = ChatOverlay.LocalCwd(initialCwd)
    }

    fun openStatusSheet(tab: StatusSheetTab) {
        overlay = ChatOverlay.StatusSheet(tab)
    }

    fun openAgentDisplayViewer() {
        overlay = ChatOverlay.AgentDisplayViewer
    }

    fun updateLocalCwdDraft(draft: String) {
        if (overlay is ChatOverlay.LocalCwd) {
            overlay = ChatOverlay.LocalCwd(draft)
        }
    }

    fun dismiss() {
        overlay = ChatOverlay.None
    }

    /** 仅当当前弹层仍为 [T] 时关闭，防止旧弹层退场回调误关已切换的新弹层。 */
    inline fun <reified T : ChatOverlay> dismissIf() {
        if (overlay is T) dismiss()
    }

    fun resetForConversation() {
        overlay = ChatOverlay.None
        expandedQuestionId = null
        minimizedPromptRequestId = null
    }

    private var expandedQuestionId by mutableStateOf<String?>(null)

    fun isPromptMinimized(prompt: UserPrompt?): Boolean =
        if (prompt?.asyncQuestion == true) expandedQuestionId != prompt.requestId
        else prompt != null && minimizedPromptRequestId == prompt.requestId

    fun minimizePrompt(prompt: UserPrompt) {
        expandedQuestionId = null
        minimizedPromptRequestId = prompt.requestId
    }

    fun expandPrompt(prompt: UserPrompt? = null) {
        expandedQuestionId = prompt?.requestId
        minimizedPromptRequestId = null
    }

    fun isPromptOpen(pending: UserPrompt?): Boolean = pending != null && !isPromptMinimized(pending)

    fun visibleOverlay(
        usable: Boolean,
        hasItems: Boolean,
        mcpAvailable: Boolean,
        paneOpen: Boolean = false,
        pending: UserPrompt? = null,
    ): ChatOverlay {
        val suppressed = paneOpen || isPromptOpen(pending)
        return when (val current = overlay) {
            ChatOverlay.McpPanel -> if (mcpAvailable) current else ChatOverlay.None
            ChatOverlay.LaunchOptions -> if (usable) current else ChatOverlay.None
            is ChatOverlay.LocalCwd -> if (usable && !hasItems) current else ChatOverlay.None
            is ChatOverlay.StatusSheet,
            ChatOverlay.AgentDisplayViewer -> if (suppressed) ChatOverlay.None else current
            else -> current
        }
    }

    fun isMcpOpen(mcpAvailable: Boolean): Boolean =
        visibleOverlay(usable = true, hasItems = false, mcpAvailable = mcpAvailable) is
            ChatOverlay.McpPanel

    fun isLaunchOpen(usable: Boolean): Boolean =
        visibleOverlay(usable = usable, hasItems = false, mcpAvailable = true) is
            ChatOverlay.LaunchOptions

    fun hasOverlayOpen(
        paneOpen: Boolean,
        pending: UserPrompt?,
        usable: Boolean,
        hasItems: Boolean,
        mcpAvailable: Boolean,
    ): Boolean =
        paneOpen ||
            isPromptOpen(pending) ||
            visibleOverlay(
                usable = usable,
                hasItems = hasItems,
                mcpAvailable = mcpAvailable,
                paneOpen = paneOpen,
                pending = pending,
            ) != ChatOverlay.None
}

@Stable
internal class BackToBottomOverlayState {
    var visible by mutableStateOf(false)
    var onClick: () -> Unit by mutableStateOf({})
    var bottomBarHeightPx by mutableIntStateOf(0)
    var transientLaneHeightPx by mutableIntStateOf(0)

    val anchorBottomBarHeightPx: Int
        get() = (bottomBarHeightPx - transientLaneHeightPx).coerceAtLeast(0)
}

internal val LocalChatBottomBarHeightPx = staticCompositionLocalOf<() -> Int> { { 0 } }
