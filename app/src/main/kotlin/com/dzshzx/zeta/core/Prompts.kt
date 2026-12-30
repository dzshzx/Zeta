package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.i18n.CoreMsg
import com.dzshzx.zeta.i18n.coreSaid
import kotlinx.serialization.json.JsonObject

/*
 * CLI 等用户回应的请求，和终端版（TUI）里弹出的那些对话框一一对应：工具确认、计划审批、提问（can_use_tool），
 * MCP 服务器的表单或网址（elicitation）。读请求、拼应答、校验表单都在核心里（helper/prompt），这里只是核心推来的样子
 * （conv.state 的 prompts，读法见 conv/ConvState.kt）和用户的回应（经 conv.answer、conv.elicit 交回核心）。
 */

/** 一个在等用户回应的请求。 */
@Immutable
sealed interface UserPrompt {
    val requestId: String
    val asyncQuestion: Boolean
        get() = false

    /** 非空时表示来自跨工具委派子会话的代理审批（通知栏不得提供快捷同意/拒绝按钮）。 */
    val delegatedTaskId: String
        get() = ""

    /** 发起该请求的后台子代理 ID（主对话发起的为空）。 */
    val agentId: String
        get() = ""

    /** 跨工具委派子会话的工具标识（非委派请求为空）。 */
    val delegatedHarness: String
        get() = ""

    /** 跨工具委派子会话的会话 ID（非委派请求为空）。 */
    val delegatedSession: String
        get() = ""

    /** 跨工具委派子会话的轮次编号（非委派请求为 0）。 */
    val delegatedRound: Int
        get() = 0

    /** 跨工具委派子会话的标题（非委派请求为空）。 */
    val delegatedTitle: String
        get() = ""

    /** 跨工具委派子会话的访问模式（`"read-only"` 或 `"write"`，非委派请求为空）。 */
    val delegatedAccessMode: String
        get() = ""

    /** 跨工具委派子会话关联的 worktree 目录路径（非委派或无 worktree 时为空）。 */
    val delegatedWorktreePath: String
        get() = ""

    /** 跨工具委派子会话关联的 worktree 分支名（非委派或无 worktree 时为空）。 */
    val delegatedWorktreeBranch: String
        get() = ""

    /** 是否为跨工具委派子会话代理审批。 */
    val isDelegated: Boolean
        get() = delegatedTaskId.isNotEmpty()

    /** 是否为可写模式的跨工具委派审批。 */
    val isDelegatedWrite: Boolean
        get() = delegatedAccessMode == DELEGATED_ACCESS_WRITE

    companion object {
        const val DELEGATED_ACCESS_READ_ONLY = "read-only"
        const val DELEGATED_ACCESS_WRITE = "write"
    }

    /** 通知里的一句：在等什么（源语言；有 [noticeCode] 时按它出字，见 [noticeSaid]）。 */
    val notice: String

    /** [notice] 的种类码和参数（种类码即 helper/locales/zh-Hans.json 的键）；没有时为空。 */
    val noticeCode: String
    val noticeArgs: JsonObject?

    /** 要用户回答（提问、MCP 表单），不只是点允许或拒绝。胶囊据此说“需要你回答”还是“需要你确认”。 */
    val asksInput: Boolean

    /** 通知里的那一句用界面语言说出来。 */
    fun noticeSaid(): String = coreSaid(noticeCode, noticeArgs, notice)
}

@Immutable
data class QuestionOption(
    val label: String,
    val description: String,
    val preview: String? = null,
    /** 核心拆出的展示短标题、副说明与推荐标识；空时直接回退 [label]/[description]。 */
    val title: String = "",
    val detail: String = "",
    val recommended: Boolean = false,
) {
    val displayTitle: String
        get() = title.ifBlank { label }

    val displayDetail: String
        get() = detail.ifBlank { description }
}

@Immutable
data class Question(
    val question: String,
    val header: String,
    val options: List<QuestionOption>,
    val multiSelect: Boolean,
    /** 能给选中的那项写备注（和 TUI 一样，只有单选题、有选项带预览时才能写）。 */
    val takesNotes: Boolean = false,
    val answerKey: String = question,
)

/** ACP 动态多选项权限请求里的单个可选按钮（对应 `bridgeproto.PermissionOption`）。 */
@Immutable
data class PermissionOption(
    val optionId: String,
    val name: String,
    val kind: String = "",
    val description: String = "",
) {
    val isAllow: Boolean
        get() = kind == KIND_ALLOW_ONCE || kind == KIND_ALLOW_ALWAYS

    val isAlways: Boolean
        get() = kind == KIND_ALLOW_ALWAYS || kind == KIND_REJECT_ALWAYS

    val isReject: Boolean
        get() = kind == KIND_REJECT_ONCE || kind == KIND_REJECT_ALWAYS

    companion object {
        const val KIND_ALLOW_ONCE = "allow_once"
        const val KIND_ALLOW_ALWAYS = "allow_always"
        const val KIND_REJECT_ONCE = "reject_once"
        const val KIND_REJECT_ALWAYS = "reject_always"
    }
}

/** 权限确认、计划审批、动态多选项审批或提问请求。 */
@Immutable
data class PermissionRequest(
    override val requestId: String,
    val toolName: String,
    val input: JsonObject,
    val questions: List<Question> = emptyList(),
    /** “以后不再问”会做的几件事，逐条的大白话（源语言，界面用 [suggestionLinesSaid]）；空的时候不给这个选项。 */
    val suggestionLines: List<String> = emptyList(),
    /** 同样的几句的种类码和参数（suggestion_msgs），和 [suggestionLines] 一一对应。 */
    val suggestionMsgs: List<CoreMsg> = emptyList(),
    /** ACP 动态多选项权限审批的选项列表（`options`）。 */
    val options: List<PermissionOption> = emptyList(),
    /** 工具调用涉及的完整文件位置列表（`locations`）。 */
    val locations: List<ToolLocation> = emptyList(),
    /** 权限升级请求载荷（`requested_perms`）。 */
    val requestedPerms: JsonObject? = null,
    /** 说明为什么要问（decision_reason），没有时为 null。 */
    val reason: String? = null,
    /** 发起该请求的后台子代理 ID（主对话发起的为空）。 */
    override val agentId: String = "",
    /** 后台子代理发起的：确认框上它的叫法（核心给的 agent_label，找不到说明时是「后台子代理」）；主对话发起的为 null。 */
    val agentLabel: String? = null,
    /** [agentLabel] 用的是兜底叫法时它的种类码；用的是 Agent 调用的说明（原文）时为空。 */
    val agentLabelCode: String = "",
    /** 要批准的那次工具调用（tool_use_id）。 */
    val toolUseId: String? = null,
    /** 这是计划审批（ExitPlanMode）。 */
    val isPlan: Boolean = false,
    /** 核心改写完本地文件链接与交互嵌入标记后的计划正文；为空时回退读取 [input] 的 `plan`。 */
    val renderedPlan: String = "",
    /** 底层协议不支持「先和工具讨论」（如 ACP 表单转换来的问答），界面不展示讨论入口。 */
    val noClarify: Boolean = false,
    override val asyncQuestion: Boolean = false,
    /** 核心算好的这次工具调用的样子：图标、标题、手机工具名。 */
    val look: ToolLook = ToolLook(),
    override val notice: String = "",
    override val noticeCode: String = "",
    override val noticeArgs: JsonObject? = null,
    override val asksInput: Boolean = false,
    override val delegatedTaskId: String = "",
    override val delegatedHarness: String = "",
    override val delegatedSession: String = "",
    override val delegatedRound: Int = 0,
    override val delegatedTitle: String = "",
    override val delegatedAccessMode: String = "",
    override val delegatedWorktreePath: String = "",
    override val delegatedWorktreeBranch: String = "",
) : UserPrompt {
    /** “以后不再问”的几句用界面语言说出来；种类码和文字对不上条数时照文字。 */
    fun suggestionLinesSaid(): List<String> =
        if (suggestionMsgs.size != suggestionLines.size) suggestionLines
        else suggestionMsgs.zip(suggestionLines) { msg, line -> msg.said(line) }

    /** 后台子代理的叫法用界面语言说出来；主对话发起的为 null。 */
    fun agentLabelSaid(): String? = agentLabel?.let { coreSaid(agentLabelCode, null, it) }
}

/** 结构化征询（elicitation）：[url] 不为 null 时是网址模式（去网页上做），否则是表单，[fields] 是要填的各项。 */
@Immutable
data class ElicitationRequest(
    override val requestId: String,
    val server: String,
    val message: String,
    val url: String? = null,
    val fields: List<ElicitField> = emptyList(),
    val requestedSchema: JsonObject? = null,
    override val notice: String = "",
    override val noticeCode: String = "",
    override val noticeArgs: JsonObject? = null,
    override val asksInput: Boolean = true,
    override val agentId: String = "",
    override val delegatedTaskId: String = "",
    override val delegatedHarness: String = "",
    override val delegatedSession: String = "",
    override val delegatedRound: Int = 0,
    override val delegatedTitle: String = "",
    override val delegatedAccessMode: String = "",
    override val delegatedWorktreePath: String = "",
    override val delegatedWorktreeBranch: String = "",
) : UserPrompt

/** 跨对话入站消息被扣留（核心权限对等扣留），等待用户放行或丢弃。 */
@Immutable
data class PeerHoldRequest(
    override val requestId: String,
    val peerFrom: String,
    val peerSession: String? = null,
    val peerHarness: String? = null,
    val peerCause: String = "",
    val peerPreview: String = "",
    val peerTruncated: Boolean = false,
    val peerCanDeliver: Boolean = true,
    val peerCanAlways: Boolean = false,
    override val notice: String = "",
    override val noticeCode: String = "",
    override val noticeArgs: JsonObject? = null,
    override val asksInput: Boolean = false,
) : UserPrompt

/** 表单里的一项，按 MCP 的 requestedSchema（只有一层、只有基本类型）读出来。 */
@Immutable
data class ElicitField(
    val key: String,
    val title: String,
    val description: String,
    val required: Boolean,
    val kind: Kind,
    /** 单选、多选的可选值。 */
    val choices: List<Choice> = emptyList(),
    /** schema 给的默认值，已经按 [kind] 换成输入框里的写法（多选是选中的值，开关是 "true"/"false"）。 */
    val default: List<String> = emptyList(),
    val min: Double? = null,
    val max: Double? = null,
    val minLength: Int? = null,
    val maxLength: Int? = null,
    /** email、uri、date、date-time 之类，只用来换键盘和提示。 */
    val format: String? = null,
) {
    enum class Kind {
        Text,
        Integer,
        Number,
        Toggle,
        Single,
        Multi,
    }

    @Immutable data class Choice(val value: String, val label: String)
}

/** 格式化委派审批或详情里展示的目标 worktree（优先分支 + 路径）。 */
internal fun delegatedWorktreeTarget(branch: String, path: String): String {
    val cleanBranch = branch.trim()
    val cleanPath = path.trim()
    return when {
        cleanBranch.isNotEmpty() && cleanPath.isNotEmpty() -> "$cleanBranch · $cleanPath"
        cleanBranch.isNotEmpty() -> cleanBranch
        else -> cleanPath
    }
}

/** 用户对一个 can_use_tool 的回应（conv.answer 的 reply）。 */
sealed interface PermissionReply {
    /** 允许这一次。 */
    data object Allow : PermissionReply

    /** 允许，并照 CLI 的建议以后不再问（TUI 的 “Yes, and don't ask again …”）。 */
    data object AllowAlways : PermissionReply

    /** 拒绝。没写理由时和 TUI 按 Esc 一样：这一轮停下等用户；写了理由（告诉代理接下来怎么改） 就把它交给代理，它接着做。计划审批的“不批准、继续完善”也走这里，理由必填。 */
    data class Deny(val feedback: String?, val optionId: String? = null) : PermissionReply

    /** 批准计划，之后按 [mode] 跑（acceptEdits 是自动接受改动，default 是逐项确认）。 */
    data class ApprovePlan(val mode: String) : PermissionReply

    /** 回答 AskUserQuestion：问题 → 回答（多选用 ", " 连起来，自己写的照原样），问题 → 备注。 */
    data class Answer(
        val answers: Map<String, String>,
        val notes: Map<String, String> = emptyMap(),
    ) : PermissionReply

    /** 选中 ACP 动态多选项权限审批中的某一项（回传 `option_id`）。 */
    data class SelectOption(val optionId: String) : PermissionReply

    /** 先不回答，想和助手聊聊这些问题。[answers]、[notes] 是已经选了、写了的。 */
    data class Clarify(
        val answers: Map<String, String>,
        val notes: Map<String, String> = emptyMap(),
    ) : PermissionReply
}
