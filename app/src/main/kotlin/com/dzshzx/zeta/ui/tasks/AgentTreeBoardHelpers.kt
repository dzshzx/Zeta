package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.conv.AgentTreeMessage
import com.dzshzx.zeta.ui.components.StatusTone

enum class AgentTreeTab {
    Overview,
    Messages,
}

internal fun hubBoardTone(raw: String): StatusTone? =
    when (raw) {
        "error" -> StatusTone.Error
        "warning" -> StatusTone.Warning
        "running" -> StatusTone.Running
        "success" -> StatusTone.Success
        "disabled" -> StatusTone.Disabled
        "neutral" -> StatusTone.Neutral
        else -> null
    }

internal fun agentNodeDotTone(status: String): StatusTone =
    when (status.trim().lowercase()) {
        "running" -> StatusTone.Running
        "completed" -> StatusTone.Success
        "failed" -> StatusTone.Error
        "waiting" -> StatusTone.Neutral
        else -> StatusTone.Disabled
    }

internal fun agentNodeTextTone(status: String): StatusTone =
    when (status.trim().lowercase()) {
        "running" -> StatusTone.Running
        "completed" -> StatusTone.Success
        "failed" -> StatusTone.Error
        else -> StatusTone.Neutral
    }

internal fun agentMessageKey(msg: AgentTreeMessage): String = "${msg.nodeId}:${msg.id}"
