package com.dzshzx.zeta.core.diag

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull

/** 各处往运行日志里记事件的入口，热点文件里只加一行调用。消息怎么写在这里定；挑字段、截取的部分是纯函数。 */
object DiagEvents {
    /** 手机工具调用的结果（PhoneTools.handle）：失败的记下来。 */
    fun phoneTool(name: String, result: JsonObject) {
        val error = toolError(result) ?: return
        DiagLog.warn(DiagTopic.Phone, "手机工具 $name 失败：$error")
    }

    /** 工具结果是失败（isError）时取出第一段文字，截短；成功返回 null。 */
    fun toolError(result: JsonObject): String? {
        if ((result["isError"] as? JsonPrimitive)?.booleanOrNull != true) return null
        val text =
            (result["content"] as? JsonArray)
                ?.firstNotNullOfOrNull { block ->
                    (block as? JsonObject)
                        ?.takeIf { (it["type"] as? JsonPrimitive)?.contentOrNull == "text" }
                        ?.get("text")
                        ?.let { (it as? JsonPrimitive)?.contentOrNull }
                }
                .orEmpty()
        val first = text.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() }.orEmpty()
        return first.take(300).ifEmpty { "（没有说明）" }
    }

    /** 标准错误输出的最后几行（最多 600 字）。 */
    fun tail(stderr: String, lines: Int = 6): String =
        stderr
            .trim()
            .lines()
            .filter { it.isNotBlank() }
            .takeLast(lines)
            .joinToString("\n")
            .takeLast(600)
}
