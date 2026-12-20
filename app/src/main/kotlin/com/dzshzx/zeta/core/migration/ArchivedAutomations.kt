package com.dzshzx.zeta.core.migration

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull

/** 历史归档定时任务（仅只读展示与按 id 删除，禁止启用、编辑或参与调度执行）。 */
@Serializable
data class ArchivedScheduledTask(
    val id: String,
    val name: String,
    val prompt: String,
    val backend: String,
    val harness: String,
    val permissionMode: String = "",
    val raw: JsonObject,
) {
    val archived: Boolean
        get() = true

    val enabled: Boolean
        get() = false
}

/** 历史归档通知规则（仅只读展示与按 id 删除，禁止启用、编辑或参与通知匹配）。 */
@Serializable
data class ArchivedNotifyRule(
    val id: String,
    val name: String,
    val prompt: String,
    val backend: String,
    val harness: String,
    val packageName: String = "",
    val appLabel: String = "",
    val permissionMode: String = "",
    val raw: JsonObject,
) {
    val archived: Boolean
        get() = true

    val enabled: Boolean
        get() = false
}

/** 界面层统一只读归档展示项（合并本地历史归档与中枢 `settings.archived_automations` 返回项）。 */
data class ArchivedAutomationView(
    val id: String,
    val name: String,
    val prompt: String,
    val backend: String,
    val harness: String,
    val subtitle: String = "",
    val deletable: Boolean,
    val fromHub: Boolean,
)

/** 判断 JSON 元素是否显式标记为历史归档项（`"archived": true`）。 */
internal fun isArchivedJson(element: JsonElement): Boolean {
    val obj = element as? JsonObject ?: return false
    return (obj["archived"] as? JsonPrimitive)?.takeUnless { it.isString }?.booleanOrNull == true
}

/** 规整历史归档项 JSON：强制 `archived=true`、`enabled=false`，并移除 `allowAll`。 */
internal fun normalizeArchivedJson(obj: JsonObject): JsonObject {
    val out = LinkedHashMap<String, JsonElement>(obj.size + 2)
    for ((key, value) in obj) {
        if (key == "allowAll") continue
        out[key] = value
    }
    out["enabled"] = JsonPrimitive(false)
    out["archived"] = JsonPrimitive(true)
    return JsonObject(out)
}

/** 合并本地与中枢历史归档条目并按 `id` 去重（本地优先且可删除，仅中枢项只读不可删）。 */
internal fun mergeArchivedAutomations(
    local: List<ArchivedAutomationView>,
    hub: List<ArchivedAutomationView>,
    backend: String,
): List<ArchivedAutomationView> {
    val seen = LinkedHashSet<String>()
    val result = ArrayList<ArchivedAutomationView>(local.size + hub.size)
    for (item in local) {
        if (item.backend != backend) continue
        if (seen.add(item.id)) result += item
    }
    for (item in hub) {
        if (item.backend.isNotEmpty() && item.backend != backend) continue
        if (seen.add(item.id)) result += item
    }
    return result
}
