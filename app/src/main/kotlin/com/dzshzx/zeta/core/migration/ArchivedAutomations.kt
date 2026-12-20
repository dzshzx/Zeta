package com.dzshzx.zeta.core.migration

import com.dzshzx.zeta.core.hostBackend
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonArray

/** 历史归档定时任务（仅只读展示与按 id 删除，禁止启用、编辑或参与调度执行）。 */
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
    val fromHub: Boolean,
) {
    val deletable: Boolean
        get() = !fromHub
}

/** 历史归档自动化条目的公共头部字段解析结果。 */
internal data class ArchivedHeaderFields(
    val id: String,
    val name: String,
    val prompt: String,
    val backend: String,
    val harness: String,
    val permissionMode: String,
    val raw: JsonObject,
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

/** 解析历史归档项 JSON 的公共头部字段；未标记 `archived=true` 或缺失关键字段时返回 null。 */
internal fun parseArchivedHeaderFields(
    element: JsonElement,
    defaultMode: String,
    fallbackName: (String) -> String,
): ArchivedHeaderFields? {
    val o = element as? JsonObject ?: return null
    if (!isArchivedJson(o)) return null
    val id = o.str("id")?.takeIf { it.isNotBlank() } ?: return null
    val prompt = o.str("prompt")?.takeIf { it.isNotBlank() } ?: return null
    val backend = o.hostBackend() ?: return null
    val harness = o.str("harness")?.trim()?.takeIf { it.isNotEmpty() } ?: return null
    val name = o.str("name")?.takeIf { it.isNotBlank() } ?: fallbackName(prompt)
    val permissionMode = o.str("permissionMode")?.takeIf { it.isNotBlank() } ?: defaultMode
    return ArchivedHeaderFields(
        id = id,
        name = name,
        prompt = prompt,
        backend = backend,
        harness = harness,
        permissionMode = permissionMode,
        raw = normalizeArchivedJson(o),
    )
}

/** 一次解析 JSON 数组并将活跃项与历史归档项分流、各自按 id 去重。 */
internal fun <T, A> decodePartitionedJson(
    json: Json,
    text: String?,
    activeId: (T) -> String,
    archivedId: (A) -> String,
    decodeActive: (JsonElement) -> T?,
    decodeArchived: (JsonElement) -> A?,
): Pair<List<T>, List<A>> {
    if (text.isNullOrBlank()) return emptyList<T>() to emptyList()
    val array =
        runCatching { json.parseToJsonElement(text) as? JsonArray }.getOrNull()
            ?: return emptyList<T>() to emptyList()
    val active = ArrayList<T>()
    val archived = ArrayList<A>()
    val seenActive = HashSet<String>()
    val seenArchived = HashSet<String>()
    for (element in array) {
        if (isArchivedJson(element)) {
            val item = runCatching { decodeArchived(element) }.getOrNull() ?: continue
            if (seenArchived.add(archivedId(item))) archived += item
        } else {
            val item = runCatching { decodeActive(element) }.getOrNull() ?: continue
            if (seenActive.add(activeId(item))) active += item
        }
    }
    return active to archived
}

/** 将活跃项与历史归档项合并编码为 JSON 数组文本。 */
internal fun <T, A> encodeWithArchivedJson(
    active: List<T>,
    archived: List<A>,
    encodeActive: (T) -> JsonObject,
    encodeArchived: (A) -> JsonObject,
): String = buildJsonArray {
    for (item in active) add(encodeActive(item))
    for (item in archived) add(encodeArchived(item))
}
    .toString()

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
