package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmCrew
import com.dzshzx.zeta.core.conv.SwarmKind
import com.dzshzx.zeta.core.conv.SwarmLineup
import com.dzshzx.zeta.core.conv.SwarmLineupGroup
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.i18n.Strings

/** 协同工作板的页签。 */
enum class SwarmTab {
    Overview,
    Feed,
}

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

/** 首次推送尚未到达时，用对话状态里的 [swarm] 和队伍 [crew] 先画出标题和成员。 */
internal fun fallbackSwarmPage(swarm: SwarmState?, crew: SwarmCrew?): SwarmPage {
    if (swarm == null) return SwarmPage(subtitle = Strings.swarmLoading())
    val (coordinator, others) =
        crew?.members.orEmpty().partition { it.kind == SwarmKind.Coordinator }
    return SwarmPage(
        title = swarm.title,
        subtitle = if (swarm.remoteUnsupported) "" else Strings.swarmLoading(),
        backend = swarm.backend,
        remoteUnsupported = swarm.remoteUnsupported,
        readError = swarm.readError,
        lineup =
            SwarmLineup(
                coordinator = coordinator.firstOrNull(),
                groups =
                    listOfNotNull(
                        others.takeIf { it.isNotEmpty() }?.let { SwarmLineupGroup(members = it) },
                    ),
            ),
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
