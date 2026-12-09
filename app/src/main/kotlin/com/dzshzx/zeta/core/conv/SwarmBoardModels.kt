package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable

/** board.jsonl 中频道变更控制消息（对应 `helper/coreapi.SwarmControl`）。 */
@Immutable
data class SwarmControl(
    val op: String = "",
    val channel: String = "",
    val topic: String = "",
    val members: List<String> = emptyList(),
)

/** 协同工作板消息正文的单个词法片段（对应 `hub/chat.SwarmTextToken`）。 */
@Immutable
data class SwarmTextToken(
    val kind: String,
    val text: String,
    val seq: Int = 0,
) {
    companion object {
        const val PLAIN = "plain"
        const val CODE = "code"
        const val MENTION = "mention"
        const val SEQ_REF = "seq_ref"
    }
}

/** 共享消息板上的一条帖子（对应 `hub/chat.SwarmBoardMessage`），附带中枢预切分的正文词法片段与短时间。 */
@Immutable
data class SwarmMessage(
    val seq: Int,
    val agent: String,
    val text: String,
    val time: String = "",
    val shortTime: String = "",
    val timestamp: Long = 0L,
    val kind: String = "",
    val requestId: String = "",
    val channel: String = "",
    val control: SwarmControl? = null,
    val mentions: List<String> = emptyList(),
    val all: Boolean = false,
    val channelMentions: List<String> = emptyList(),
    val viaChannel: List<String> = emptyList(),
    val seqRefs: List<Int> = emptyList(),
    val tokens: List<SwarmTextToken> = emptyList(),
)

/** 共享消息板的频道元信息（对应 `helper/coreapi.SwarmChannel`）。 */
@Immutable
data class SwarmChannel(
    val name: String,
    val topic: String = "",
    val createdBy: String = "",
    val archived: Boolean = false,
)

/** plan.json 中的总体目标（对应 `helper/coreapi.SwarmPlanGoal`）。 */
@Immutable data class SwarmPlanGoal(val title: String = "", val line: String = "")

/** plan.json 中的一条任务线（对应 `helper/coreapi.SwarmPlanThread`）。 */
@Immutable
data class SwarmPlanThread(
    val id: String = "",
    val title: String = "",
    val goal: String = "",
    val tasks: List<String> = emptyList(),
)

/** 协调者写入的 plan.json 概览计划（对应 `helper/coreapi.SwarmPlan`）。 */
@Immutable
data class SwarmPlan(
    val goal: SwarmPlanGoal? = null,
    val tasks: Map<String, String> = emptyMap(),
    val threads: List<SwarmPlanThread> = emptyList(),
) {
    val hasContent: Boolean
        get() =
            (goal != null && (goal.title.isNotBlank() || goal.line.isNotBlank())) ||
                threads.isNotEmpty() ||
                tasks.isNotEmpty()
}

/** 成员最后一步出错的归类结果（对应 `helper/coreapi.SwarmFailure`）。 */
@Immutable data class SwarmFailure(val kind: String = "", val text: String = "")

/** 移动端看板中的一条告警（对应 `hub/mobile.SwarmAlertView`），带中枢本地化的展示文案、归并严重度与已补齐的会话号。 */
@Immutable
data class SwarmAlertView(
    val id: String,
    val kind: String,
    val member: String,
    val conversationId: String = "",
    val detail: String = "",
    val since: Long = 0L,
    val text: String = "",
    val severity: String = "",
)

/** 移动端看板中的单个成员（对应 `hub/mobile.SwarmMemberView`），带已本地化的状态、展示状态、角色文案、已终止标记与告警严重度。 */
@Immutable
data class SwarmBoardMember(
    val name: String,
    val role: String = "",
    val roleText: String = "",
    val model: String = "",
    val modelName: String = "",
    val status: String = "",
    val statusText: String = "",
    val displayStatusText: String = "",
    val wakeMode: String = "",
    val conversationId: String = "",
    val steps: Int = 0,
    val activity: String = "",
    val activityKind: String = "",
    val posts: Int = 0,
    val lastPostSeq: Int = 0,
    val lastPostTime: String = "",
    val unread: Int = 0,
    val channels: List<String> = emptyList(),
    val failure: SwarmFailure? = null,
    val isRoleWorker: Boolean = false,
    val terminated: Boolean = false,
    val alertSeverity: String = "",
)

/** 移动端只读协同工作板快照（对应 `hub/mobile.SwarmPage`），已由中枢完成副摘要、频道过滤、名册分组排序与正文词法切分。 */
@Immutable
data class SwarmPage(
    val watched: Boolean = false,
    val loaded: Boolean = false,
    val rev: Int = 0,
    val id: String = "",
    val title: String = "",
    val subtitle: String = "",
    val backend: String = "",
    val remoteUnsupported: Boolean = false,
    val remoteNotice: String = "",
    val head: Int = 0,
    val boardEpoch: Int = 0,
    val workingCount: Int = 0,
    val alertCount: Int = 0,
    val omitted: Int = 0,
    val total: Int = 0,
    val readError: String = "",
    val readNotice: String = "",
    val stale: Boolean = false,
    val lastPostTime: String = "",
    val memberFilter: String = "",
    val filterChoices: List<String> = emptyList(),
    val plan: SwarmPlan? = null,
    val channels: List<SwarmChannel> = emptyList(),
    val visibleChannels: List<SwarmChannel> = emptyList(),
    val alerts: List<SwarmAlertView> = emptyList(),
    val members: List<SwarmBoardMember> = emptyList(),
    val activeMembers: List<SwarmBoardMember> = emptyList(),
    val terminatedMembers: List<SwarmBoardMember> = emptyList(),
    val messages: List<SwarmMessage> = emptyList(),
)

/** 协同工作板更早帖子分页或 `#序号` 定位结果（对应 `hub/mobile.SwarmEarlierReply`）。 */
@Immutable
data class SwarmEarlierReply(
    val messages: List<SwarmMessage> = emptyList(),
    val omitted: Int = 0,
    val total: Int = 0,
    val boardEpoch: Int = 0,
    val stale: Boolean = false,
    val located: Boolean = false,
    val found: Boolean = false,
    val locateSeq: Int = 0,
    val locateIndex: Int = -1,
    val board: SwarmPage = SwarmPage(),
)
