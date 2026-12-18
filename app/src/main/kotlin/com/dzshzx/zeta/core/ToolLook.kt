package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.coreSaid
import kotlin.coroutines.resume
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.json.JsonObject

/**
 * 一次工具调用的样子，核心按工具名和参数算好、随工具步骤和工具确认下发（docs/core.md「工具调用的样子」，helper/transcript 的
 * Look）。这边照着画，不认工具名；展开后的详情不在这里，要看时用 [toolDetail] 取。
 */
@Immutable
data class ToolLook(
    /** 图标类别（terminal、file、edit……），认不出的当 wrench。 */
    val icon: String = "",
    /** 一行标题，中枢已按界面语言重填。 */
    val title: String = "",
    /** [title] 在核心文字表里的种类码和参数；标题是原文时为空。 */
    val titleCode: String = "",
    val titleArgs: JsonObject? = null,
    /** 手机工具去掉 `mcp__phone__` 后的名字；不是手机工具时为空。 */
    val phoneTool: String = "",
    /** 手机工具的参数不在参数顶层时的那份（Antigravity 经 call_mcp_tool 调的）；直接调的为 null，参数就是整份参数。 */
    val phoneArgs: JsonObject? = null,
    /** 读写文件工具操作的文件路径（Read、Write、Edit、MultiEdit 等），别的不填。 */
    val path: String = "",
    /** 属于哪类操作（read、search、run……），时间轴按它合并相邻的同类步骤；不参与合并的为空。 */
    val act: String = "",
    /** 标题旁的一行小字：命令有说明时是命令本身。 */
    val hint: String = "",
    /** 结果的一句话（命令输出的最后一行、失败的原因），核心挑好的；没什么可说的为空。 */
    val outcome: String = "",
    /** 核心是否保存着该步骤/确认的展开详情文本，点开时按 `conv.tool_detail` 懒加载。 */
    val hasDetail: Boolean = false,
    val resultInDetail: Boolean = false,
    /** 核心生成的详情内容指纹（精简推送下区分同步骤同状态的中间更新与终稿）。 */
    val detailVer: String = "",
    /** 核心指示该步骤此刻可通过 `conv.task_output` 旁路实时查看尾日志。 */
    val liveOutput: Boolean = false,
    /** 命令非零退出时的退出码（仅命令非零退出时由核心下发）。 */
    val exitCode: Int? = null,
) {
    /** 标题用界面语言说出来；核心没给标题时是「工具」。 */
    fun titleSaid(): String =
        coreSaid(titleCode, titleArgs, title).ifBlank { CoreStrings.chatToolGeneric() }

    /** 手机工具的参数：[phoneArgs]，没有时是这一步的整份参数 [input]。 */
    fun phoneInput(input: JsonObject?): JsonObject = phoneArgs ?: input ?: JsonObject(emptyMap())

    companion object {
        /** 从工具步骤或工具确认的 JSON 里读出来，没写的字段当零值。 */
        fun of(o: JsonObject): ToolLook =
            ToolLook(
                icon = o.str("icon").orEmpty(),
                title = o.str("title").orEmpty(),
                titleCode = o.str("title_code").orEmpty(),
                titleArgs = o.obj("title_args"),
                phoneTool = o.str("phone_tool").orEmpty(),
                phoneArgs = o.obj("phone_args"),
                path = o.str("path").orEmpty(),
                act = o.str("act").orEmpty(),
                hint = o.str("hint").orEmpty(),
                outcome = o.str("outcome").orEmpty(),
                hasDetail = o.bool("has_detail") == true,
                resultInDetail = o.bool("result_in_detail") == true,
                detailVer = o.str("detail_ver").orEmpty(),
                liveOutput = o.bool("live_output") == true,
                exitCode = o.int("exit_code")?.takeIf { it != 0 },
            )
    }
}

/** `tool.detail` 返回的展开详情（文本与按需延迟取回的完整 Diff）。 */
@Immutable
data class ToolDetailData(
    val text: String,
    val diff: FileDiff? = null,
    /** [text] 里排在结果前面的那段（命令、参数），没接结果或核心没分开给时为空。 */
    val head: String = "",
)

internal data class ToolDetailCacheKey(
    val langTag: String,
    val subagentId: String,
    val stepId: String,
    val promptId: String,
    val resultInDetail: Boolean = false,
    val detailVer: String = "",
)

internal class ToolDetailCache {
    private val lock = Any()
    private val entries = HashMap<ToolDetailCacheKey, ToolDetailData>()

    fun get(key: ToolDetailCacheKey): ToolDetailData? = synchronized(lock) { entries[key] }

    fun put(key: ToolDetailCacheKey, data: ToolDetailData) {
        synchronized(lock) { entries[key] = data }
    }

    fun clear() {
        synchronized(lock) { entries.clear() }
    }
}

/**
 * 工具调用展开后的详情（整份参数、命令、Write 的整个文件、计划正文与按需延迟取回的完整 Diff），经中枢的 `tool.detail` 按界面语言算， [onResult]
 * 在主线程上拿到。当绑定到已打开对话且给出 [stepId] 或 [promptId] 时仅上传会话与编号，不回传完整 [input]；离线或兼容场景回退 [name]、[input]。
 */
fun HubBridge.toolDetail(
    conversation: Conversation? = null,
    stepId: String = "",
    subagentId: String = "",
    promptId: String = "",
    name: String = "",
    input: JsonObject? = null,
    onResult: (ToolDetailData?) -> Unit,
) {
    conversations.toolDetail(conversation, stepId, subagentId, promptId, name, input, onResult)
}

/** 同上，挂起等结果。 */
suspend fun HubBridge.toolDetail(
    conversation: Conversation? = null,
    stepId: String = "",
    subagentId: String = "",
    promptId: String = "",
    name: String = "",
    input: JsonObject? = null,
): ToolDetailData? = suspendCancellableCoroutine { cont ->
    toolDetail(conversation, stepId, subagentId, promptId, name, input) {
        if (cont.isActive) cont.resume(it)
    }
}
