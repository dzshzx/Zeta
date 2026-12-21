package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable

/** board.jsonl 中频道变更控制消息（对应 `helper/coreapi.SwarmControl`）。 */
@Immutable
data class SwarmControl(
    val op: String = "",
    val channel: String = "",
    val topic: String = "",
    val members: List<String> = emptyList(),
    val prev: Map<String, List<String>?> = emptyMap(),
    val next: Map<String, List<String>?> = emptyMap(),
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

/** 协同工作板单个成员的完整元数据（对应 `hub/chat.SwarmBoardMember`）。 */
@Immutable
data class SwarmBoardMemberMeta(
    val name: String,
    val role: String = "",
    val identity: String = "",
    val kind: String = "",
    val model: String = "",
    val desiredModel: String = "",
    val appliedModel: String = "",
    val status: String = "",
    val phase: String = "",
    val desiredState: String = "",
    val workspaceMode: String = "",
    val workspace: String = "",
    val wakeMode: String = "",
    val killed: Boolean = false,
    val isRoleWorker: Boolean = false,
    val channels: List<String> = emptyList(),
    val posts: Int = 0,
    val lastPostSeq: Int = 0,
    val lastPostTime: String = "",
    val unread: Int = 0,
    val steps: Int = 0,
    val conversationId: String = "",
    val activity: String = "",
    val activityKind: String = "",
)

/** 移动端只读协同工作板快照（对应 `hub/mobile.SwarmPage`），已由中枢完成副摘要、频道过滤、成员分组与正文词法切分。 */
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
    val channels: List<SwarmChannel> = emptyList(),
    val visibleChannels: List<SwarmChannel> = emptyList(),
    val alerts: List<SwarmAlertView> = emptyList(),
    val messages: List<SwarmMessage> = emptyList(),
    /** 总览：协调者和按计划分好组的成员。 */
    val lineup: SwarmLineup = SwarmLineup(),
    /** 透传的成员完整元数据（模型、工作区、频道、发帖数等）。 */
    val members: List<SwarmBoardMemberMeta> = emptyList(),
    /** 中枢投影好的仪表盘 JSON 原文，直接灌入沙箱 WebView。 */
    val dashboardJson: String = "",
)

/** 协同工作板更早帖子分页或 `#序号` 定位结果（对应 `hub/mobile.SwarmEarlierReply`）。 */
@Immutable
data class SwarmEarlierReply(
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
