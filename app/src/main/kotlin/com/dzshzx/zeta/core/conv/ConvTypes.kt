package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.PermissionReply
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** 一次 `claude update` / `agy update` 的结果（`system.claude_update` / `system.agy_update`）。 */
@Immutable
data class ClaudeUpdate(
    val ok: Boolean,
    val before: String?,
    val version: String?,
    val output: String,
)

/** `system.cpu` 的结果：主机整机的 CPU 忙碌百分比（读不了时为 null）和逻辑核数。 */
@Immutable data class HostCpu(val percent: Int?, val cores: Int)

/** 对话级启动选择（引擎、模型、思考强度、权限模式与追加提示）。 */
@Immutable
data class ConvChoices(
    val harness: String? = null,
    val model: String? = null,
    val effort: String? = null,
    val mode: String? = null,
    val hint: String? = null,
)

/** 一个对话此刻的只读快照。 */
@Immutable
data class ConvView(
    val state: ConvState = ConvState(),
    val items: List<ChatItem> = emptyList(),
    val connected: Boolean = false,
    val problem: String? = null,
)

/** 条目的一次变化：[full] 时 [items] 是整份，否则从 [at] 起去掉 [remove] 项、换成 [items]。 */
internal class ItemsChange(
    val full: Boolean,
    val at: Int,
    val remove: Int,
    val items: List<ChatItem>,
) {
    /** 套到 [list] 上；不是整份又越界时是 null。 */
    fun applyTo(list: List<ChatItem>): List<ChatItem>? {
        if (full) return items
        if (at < 0 || remove < 0 || at + remove > list.size) return null
        return buildList(list.size - remove + items.size) {
            addAll(list.subList(0, at))
            addAll(items)
            addAll(list.subList(at + remove, list.size))
        }
    }
}

internal fun replyJson(reply: PermissionReply): JsonObject = buildJsonObject {
    when (reply) {
        PermissionReply.Allow -> put("kind", "allow")
        PermissionReply.AllowAlways -> put("kind", "allow_always")
        is PermissionReply.Deny -> {
            put("kind", "deny")
            reply.feedback?.let { put("feedback", it) }
        }
        is PermissionReply.ApprovePlan -> {
            put("kind", "approve_plan")
            put("mode", reply.mode)
        }
        is PermissionReply.Answer -> {
            put("kind", "answer")
            putAnswers(reply.answers, reply.notes)
        }
        is PermissionReply.Clarify -> {
            put("kind", "clarify")
            putAnswers(reply.answers, reply.notes)
        }
    }
}

private fun JsonObjectBuilder.putAnswers(
    answers: Map<String, String>,
    notes: Map<String, String>,
) {
    if (answers.isNotEmpty())
        put("answers", JsonObject(answers.mapValues { JsonPrimitive(it.value) }))
    if (notes.isNotEmpty()) put("notes", JsonObject(notes.mapValues { JsonPrimitive(it.value) }))
}
