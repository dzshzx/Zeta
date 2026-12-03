package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.i18n.Strings

/** 协同工作板的页签。 */
enum class SwarmTab {
    Overview,
    Feed,
}

/** 排序后的名册分组：活跃成员（工作中 → 等待 → 其余）与默认折叠的已终止成员。 */
data class SwarmRosterGroups(
    val active: List<SwarmBoardMember>,
    val terminated: List<SwarmBoardMember>,
)

/** 消息板正文的词法片段，供高亮渲染与单元测试共用。 */
sealed interface SwarmTextToken {
    data class Plain(val text: String) : SwarmTextToken

    data class InlineCode(val code: String) : SwarmTextToken

    data class Mention(val text: String) : SwarmTextToken

    data class SeqRef(val seq: Int, val label: String) : SwarmTextToken
}

private val SWARM_BODY_TOKEN_REGEX =
    Regex("""`([^`\n]+)`|(?<![A-Za-z0-9_])(@(?:#?[A-Za-z0-9_.-]+))|(?<![A-Za-z0-9_#])#(\d+)""")

internal fun isTerminatedStatus(status: String): Boolean {
    val normalized = status.trim().lowercase()
    return normalized == "killed" || normalized == "stopped"
}

private fun statusSortOrder(status: String): Int =
    when (status.trim().lowercase()) {
        "working" -> 0
        "waiting" -> 1
        "killed" -> 3
        "stopped" -> 4
        else -> 2
    }

/** 按「工作中 → 等待 → 其余」排序活跃成员，并把已终止成员拆分到折叠分组。 */
internal fun groupAndSortMembers(members: List<SwarmBoardMember>): SwarmRosterGroups {
    val active =
        members.filterNot { isTerminatedStatus(it.status) }.sortedBy { statusSortOrder(it.status) }
    val terminated =
        members.filter { isTerminatedStatus(it.status) }.sortedBy { statusSortOrder(it.status) }
    return SwarmRosterGroups(active = active, terminated = terminated)
}

/** 大标题下方的副摘要行：「1 工作中 · 2 等待 · 1 已终止 · 最新发帖 21:53」。 */
internal fun swarmSubtitle(board: SwarmPage): String {
    if (!board.loaded && board.members.isEmpty() && !board.remoteUnsupported) {
        return Strings.swarmLoading()
    }
    val parts = buildList {
        if (board.members.isNotEmpty()) {
            addAll(memberStatusParts(board.members))
        } else if (board.workingCount > 0) {
            add(Strings.swarmSummaryWorking(board.workingCount))
        }
        if (board.lastPostTime.isNotBlank()) {
            add(Strings.swarmSummaryLastPost(formatBoardTime(board.lastPostTime)))
        }
    }
    return parts.joinToString(" · ")
}

/** 一批成员各状态的人数：「1 工作中」「2 等待」「1 已终止」，为 0 的不写。页顶副摘要和计划卡片头的进度共用。 */
internal fun memberStatusParts(members: List<SwarmBoardMember>): List<String> {
    val working = members.count { it.status.equals("working", ignoreCase = true) }
    val waiting = members.count { it.status.equals("waiting", ignoreCase = true) }
    val terminated = members.count { isTerminatedStatus(it.status) }
    return buildList {
        if (working > 0) add(Strings.swarmSummaryWorking(working))
        if (waiting > 0) add(Strings.swarmSummaryWaiting(waiting))
        if (terminated > 0) add(Strings.swarmSummaryTerminated(terminated))
    }
}

/** 把 `HH:MM:SS` 或 `YYYY-MM-DD[ T]HH:MM[:SS]` 简化为适合移动端展示的短时间（保留非时间原文）。 */
internal fun formatBoardTime(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.length == 8 && trimmed[2] == ':' && trimmed[5] == ':') {
        return trimmed.substring(0, 5)
    }
    if (
        trimmed.length >= 16 &&
            trimmed[4] == '-' &&
            trimmed[7] == '-' &&
            (trimmed[10] == ' ' || trimmed[10] == 'T') &&
            trimmed[13] == ':'
    ) {
        return "${trimmed.substring(5, 10)} ${trimmed.substring(11, 16)}"
    }
    return trimmed
}

/** 成员行底部的元信息：「模型 · N 步 · M 帖 · U 未读」。 */
internal fun memberMetaLine(member: SwarmBoardMember): String = buildList {
    if (member.model.isNotBlank()) add(member.model)
    add(Strings.swarmMemberSteps(member.steps))
    add(Strings.swarmMemberPosts(member.posts))
    add(Strings.swarmMemberUnread(member.unread))
}
    .joinToString(" · ")

/** 过滤出非 `main` 且未归档的自定义频道；无自定义频道时消息板不画频道芯片。 */
internal fun visibleChannels(channels: List<SwarmChannel>): List<SwarmChannel> = channels.filter {
    it.name.isNotBlank() && !it.name.equals("main", ignoreCase = true) && !it.archived
}

/** 若用户选中了非空频道芯片，只保留该频道内或提及该频道的帖子。 */
internal fun filterMessagesByChannel(
    messages: List<SwarmMessage>,
    channelFilter: String,
): List<SwarmMessage> {
    if (channelFilter.isEmpty()) return messages
    return messages.filter { msg ->
        msg.channel.equals(channelFilter, ignoreCase = true) ||
            msg.channelMentions.any { it.equals(channelFilter, ignoreCase = true) }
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

/** 把消息正文按行内代码、`@提及` 与有效 `#序号` 切分为词法片段。 */
internal fun tokenizeSwarmBody(text: String, seqRefs: Set<Int>): List<SwarmTextToken> {
    if (text.isEmpty()) return emptyList()
    val tokens = mutableListOf<SwarmTextToken>()
    var cursor = 0
    for (match in SWARM_BODY_TOKEN_REGEX.findAll(text)) {
        val start = match.range.first
        if (start > cursor) tokens += SwarmTextToken.Plain(text.substring(cursor, start))
        tokens += classifyBodyMatch(match, seqRefs)
        cursor = match.range.last + 1
    }
    if (cursor < text.length) tokens += SwarmTextToken.Plain(text.substring(cursor))
    return tokens
}

private fun classifyBodyMatch(match: MatchResult, seqRefs: Set<Int>): SwarmTextToken {
    val code = match.groups[1]?.value
    if (code != null) return SwarmTextToken.InlineCode(code)
    val mention = match.groups[2]?.value
    if (mention != null) return SwarmTextToken.Mention(mention)
    val seqNum = match.groups[3]?.value?.toIntOrNull()
    return if (seqNum != null && seqNum in seqRefs) {
        SwarmTextToken.SeqRef(seqNum, "#$seqNum")
    } else {
        SwarmTextToken.Plain(match.value)
    }
}

/** 根据告警和成员名册解析跳转 `SubagentScreen` 所用的 `conversationId`。 */
internal fun resolveAlertConversationId(
    alert: SwarmAlertView,
    members: List<SwarmBoardMember>,
): String {
    if (alert.conversationId.isNotBlank()) return alert.conversationId
    return members
        .firstOrNull { it.name.equals(alert.member, ignoreCase = true) }
        ?.conversationId
        .orEmpty()
}

/** 首次推送尚未到达时，用 `conv.state.swarm` 的慢变字段构出初始占位看板。 */
internal fun fallbackSwarmPage(swarm: SwarmState?): SwarmPage {
    if (swarm == null) return SwarmPage()
    return SwarmPage(
        title = swarm.title,
        backend = swarm.backend,
        remoteUnsupported = swarm.remoteUnsupported,
        workingCount = swarm.activeWorkingCount,
        alertCount = swarm.alertCount,
        readError = swarm.readError,
        members =
            swarm.members.map { m ->
                SwarmBoardMember(
                    name = m.name,
                    role = m.role,
                    model = m.model,
                    status = m.status,
                    conversationId = m.conversationId,
                )
            },
    )
}

/** 后台任务页里协同工作板一行的摘要：几位成员、几个工作中。告警数另放在行尾。 */
internal fun swarmEntrySummary(swarm: SwarmState): String {
    if (swarm.remoteUnsupported) return Strings.tasksSwarmRemoteShort()
    return buildList {
            if (swarm.members.isNotEmpty()) add(Strings.tasksStripSwarmCount(swarm.members.size))
            val working = swarm.activeWorkingCount
            if (working > 0) add(Strings.tasksStripSwarmWorking(working))
        }
        .joinToString(" · ")
}
