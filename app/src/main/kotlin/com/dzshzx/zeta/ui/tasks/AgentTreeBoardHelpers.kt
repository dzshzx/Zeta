package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.conv.AgentTreeMessage
import com.dzshzx.zeta.ui.components.StatusTone

/** 多代理执行树看板的页签。 */
enum class AgentTreeTab {
    Overview,
    Messages,
}

/** 将中枢下发的入口状态色码（`warning` | `running` | `neutral`）映射为界面语义色。 */
internal fun hubEntryTone(raw: String): StatusTone? =
    when (raw) {
        "warning" -> StatusTone.Warning
        "running" -> StatusTone.Running
        "neutral" -> StatusTone.Neutral
        else -> null
    }

/** 将中枢下发的通用节点/消息语义色码映射为界面语义色。 */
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

/** 节点状态的圆点语义色（无告警时）：运行中蓝、已完成绿、出错红、等待中中性、已停止/已终止停用。 */
internal fun agentNodeDotTone(status: String): StatusTone =
    when (status.trim().lowercase()) {
        "running" -> StatusTone.Running
        "completed" -> StatusTone.Success
        "failed" -> StatusTone.Error
        "waiting" -> StatusTone.Neutral
        else -> StatusTone.Disabled
    }

/** 节点状态词的文字语义色（无告警时）：运行中蓝、已完成绿、出错红，其余中性（避免停用灰字读不清）。 */
internal fun agentNodeTextTone(status: String): StatusTone =
    when (status.trim().lowercase()) {
        "running" -> StatusTone.Running
        "completed" -> StatusTone.Success
        "failed" -> StatusTone.Error
        else -> StatusTone.Neutral
    }

/** 汇报消息唯一键：结合落盘节点与消息 ID，避免跨节点重名冲突。 */
internal fun agentMessageKey(msg: AgentTreeMessage): String = "${msg.nodeId}:${msg.id}"
