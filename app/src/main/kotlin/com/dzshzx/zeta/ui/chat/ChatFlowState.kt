package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.dzshzx.zeta.core.ActionConfirm
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.UserPrompt

enum class StatusSheetTab {
    Todos,
    Agents,
}

/**
 * 聊天页互斥弹层与全屏流转态：同一时刻至多打开一个，避免多个弹窗或滑入页重叠。 [RemoteDirPicker] 携带单调递增的 [RemoteDirPicker.openKey]
 * 驱动目录选择器重置，[EndConfirm] 在打开瞬间锁定确认文案。
 */
sealed interface ChatOverlay {
    data object None : ChatOverlay

    data object LaunchOptions : ChatOverlay

    data class EndConfirm(val confirm: ActionConfirm) : ChatOverlay

    data class RemoteDirPicker(val openKey: Int) : ChatOverlay

    data object Relogin : ChatOverlay

    data object Usage : ChatOverlay

    data class StatusSheet(val initialTab: StatusSheetTab) : ChatOverlay

    data class Compaction(val notice: NoticeItem) : ChatOverlay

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

    fun openStatusSheet(tab: StatusSheetTab) {
        overlay = ChatOverlay.StatusSheet(tab)
    }

    fun openCompaction(notice: NoticeItem) {
        if (notice.isCompaction && !notice.error) {
            overlay = ChatOverlay.Compaction(notice)
        }
    }

    fun openAgentDisplayViewer() {
        overlay = ChatOverlay.AgentDisplayViewer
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

    /**
     * 判断当前聊天页是否允许挂载 [PromptSheet]：必须存在待确认请求，且侧栏、上层页面栈、全屏预览与页内查找栏均未打开， 避免借根 Scaffold
     * 投射的审批弹层穿透覆盖它们（P1-06）。
     */
    fun canShowPromptSheet(
        pending: UserPrompt?,
        paneOpen: Boolean = false,
        pagesOpen: Boolean = false,
        hasFullScreenPreview: Boolean = false,
        findBarOpen: Boolean = false,
    ): Boolean = pending != null && !paneOpen && !pagesOpen && !hasFullScreenPreview && !findBarOpen

    fun isPromptSheetVisible(
        pending: UserPrompt?,
        paneOpen: Boolean = false,
        pagesOpen: Boolean = false,
        hasFullScreenPreview: Boolean = false,
        findBarOpen: Boolean = false,
    ): Boolean =
        canShowPromptSheet(
            pending = pending,
            paneOpen = paneOpen,
            pagesOpen = pagesOpen,
            hasFullScreenPreview = hasFullScreenPreview,
            findBarOpen = findBarOpen,
        ) && !isPromptMinimized(pending)

    fun visibleOverlay(
        usable: Boolean,
        hasItems: Boolean,
        paneOpen: Boolean = false,
        pending: UserPrompt? = null,
        pagesOpen: Boolean = false,
        hasFullScreenPreview: Boolean = false,
        findBarOpen: Boolean = false,
    ): ChatOverlay {
        val promptVisible =
            isPromptSheetVisible(
                pending = pending,
                paneOpen = paneOpen,
                pagesOpen = pagesOpen,
                hasFullScreenPreview = hasFullScreenPreview,
                findBarOpen = findBarOpen,
            )
        val suppressed = paneOpen || promptVisible
        return when (val current = overlay) {
            ChatOverlay.LaunchOptions -> if (usable) current else ChatOverlay.None
            is ChatOverlay.StatusSheet,
            is ChatOverlay.Compaction,
            ChatOverlay.AgentDisplayViewer ->
                if (suppressed || hasFullScreenPreview || findBarOpen) ChatOverlay.None else current
            else -> current
        }
    }
}

@Stable
internal class BackToBottomOverlayState {
    var visible by mutableStateOf(false)
    var onClick: () -> Unit by mutableStateOf({})
    var bottomBarHeightPx by mutableIntStateOf(0)
    var anchorBottomBarHeightPx by mutableIntStateOf(0)
    var streaming by mutableStateOf(false)
    var unreadCount by mutableIntStateOf(0)
    var hasPendingApproval by mutableStateOf(false)
}

internal val LocalChatBottomBarHeightPx = staticCompositionLocalOf<() -> Int> { { 0 } }
