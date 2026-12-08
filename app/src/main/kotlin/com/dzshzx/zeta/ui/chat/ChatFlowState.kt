package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.HandoffCard
import com.dzshzx.zeta.core.UserPrompt
import com.dzshzx.zeta.i18n.Strings

/**
 * 聊天页互斥弹层与全屏流转态：同一时刻至多打开一个，避免多个弹窗或滑入页重叠。 [RemoteDirPicker] 携带单调递增的 [RemoteDirPicker.openKey]
 * 驱动目录选择器重置，[EndConfirm] 在打开瞬间锁定确认文案，[LocalCwd] 保存本机目录输入框草稿。
 */
sealed interface ChatOverlay {
    data object None : ChatOverlay

    data object McpPanel : ChatOverlay

    data object LaunchOptions : ChatOverlay

    data class EndConfirm(val summary: String) : ChatOverlay

    data class RemoteDirPicker(val openKey: Int) : ChatOverlay

    data object Relogin : ChatOverlay

    data object Usage : ChatOverlay

    data object HostCpu : ChatOverlay

    data class LocalCwd(val draft: String) : ChatOverlay
}

/** 跨对话单调递增的远程目录选择器打开序号，避免换对话后复用旧序号导致选择器跳过重置。 */
class RemoteCwdKeyCounter(initial: Int = 0) {
    var current: Int = initial
        private set

    fun next(): Int = ++current
}

/**
 * 聊天页顶层流转态状态机：统一管理所有互斥弹窗/滑入页与待回应弹层收起态。 换对话时通过重建或调用 [resetForConversation]
 * 清理当前弹层与收起态，同时保留远程目录选择器序号单调递增。
 */
@Stable
class ChatFlowState(private val remoteCwdKeys: RemoteCwdKeyCounter = RemoteCwdKeyCounter()) {
    var overlay: ChatOverlay by mutableStateOf(ChatOverlay.None)
        private set

    /** 最近一次打开远程目录选择器的序号，供退场动画期间保持不变。 */
    var remoteCwdOpenKey: Int by mutableIntStateOf(remoteCwdKeys.current)
        private set

    /** 用户主动收起的待回应弹层请求号；新请求（requestId 不同）到来时自动恢复展开。 */
    var minimizedPromptRequestId: String? by mutableStateOf(null)
        private set

    fun openMcp() {
        overlay = ChatOverlay.McpPanel
    }

    fun openLaunch() {
        overlay = ChatOverlay.LaunchOptions
    }

    fun openEndConfirm(summary: String) {
        overlay = ChatOverlay.EndConfirm(summary)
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
        minimizedPromptRequestId = null
    }

    fun isPromptMinimized(prompt: UserPrompt?): Boolean =
        prompt != null && minimizedPromptRequestId == prompt.requestId

    fun minimizePrompt(prompt: UserPrompt) {
        minimizedPromptRequestId = prompt.requestId
    }

    fun expandPrompt() {
        minimizedPromptRequestId = null
    }

    fun isPromptOpen(pending: UserPrompt?): Boolean = pending != null && !isPromptMinimized(pending)

    fun visibleOverlay(usable: Boolean, hasItems: Boolean, mcpAvailable: Boolean): ChatOverlay =
        when (val current = overlay) {
            ChatOverlay.McpPanel -> if (mcpAvailable) current else ChatOverlay.None
            ChatOverlay.LaunchOptions -> if (usable) current else ChatOverlay.None
            is ChatOverlay.LocalCwd -> if (usable && !hasItems) current else ChatOverlay.None
            else -> current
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
            visibleOverlay(usable, hasItems, mcpAvailable) != ChatOverlay.None
}

/** 跨出 pageBlurSource 给外层回到底部按钮同步显示状态和底部栏高度。 */
@Stable
internal class BackToBottomOverlayState {
    var visible by mutableStateOf(false)
    var onClick: () -> Unit by mutableStateOf({})
    var bottomBarHeightPx by mutableIntStateOf(0)
}

/** 聊天页底栏的实测像素高度，供顶栏/空状态页的模型切换菜单限高，避免伸到底栏下面。 */
internal val LocalChatBottomBarHeightPx = staticCompositionLocalOf<() -> Int> { { 0 } }

/** 判断文本在去掉首尾空白后是否为纯 `/exit` 或 `/quit` 命令且不带附件。 */
internal fun isExitCommand(text: String, attachments: Int): Boolean {
    if (attachments > 0) return false
    val trimmed = text.trim()
    return trimmed == "/exit" || trimmed == "/quit"
}

/** 结束当前对话：本端空闲直接结束，正在进行或外部占用先弹确认框；进程已结束时什么都不做。 */
internal fun requestEndChat(
    conversation: Conversation,
    conversations: ConversationStore,
    flow: ChatFlowState,
) {
    if (!conversation.isProcessAlive && !conversation.blockedByExternal) return
    if (conversation.active || conversation.blockedByExternal) {
        flow.openEndConfirm(
            endConfirmSummary(conversation.blockedByExternal, conversation.handoffCard),
        )
    } else {
        conversations.endCurrent()
    }
}

/**
 * 结束一个对话的确认框说明（仅在正在进行或别处运行时弹出，顶栏和侧栏同一条规则）：正在别处运行的（[external]）优先用中枢算好的
 * [HandoffCard.endSummary]，缺省（如侧栏未打开的外部会话）用「别处」；其余为正在进行。
 */
fun endConfirmSummary(external: Boolean, handoff: HandoffCard?): String =
    if (external)
        handoff?.endSummary?.takeIf { it.isNotEmpty() }
            ?: Strings.chatEndSummaryAt(Strings.chatPlaceElsewhere())
    else Strings.chatEndSummaryActive()
