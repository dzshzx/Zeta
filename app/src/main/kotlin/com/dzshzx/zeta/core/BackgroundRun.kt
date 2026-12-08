package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubBackgroundSendSpec

/** 对话正被一次后台运行（定时任务、通知触发）跑着的标记，见 [Conversation.unattended]。 */
interface Unattended {
    /** 这次运行不出声：完成和确认提醒都不响。 */
    val quiet: Boolean
}

/**
 * 后台运行一个对话的请求（定时任务、通知触发、数字助理共用）： 经 [ConversationStore.runInBackground] 统一完成停放、挂接无人值守标记、按需订阅实时内容、
 * 刷新保活活动状态与发起后台发送。
 */
data class BackgroundRunRequest(
    val conversation: Conversation,
    val spec: HubBackgroundSendSpec,
    val unattended: Unattended? = null,
    val watchLive: Boolean = false,
    val recordErrorNotice: Boolean = true,
)

/** 后台运行对话的事件观察者（全部在主线程回调），覆盖发送完成、轮次结束、活动状态收敛、确认请求变化与会话号变化。 */
interface BackgroundRunObserver {
    /** `openBackgroundAndSend` 完成（[error] 非空为发送失败）；已在主线程应用完快照之后调用。 */
    fun onSendDone(convId: String?, error: String?) = Unit

    /** 对话收到 `turnFinished` 事件。 */
    fun onTurnFinished(stopped: Boolean, text: String, answer: String = "") = Unit

    /** 对话活动状态收敛（`applyHubClosed`、`detachLocally`、`applyHubProjection`、`mirror` 等导致忙闲/连接/释放变化）。 */
    fun onStateChanged() = Unit

    /** 对话等待确认的请求变化。 */
    fun onPendingChanged() = Unit

    /** 对话会话号变化（新拿到会话号或 `/clear` 换会话）。 */
    fun onSessionChanged(from: String, to: String) = Unit
}

/** 一次后台对话运行的观察句柄；调用 [close] 解除观察（幂等，可在回调内同步调用）。 */
fun interface BackgroundRunHandle {
    fun close()
}
