package com.dzshzx.zeta.core.conv

import androidx.compose.runtime.Immutable
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ChatItem
import com.dzshzx.zeta.core.PermissionReply
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThoughtItem
import com.dzshzx.zeta.core.WorkItem
import com.dzshzx.zeta.core.WorkStep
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
    /** 核心生成的本地化结果摘要；旧版核心未下发时为空串。 */
    val note: String = "",
)

/** `system.cpu` 的结果：主机整机的 CPU 忙碌百分比（读不了时为 null）和逻辑核数。 */
@Immutable data class HostCpu(val percent: Int?, val cores: Int)

/** 一个对话此刻的只读快照。 */
@Immutable
data class ConvView(
    val state: ConvState = ConvState(),
    val items: List<ChatItem> = emptyList(),
    val connected: Boolean = false,
    val problem: String? = null,
)

/** 单条流式文本/思考的追加增量（`conv.items` 的 `append`）：[stepId] 为空时追加到条目正文，否则追加到工作组对应思考步骤。 */
internal data class ItemAppend(val id: String, val stepId: String = "", val text: String)

/** 工作组单步更新：用 [index] 定位已有步骤并替换为 [step]。 */
internal data class StepPatchUpdate(val index: Int, val step: WorkStep)

/** 单个工作组条目的增量变更（`conv.items` 的 `step_patch`）：先替换已有步骤再尾部追加新步骤。 */
internal data class StepPatch(
    val id: String,
    val updates: List<StepPatchUpdate> = emptyList(),
    val append: List<WorkStep> = emptyList(),
)

/**
 * 条目的一次变化：[full] 时 [items] 是整份，[stepPatch] 非空时为工作组单步变更，[append] 非空时为单条文本追加，否则从 [at] 起去掉 [remove]
 * 项、换成 [items]。
 */
internal class ItemsChange(
    val full: Boolean,
    val at: Int,
    val remove: Int,
    val items: List<ChatItem>,
    val append: ItemAppend? = null,
    val stepPatch: StepPatch? = null,
) {
    /** 套到 [list] 上；不是整份又越界或不匹配时是 null。 */
    fun applyTo(list: List<ChatItem>): List<ChatItem>? {
        if (full) return items
        if (stepPatch != null) return applyStepPatchTo(list, stepPatch)
        if (append != null) return applyAppendTo(list, append)
        if (at !in 0..list.size || remove !in 0..(list.size - at)) return null
        return buildList(list.size - remove + items.size) {
            addAll(list.subList(0, at))
            addAll(items)
            addAll(list.subList(at + remove, list.size))
        }
    }

    private fun applyStepPatchTo(list: List<ChatItem>, sp: StepPatch): List<ChatItem>? {
        if (at !in list.indices) return null
        val work = list[at] as? WorkItem ?: return null
        if (work.id != sp.id) return null
        if (sp.updates.any { it.index !in work.steps.indices }) return null
        val updatedSteps = ArrayList<WorkStep>(work.steps.size + sp.append.size)
        updatedSteps.addAll(work.steps)
        for (u in sp.updates) {
            updatedSteps[u.index] = u.step
        }
        updatedSteps.addAll(sp.append)
        return buildList(list.size) {
            addAll(list.subList(0, at))
            add(work.copy(steps = updatedSteps))
            addAll(list.subList(at + 1, list.size))
        }
    }

    private fun applyAppendTo(list: List<ChatItem>, ap: ItemAppend): List<ChatItem>? {
        if (at !in list.indices) return null
        val target = list[at]
        if (target.id != ap.id) return null
        val updated = appendItem(target, ap) ?: return null
        return buildList(list.size) {
            addAll(list.subList(0, at))
            add(updated)
            addAll(list.subList(at + 1, list.size))
        }
    }

    private fun appendItem(target: ChatItem, ap: ItemAppend): ChatItem? {
        if (ap.stepId.isEmpty()) {
            return when (target) {
                is AnswerItem -> target.copy(text = target.text + ap.text)
                is ThoughtItem -> target.copy(text = target.text + ap.text)
                else -> null
            }
        }
        val work = target as? WorkItem ?: return null
        val idx = work.steps.indexOfLast { it.id == ap.stepId }
        val step = work.steps.getOrNull(idx) as? ThinkingStep ?: return null
        val updatedSteps = work.steps.toMutableList()
        updatedSteps[idx] = step.copy(text = step.text + ap.text)
        return work.copy(steps = updatedSteps)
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
