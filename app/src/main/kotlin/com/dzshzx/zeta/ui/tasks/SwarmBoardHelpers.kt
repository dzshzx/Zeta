package com.dzshzx.zeta.ui.tasks

import com.dzshzx.zeta.core.conv.SwarmAlertView
import com.dzshzx.zeta.core.conv.SwarmBoardMember
import com.dzshzx.zeta.core.conv.SwarmChannel
import com.dzshzx.zeta.core.conv.SwarmMessage
import com.dzshzx.zeta.core.conv.SwarmPage
import com.dzshzx.zeta.core.conv.SwarmState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone

/** 协同工作板的页签。 */
enum class SwarmTab {
    Overview,
    Feed,
}

/** 成员状态：工作板给的状态词去掉两头空白、不分大小写认；排列顺序就是名册里的先后。 */
internal enum class MemberStatus {
    Working,
    Waiting,
    Other,
    Killed,
    Stopped;

    val terminated: Boolean
        get() = this == Killed || this == Stopped

    /** 没有告警时名字前圆点的语义：工作中进行中，等待中性，其余停用。 */
    val dotTone: StatusTone
        get() =
            when (this) {
                Working -> StatusTone.Running
                Waiting -> StatusTone.Neutral
                else -> StatusTone.Disabled
            }

    /** 没有告警时状态词的语义：工作中进行中，其余中性（停用灰的字读不清）。 */
    val textTone: StatusTone
        get() = if (this == Working) StatusTone.Running else StatusTone.Neutral
}

internal fun memberStatus(status: String): MemberStatus =
    when (status.trim().lowercase()) {
        "working" -> MemberStatus.Working
        "waiting" -> MemberStatus.Waiting
        "killed" -> MemberStatus.Killed
        "stopped" -> MemberStatus.Stopped
        else -> MemberStatus.Other
    }

/** 名册里的一个成员：解析好的状态，和身上告警的语义（[memberAlertTone]，没有是 null）。 */
internal data class RosterMember(
    val member: SwarmBoardMember,
    val status: MemberStatus,
    val alert: StatusTone?,
)

/** 名册分组：活跃成员（工作中 → 等待 → 其余）与默认折叠的已终止成员。 */
internal data class SwarmRosterGroups(
    val active: List<RosterMember>,
    val terminated: List<RosterMember>,
)

/** 消息板正文的词法片段，供高亮渲染与单元测试共用。 */
sealed interface SwarmTextToken {
    data class Plain(val text: String) : SwarmTextToken

    data class InlineCode(val code: String) : SwarmTextToken

    data class Mention(val text: String) : SwarmTextToken

    data class SeqRef(val seq: Int, val label: String) : SwarmTextToken
}

/** 行内代码、`@提及`（名字里可以有点和连字符，但不以它们收尾：句末的「.」「-」不算进名字）、`#序号`。 */
private val SWARM_BODY_TOKEN_REGEX =
    Regex(
        """`([^`\n]+)`|(?<![A-Za-z0-9_])(@#?[A-Za-z0-9_](?:[A-Za-z0-9_.-]*[A-Za-z0-9_])?)|(?<![A-Za-z0-9_#])#(\d+)""",
    )

/** 每个成员的状态和告警语义，顺序和 [members] 一样。 */
internal fun rosterMembers(
    members: List<SwarmBoardMember>,
    alerts: List<SwarmAlertView>,
): List<RosterMember> {
    val kinds = alertKindsByMember(alerts)
    return members.map {
        RosterMember(
            it,
            memberStatus(it.status),
            memberAlertTone(it, kinds[it.name.lowercase()].orEmpty()),
        )
    }
}

/** 按「工作中 → 等待 → 其余」排序活跃成员，并把已终止成员拆分到折叠分组；同一状态的保持原来的先后。 */
internal fun swarmRoster(
    members: List<SwarmBoardMember>,
    alerts: List<SwarmAlertView>,
): SwarmRosterGroups {
    val (terminated, active) =
        rosterMembers(members, alerts).sortedBy { it.status }.partition { it.status.terminated }
    return SwarmRosterGroups(active = active, terminated = terminated)
}

/**
 * 大标题下方的副摘要行：「1 工作中 · 1 等待 · 1 出错 · 1 已终止 · 最新消息
 * 21:53」。成员按名册里显示的状态词归类（[memberAlertTone]：有告警的算出错或额度用完， 不再按原始状态算进工作中、等待），页顶和名册说的是同一件事。
 */
internal fun swarmSubtitle(board: SwarmPage): String {
    if (!board.loaded && board.members.isEmpty() && !board.remoteUnsupported) {
        return Strings.swarmLoading()
    }
    val counts = swarmCounts(board)
    val parts = buildList {
        if (counts.working > 0) add(Strings.swarmSummaryWorking(counts.working))
        if (counts.waiting > 0) add(Strings.swarmSummaryWaiting(counts.waiting))
        if (counts.errored > 0) add(Strings.swarmSummaryErrored(counts.errored))
        if (counts.outOfQuota > 0) add(Strings.swarmSummaryOutOfQuota(counts.outOfQuota))
        if (counts.terminated > 0) add(Strings.swarmSummaryTerminated(counts.terminated))
        if (board.lastPostTime.isNotBlank()) {
            add(Strings.swarmSummaryLastPost(formatBoardTime(board.lastPostTime)))
        }
    }
    return parts.joinToString(" · ")
}

private data class SwarmCounts(
    val working: Int,
    val waiting: Int,
    val errored: Int,
    val outOfQuota: Int,
    val terminated: Int,
)

/** 副摘要里各种状态的成员数，和名册同一条分法：已终止的只算已终止（身上的旧告警不算）；还在的成员里有告警的只算进出错或额度用完。还没有成员名单时工作中用工作板给的数。 */
private fun swarmCounts(board: SwarmPage): SwarmCounts {
    val (ended, live) =
        rosterMembers(board.members, board.alerts).partition { it.status.terminated }
    val plain = live.filter { it.alert == null }.map { it.status }
    return SwarmCounts(
        working =
            if (board.members.isEmpty()) board.workingCount
            else plain.count { it == MemberStatus.Working },
        waiting = plain.count { it == MemberStatus.Waiting },
        errored = live.count { it.alert == StatusTone.Error },
        outOfQuota = live.count { it.alert == StatusTone.Warning },
        terminated = ended.size,
    )
}

/** 每个成员身上的告警类型（成员名不分大小写）。 */
private fun alertKindsByMember(alerts: List<SwarmAlertView>): Map<String, Set<String>> =
    alerts.groupBy({ it.member.lowercase() }, { it.kind }).mapValues { (_, kinds) -> kinds.toSet() }

/** 告警类型的语义：出错类是出错，额度类是警告；别的类型（卡住）不算成员告警，是 null。顶部告警横幅、成员行和副摘要共用。 */
internal fun alertKindTone(kind: String): StatusTone? =
    when (kind) {
        "error" -> StatusTone.Error
        "quota" -> StatusTone.Warning
        else -> null
    }

/** 成员告警的语义：身上的告警和最后一步出错里最重的一种（出错重于额度），没有告警是 null。归不了类的最后一步出错算出错。 */
private fun memberAlertTone(member: SwarmBoardMember, kinds: Set<String>): StatusTone? {
    val tones =
        kinds.mapNotNull(::alertKindTone) +
            listOfNotNull(member.failure?.let { alertKindTone(it.kind) ?: StatusTone.Error })
    return if (StatusTone.Error in tones) StatusTone.Error else tones.firstOrNull()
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

/** 成员行底部的元信息：「模型 · N 步 · M 条消息 · U 未读」。 */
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

/** 后台任务页里协同工作板一行的摘要：几位成员、几个工作中；看全部对话时前面是它属于哪个对话（[conversation]，只看一个对话时为 null）。 告警数另放在行尾。 */
internal fun swarmEntrySummary(swarm: SwarmState, conversation: String?): String = buildList {
    conversation?.takeIf { it.isNotBlank() }?.let(::add)
    if (swarm.remoteUnsupported) {
        add(Strings.tasksSwarmRemoteShort())
    } else {
        if (swarm.members.isNotEmpty()) add(Strings.tasksStripSwarmCount(swarm.members.size))
        val working = swarm.activeWorkingCount
        if (working > 0) add(Strings.tasksStripSwarmWorking(working))
    }
}
    .joinToString(" · ")
