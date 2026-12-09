package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.conv.MemberStatus
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.core.conv.memberStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone

/** 协同工作板的页签。 */
enum class SwarmTab {
    Overview,
    Feed,
}

/** 没有告警时名字前圆点的语义：工作中进行中，等待中性，其余停用。 */
internal val MemberStatus.dotTone: StatusTone
    get() =
        when (this) {
            MemberStatus.Working -> StatusTone.Running
            MemberStatus.Waiting -> StatusTone.Neutral
            else -> StatusTone.Disabled
        }

/** 没有告警时状态词的语义：工作中进行中，其余中性（停用灰的字读不清）。 */
internal val MemberStatus.textTone: StatusTone
    get() = if (this == MemberStatus.Working) StatusTone.Running else StatusTone.Neutral

/** 将中枢归并好的告警严重度（`"error"` / `"warning"` / `""`）映射到界面语义色。 */
internal fun alertSeverityTone(severity: String): StatusTone? =
    when (severity) {
        "error" -> StatusTone.Error
        "warning" -> StatusTone.Warning
        else -> null
    }

/** 成员行底部的元信息：「模型 · N 步 · M 条消息 · U 未读」。 */
internal fun memberMetaLine(member: SwarmBoardMember): String = buildList {
    val model = member.modelName.ifBlank { member.model }
    if (model.isNotBlank()) add(model)
    add(Strings.swarmMemberSteps(member.steps))
    add(Strings.swarmMemberPosts(member.posts))
    add(Strings.swarmMemberUnread(member.unread))
}
    .joinToString(" · ")

/** 若当前选中的自定义频道已被归档或看板无自定义频道，自动重置为空避免卡在空列表。 */
internal fun reconcileChannelFilter(
    channelFilter: String,
    visibleChannels: List<SwarmChannel>,
): String {
    val target = channelFilter.trim()
    if (target.isEmpty() || visibleChannels.isEmpty()) return ""
    if (target.equals("main", ignoreCase = true)) return target
    return if (visibleChannels.any { it.name.trim().equals(target, ignoreCase = true) }) {
        target
    } else {
        ""
    }
}

/** 若用户选中了非空频道芯片，只保留该频道内或提及该频道的帖子；空白频道归入 `"main"`，与中枢一致。 */
internal fun filterMessagesByChannel(
    messages: List<SwarmMessage>,
    channelFilter: String,
): List<SwarmMessage> {
    val target = channelFilter.trim()
    if (target.isEmpty()) return messages
    return messages.filter { msg ->
        val ch = msg.channel.trim().ifEmpty { "main" }
        ch.equals(target, ignoreCase = true) ||
            msg.channelMentions.any { it.trim().equals(target, ignoreCase = true) }
    }
}

/** 拼出帖子头部的收件人提示（`@alpha`、`@all`、`@#channel`）。 */
internal fun formatRecipients(msg: SwarmMessage): String {
    val targets = LinkedHashSet<String>()
    if (msg.all) targets += "@all"
    msg.mentions.forEach { if (it.isNotBlank()) targets += "@$it" }
    msg.channelMentions.forEach { if (it.isNotBlank()) targets += "@#$it" }
    return targets.joinToString(" ")
}

/** 首次推送尚未到达时，用 `conv.state.swarm` 的慢变字段构出初始占位看板。 */
internal fun fallbackSwarmPage(swarm: SwarmState?): SwarmPage {
    if (swarm == null) return SwarmPage(subtitle = Strings.swarmLoading())
    val members =
        swarm.members.map { m ->
            SwarmBoardMember(
                name = m.name,
                role = m.role,
                model = m.model,
                modelName = m.modelName,
                status = m.status,
                terminated = memberStatus(m.status).terminated,
                conversationId = m.conversationId,
            )
        }
    val (terminated, active) = members.partition { it.terminated }
    val subtitle = if (!swarm.remoteUnsupported && members.isEmpty()) Strings.swarmLoading() else ""
    return SwarmPage(
        title = swarm.title,
        subtitle = subtitle,
        backend = swarm.backend,
        remoteUnsupported = swarm.remoteUnsupported,
        workingCount = swarm.workingCount,
        alertCount = swarm.alertCount,
        readError = swarm.readError,
        members = members,
        activeMembers = active,
        terminatedMembers = terminated,
    )
}

/** 后台任务页里协同工作板一行的摘要：几位成员、几个工作中；看全部对话时前面是它属于哪个对话（[conversation]，只看一个对话时为 null）。告警数另放在行尾。 */
internal fun swarmEntrySummary(
    swarm: SwarmState,
    conversation: String?,
    processAlive: Boolean = true,
): String = buildList {
    conversation?.takeIf { it.isNotBlank() }?.let(::add)
    if (swarm.remoteUnsupported) {
        add(Strings.tasksSwarmRemoteShort())
    } else if (swarm.members.isEmpty() && swarm.readError.isNotBlank()) {
        add(swarm.readError.trim())
    } else {
        if (swarm.members.isNotEmpty()) add(Strings.tasksStripSwarmCount(swarm.members.size))
        val working = if (processAlive) swarm.workingCount else 0
        if (working > 0) add(Strings.tasksStripSwarmWorking(working))
    }
}
    .joinToString(" · ")
