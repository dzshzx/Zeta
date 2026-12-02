package com.dzshzx.zeta.core

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.i18n.CoreStrings
import com.dzshzx.zeta.i18n.coreSaid
import kotlin.coroutines.resume
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.put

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
            )
    }
}

/** 写进工具步骤的 JSON，只写有的字段（同 Go 一侧省掉零值）。 */
internal fun JsonObjectBuilder.putLook(look: ToolLook) {
    if (look.icon.isNotEmpty()) put("icon", look.icon)
    if (look.title.isNotEmpty()) put("title", look.title)
    if (look.titleCode.isNotEmpty()) put("title_code", look.titleCode)
    look.titleArgs?.let { put("title_args", it) }
    if (look.phoneTool.isNotEmpty()) put("phone_tool", look.phoneTool)
    look.phoneArgs?.let { put("phone_args", it) }
    if (look.path.isNotEmpty()) put("path", look.path)
}

/**
 * 工具调用展开后的详情（整份参数、命令、Write 的整个文件……），经中枢的 `tool.detail` 按界面语言算，[onResult] 在主线程上拿到。 [name]、[input]
 * 是步骤的 `name`、`input` 或工具确认的 `tool_name`、`input`，原样交回。取不到（没接上中枢、出错）时是 null； 没接上中枢时当场答。
 */
fun ConversationHub.toolDetail(name: String, input: JsonObject?, onResult: (String?) -> Unit) {
    val bridge = conversationBridge ?: return onResult(null)
    bridge.toolDetail(name, input, onResult)
}

/** 同上，挂起等结果。 */
suspend fun ConversationHub.toolDetail(name: String, input: JsonObject?): String? =
    suspendCancellableCoroutine { cont ->
        toolDetail(name, input) { if (cont.isActive) cont.resume(it) }
    }
