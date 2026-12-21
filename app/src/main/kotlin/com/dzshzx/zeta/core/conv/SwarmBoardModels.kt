package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable
import kotlinx.serialization.json.JsonObject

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

/** 包装仪表盘原始 JSON 对象：按快照序号与引用身份判等，避免 Compose 重组或状态比较深度遍历整棵 JsonObject 树。 */
@Immutable
class SwarmRawDashboard(val rev: Int, val json: JsonObject) {
    override fun equals(other: Any?): Boolean =
        this === other || (other is SwarmRawDashboard && rev == other.rev && json === other.json)

    override fun hashCode(): Int = 31 * rev + System.identityHashCode(json)
}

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
    /** 测试或显式构造传入的仪表盘 JSON 原文。 */
    val dashboardJson: String = "",
    /** 中枢投影好的仪表盘原始 JSON 对象，仅在切到 WebView 仪表盘时按需序列化。 */
    val rawDashboard: SwarmRawDashboard? = null,
) {
    val hasDashboard: Boolean
        get() = rawDashboard != null || dashboardJson.isNotBlank()

    private val cachedDashboardJson: String by
        lazy(LazyThreadSafetyMode.PUBLICATION) {
            dashboardJson.ifBlank { rawDashboard?.json?.toString().orEmpty() }
        }

    fun resolveDashboardJson(): String = cachedDashboardJson
}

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
