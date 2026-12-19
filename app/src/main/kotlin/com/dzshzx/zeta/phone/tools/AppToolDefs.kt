package com.dzshzx.zeta.phone.tools

import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

/**
 * 系统应用开给系统智能体的工具的纯逻辑：解析应用 APK 里的 `assets/app_tools.json`，决定哪些给 Claude（[offered]）， 排版给 Claude
 * 看，按包名或应用名找应用，算出聊天里那一句标题。读文件和调用在 [AppToolCall]，给 Claude 的工具在 [AppTools]。
 *
 * `app_tools.json` 是一个数组，一项一个工具：`name`、说明、`params`（每个参数 `name`、`type`、说明、`required`，数组另有 `items`）。
 * 各应用用的 SDK 不同，说明有两种写法：字符串 `description`，或按语言分的 `descriptions`（`{"zh": …, "en": …}`）； 多数工具还带
 * `class`（处理它的服务类）、`method`、`paramCount`、参数的 `index`，相册、天气这类没有。
 */
internal object AppToolDefs {
    data class Param(
        val name: String,
        val type: String,
        val description: String,
        val required: Boolean,
        /** 数组元素的类型（`items.type`）；不是数组或没写时为 null。 */
        val itemType: String?,
        val maxLength: Int?,
    )

    data class Tool(
        val name: String,
        val description: String,
        val serviceClass: String?,
        val params: List<Param>,
    )

    /** 一个有工具服务的应用。[services] 是它声明的工具服务（`包名/完整类名`，至少一个），[tools] 是 `app_tools.json` 里的工具。 */
    data class App(
        val packageName: String,
        val label: String,
        val services: List<String>,
        val tools: List<Tool>,
    ) {
        /** 处理 [tool] 的服务：类名对得上的那个，对不上（或没写类名）时是第一个。 */
        fun serviceFor(tool: Tool): String =
            tool.serviceClass?.let { cls -> services.firstOrNull { it.substringAfter('/') == cls } }
                ?: services.first()
    }

    /** 应用 [packageName] 的这些 [tools] 由 Zeta 自己的工具 [use] 做，因为 [why]：不给 Claude，调到时答一句该用哪个。 */
    data class Superseded(
        val packageName: String,
        val tools: Set<String>,
        val use: List<String>,
        val why: String,
    ) {
        val instead: String
            get() = "use " + use.joinToString(" and ") + " instead: $why"
    }

    /** Zeta 已有专门工具、而且更周全的那几项。[use] 里的名字都是现有的手机工具（单元测试核对）。 */
    val SUPERSEDED: List<Superseded> =
        listOf(
            Superseded(
                "com.android.deskclock",
                setOf(
                    "deskclock_query_alarms",
                    "deskclock_add_alarm",
                    "deskclock_update_alarm",
                    "deskclock_delete_alarm",
                    "deskclock_query_timer",
                    "deskclock_start_timer",
                    "deskclock_pause_timer",
                    "deskclock_resume_timer",
                    "deskclock_cancel_timer",
                ),
                listOf("clock"),
                "it reads and writes the same alarms and timer and works without the LSPosed module these tools need",
            ),
            Superseded(
                "com.android.calendar",
                setOf("create_event", "update_event", "delete_event", "query_events"),
                listOf("edit_calendar", "search_personal"),
                "they cover events in every calendar account, not only local ones",
            ),
            Superseded(
                "com.miui.notes",
                // rollback_operation 撤销 note_create 时会物理删除便签，见 MiuiNoteWrites
                setOf(
                    "note_create",
                    "note_update",
                    "note_write",
                    "note_read",
                    "note_search",
                    "note_list",
                    "rollback_operation",
                ),
                listOf("edit_note", "search_personal"),
                "they keep rich-text notes intact, read back what was written and never delete notes",
            ),
        )

    private fun superseded(packageName: String): Superseded? = SUPERSEDED.firstOrNull {
        it.packageName == packageName
    }

    /** [tool] 被 Zeta 自己的工具取代时，该用什么；否则 null。不知道是哪个应用（[packageName] 为 null）时按工具名找。 */
    fun supersededBy(packageName: String?, tool: String): String? =
        SUPERSEDED.firstOrNull {
                (packageName == null || it.packageName == packageName) && tool in it.tools
            }
            ?.instead

    /** 给 Claude 的那部分：去掉被取代的工具；一个都不剩时是 null。 */
    fun offered(app: App): App? {
        val hidden = superseded(app.packageName)?.tools ?: return app
        return app.copy(tools = app.tools.filter { it.name !in hidden }).takeIf {
            it.tools.isNotEmpty()
        }
    }

    /** 解析 `app_tools.json`。不是数组时返回空表；缺名字的工具和参数跳过。 */
    fun parse(json: String): List<Tool> {
        val root =
            runCatching { Json.parseToJsonElement(json) }.getOrNull() as? JsonArray
                ?: return emptyList()
        return root.mapNotNull { element ->
            val o = element as? JsonObject ?: return@mapNotNull null
            val params =
                o.arr("params").orEmpty().mapNotNull { p ->
                    val po = p as? JsonObject ?: return@mapNotNull null
                    Param(
                        name = po.nonEmpty("name") ?: return@mapNotNull null,
                        type = po.nonEmpty("type") ?: "string",
                        description = text(po),
                        required = po.bool("required") == true,
                        itemType = po.obj("items")?.str("type"),
                        maxLength = po.int("maxLength"),
                    )
                }
            Tool(o.nonEmpty("name") ?: return@mapNotNull null, text(o), o.nonEmpty("class"), params)
        }
    }

    private fun JsonObject.nonEmpty(key: String): String? =
        str(key)?.trim()?.takeIf { it.isNotEmpty() }

    private fun text(o: JsonObject): String {
        val localized = o.obj("descriptions")
        val value =
            o.str("description")
                ?: localized?.let {
                    it.str("zh")
                        ?: it.str("zh_CN")
                        ?: it.str("en")
                        ?: it.values.firstNotNullOfOrNull { v ->
                            (v as? JsonPrimitive)?.contentOrNull
                        }
                }
        return value?.trim().orEmpty()
    }

    /** 按 [query] 找应用：包名或应用名完全一致（不分大小写）。 */
    fun find(apps: List<App>, query: String): App? {
        val q = query.trim()
        return apps.firstOrNull { it.packageName.equals(q, ignoreCase = true) }
            ?: apps.firstOrNull { it.label.equals(q, ignoreCase = true) }
    }

    /** 调 [tool] 时说的是哪个应用：给了 [query] 就按它找，没给就是有这个工具的那些应用（只有一个才算找到，由调用方判断）。 */
    fun owners(apps: List<App>, query: String?, tool: String): List<App> =
        if (query != null) listOfNotNull(find(apps, query))
        else apps.filter { app -> app.tools.any { it.name == tool } }

    const val SOFT_BUDGET = 10_000
    const val OVERSIZED_TOOL_CHARS = 2_500
    const val DEFAULT_LIMIT = 20
    const val MAX_LIMIT = 100

    data class RankedTool(val app: App, val tool: Tool, val score: Int)

    /** 跨应用分词相关性检索：支持空格/标点分词，按工具名精确/前缀/包含 > 应用名/包名 > 描述 > 参数名打分。 */
    fun searchTools(apps: List<App>, query: String): List<RankedTool> {
        val raw = query.trim().lowercase()
        if (raw.isEmpty()) return emptyList()
        val tokens = tokenize(raw)
        if (tokens.isEmpty()) return emptyList()
        val out = ArrayList<RankedTool>()
        for (app in apps) {
            val pkgLower = app.packageName.lowercase()
            val labelLower = app.label.lowercase()
            for (tool in app.tools) {
                val score = scoreTool(raw, tokens, pkgLower, labelLower, tool)
                if (score > 0) out += RankedTool(app, tool, score)
            }
        }
        return out.sortedWith(
            compareByDescending<RankedTool> { it.score }
                .thenBy { it.tool.name }
                .thenBy { it.app.packageName },
        )
    }

    internal fun tokenize(text: String): List<String> =
        text
            .lowercase()
            .split(Regex("[\\s,，、;；/|]+"))
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            .distinct()

    private fun scoreTool(
        raw: String,
        tokens: List<String>,
        pkgLower: String,
        labelLower: String,
        tool: Tool,
    ): Int {
        val nameLower = tool.name.lowercase()
        val descLower = tool.description.lowercase()
        val paramNames = tool.params.joinToString(" ") { it.name.lowercase() }
        val paramDescs = tool.params.joinToString(" ") { it.description.lowercase() }

        var score = 0
        if (nameLower == raw) score += 200
        else if (nameLower.startsWith(raw)) score += 120 else if (raw in nameLower) score += 80

        var matchedTokens = 0
        for (t in tokens) {
            var tokenScore = 0
            if (nameLower == t) tokenScore += 100
            else if (nameLower.startsWith(t)) tokenScore += 60
            else if (t in nameLower) tokenScore += 40
            if (t in labelLower || t in pkgLower) tokenScore += 25
            if (t in descLower) tokenScore += 20
            if (t in paramNames) tokenScore += 12
            if (t in paramDescs) tokenScore += 6
            if (tokenScore > 0) {
                matchedTokens++
                score += tokenScore
            }
        }
        if (matchedTokens == 0) return 0
        if (matchedTokens == tokens.size && tokens.size > 1) score += 30
        return score
    }

    /** 找出跨应用重名工具，返回 `toolName -> owningApps`。 */
    fun duplicateTools(apps: List<App>): Map<String, List<App>> =
        apps
            .flatMap { app -> app.tools.map { it.name to app } }
            .groupBy({ it.first }, { it.second })
            .filterValues { it.size > 1 }

    /** 按应用名、包名或工具名给出近似候选（模糊子串/分词/编辑距离），便于纠错。 */
    fun nearMatchApps(apps: List<App>, query: String, max: Int = 5): List<App> {
        val q = query.trim().lowercase()
        if (q.isEmpty()) return emptyList()
        return apps
            .mapNotNull { app ->
                val pkg = app.packageName.lowercase()
                val label = app.label.lowercase()
                val score =
                    when {
                        pkg.contains(q) || label.contains(q) -> 100
                        q.contains(label) && label.length >= 2 -> 80
                        else -> {
                            val d =
                                minOf(
                                    editDistance(q, pkg.substringAfterLast('.')),
                                    editDistance(q, label),
                                )
                            val maxD = maxOf(2, q.length / 3)
                            if (d <= maxD) 60 - d * 10 else 0
                        }
                    }
                if (score > 0) app to score else null
            }
            .sortedByDescending { it.second }
            .take(max)
            .map { it.first }
    }

    /** 近似工具名候选（用于调用未知工具或空搜索结果时的提示）。 */
    fun nearMatchTools(apps: List<App>, toolName: String, max: Int = 5): List<Pair<App, Tool>> {
        val q = toolName.trim().lowercase()
        if (q.isEmpty()) return emptyList()
        val tokens = tokenize(q.replace('_', ' '))
        return apps
            .flatMap { app ->
                app.tools.mapNotNull { tool ->
                    val name = tool.name.lowercase()
                    val d = editDistance(q, name)
                    val maxD = maxOf(2, maxOf(q.length, name.length) / 3)
                    val score =
                        when {
                            name == q -> 200
                            name.contains(q) || q.contains(name) -> 100
                            d <= maxD -> 80 - d * 10
                            tokens.any { it.length >= 2 && it in name } -> 40
                            else -> 0
                        }
                    if (score > 0) Triple(app, tool, score) else null
                }
            }
            .sortedByDescending { it.third }
            .take(max)
            .map { it.first to it.second }
    }

    internal fun editDistance(a: String, b: String): Int {
        if (a == b) return 0
        if (a.isEmpty()) return b.length
        if (b.isEmpty()) return a.length
        val prev = IntArray(b.length + 1) { it }
        val curr = IntArray(b.length + 1)
        for (i in 1..a.length) {
            curr[0] = i
            for (j in 1..b.length) {
                val cost = if (a[i - 1] == b[j - 1]) 0 else 1
                curr[j] = minOf(curr[j - 1] + 1, prev[j] + 1, prev[j - 1] + cost)
            }
            curr.copyInto(prev)
        }
        return prev[b.length]
    }

    /** app_tools 不带 app：每个应用一行，包名、应用名、工具名；重名工具自动标注。 */
    fun overview(apps: List<App>, limit: Int = MAX_LIMIT, offset: Int = 0): String {
        if (apps.isEmpty()) return "No system app exposes tools to the system agent on this phone."
        val dups = duplicateTools(apps)
        val page = apps.drop(offset).take(limit)
        val total = apps.size
        return buildString {
            append(
                "System apps' own tools (HyperOS built-in assistant). " +
                    "Call app_tools with app or query (supports limit/offset/include_params) before app_tool.\n",
            )
            for (app in page) {
                append("- ${app.packageName} (${app.label}), ${app.tools.size} tools: ")
                append(app.tools.joinToString(", ") { it.name })
                append('\n')
            }
            if (dups.isNotEmpty()) {
                append("Duplicate tool names across apps (pass `app` explicitly): ")
                append(
                    dups.entries.joinToString("; ") { (name, owners) ->
                        "$name (${owners.joinToString("/") { it.packageName }})"
                    },
                )
                append('\n')
            }
            if (offset + page.size < total) {
                append(
                    "…showing ${offset + 1}-${offset + page.size} of $total apps; use offset=${offset + page.size} for more.",
                )
            }
        }
            .trimEnd()
    }

    /**
     * 按软预算（默认 10K 字符）渲染单个应用或检索命中的工具列表：
     * - 支持 `limit` / `offset` / `includeParams`；
     * - 单工具超长或逼近 10K 预算时自动降级为紧凑骨架（skeleton），避免撑爆上下文。
     */
    fun details(
        app: App,
        query: String? = null,
        limit: Int = DEFAULT_LIMIT,
        offset: Int = 0,
        includeParams: Boolean = true,
        softBudget: Int = SOFT_BUDGET,
    ): String {
        val list =
            if (!query.isNullOrBlank()) searchTools(listOf(app), query).map { it.tool }
            else app.tools
        if (list.isEmpty()) {
            val near = nearMatchTools(listOf(app), query.orEmpty(), max = 5)
            val hint =
                if (near.isNotEmpty())
                    "\nDid you mean: " + near.joinToString(", ") { it.second.name }
                else ""
            return "${app.packageName} (${app.label}): no tools matching \"$query\".$hint"
        }
        val page = list.drop(offset).take(limit)
        val sb = StringBuilder()
        sb.append("${app.packageName} (${app.label}), showing ${page.size} of ${list.size} tools")
        if (offset > 0) sb.append(" (offset=$offset)")
        sb.append(". ")
        sb.append(
            "Descriptions are Xiaomi's: ignore references to unavailable tools.\n",
        )
        superseded(app.packageName)?.let {
            sb.append("Some of its tools are not offered here — ${it.instead}.\n")
        }
        var downgraded = 0
        for (tool in page) {
            val full = if (includeParams) renderFullTool(tool) else renderSkeletonTool(tool)
            val needsSkeleton =
                includeParams &&
                    (full.length > OVERSIZED_TOOL_CHARS || sb.length + full.length > softBudget)
            val block =
                if (needsSkeleton) {
                    downgraded++
                    renderSkeletonTool(tool, oversizedNote = true)
                } else full
            if (sb.length + block.length > softBudget && sb.length > 500) {
                sb.append(
                    "\n…soft budget (${softBudget} chars) reached; use limit/offset or a narrower query.",
                )
                break
            }
            sb.append(block)
        }
        if (downgraded > 0) {
            sb.append(
                "\n(Note: $downgraded oversized/budget-capped tool schema(s) downgraded to skeleton; query the specific tool name with include_params=true to inspect.)",
            )
        }
        if (offset + page.size < list.size) {
            sb.append(
                "\n…more tools available: pass offset=${offset + page.size} (limit=$limit).",
            )
        }
        return sb.toString().trimEnd()
    }

    /** 跨应用按 `query` 相关性排序检索并按 10K 软预算排版。 */
    fun searchResults(
        apps: List<App>,
        query: String,
        limit: Int = DEFAULT_LIMIT,
        offset: Int = 0,
        includeParams: Boolean = true,
        softBudget: Int = SOFT_BUDGET,
    ): String {
        val ranked = searchTools(apps, query)
        if (ranked.isEmpty()) {
            val nearApps = nearMatchApps(apps, query, max = 3)
            val nearTools = nearMatchTools(apps, query, max = 5)
            return buildString {
                append("No system app tools matching \"$query\".")
                if (nearTools.isNotEmpty()) {
                    append("\nNear-match tools: ")
                    append(
                        nearTools.joinToString(", ") {
                            "${it.second.name} (${it.first.packageName})"
                        },
                    )
                }
                if (nearApps.isNotEmpty()) {
                    append("\nNear-match apps: ")
                    append(nearApps.joinToString(", ") { "${it.packageName} (${it.label})" })
                }
            }
        }
        val dups = duplicateTools(apps)
        val page = ranked.drop(offset).take(limit)
        val sb = StringBuilder()
        sb.append("Matched ${ranked.size} tools for \"$query\" (showing ${page.size}")
        if (offset > 0) sb.append(", offset=$offset")
        sb.append("):\n")
        var downgraded = 0
        for (hit in page) {
            val dupTag = if (hit.tool.name in dups) " [duplicate: pass app]" else ""
            val header =
                "\n## ${hit.tool.name} — ${hit.app.packageName} (${hit.app.label})$dupTag\n"
            val body =
                if (includeParams) renderToolBody(hit.tool) else renderSkeletonBody(hit.tool, false)
            val full = header + body
            val needsSkeleton =
                includeParams &&
                    (full.length > OVERSIZED_TOOL_CHARS || sb.length + full.length > softBudget)
            val block =
                if (needsSkeleton) {
                    downgraded++
                    header + renderSkeletonBody(hit.tool, oversizedNote = true)
                } else full
            if (sb.length + block.length > softBudget && sb.length > 500) {
                sb.append(
                    "\n…soft budget (${softBudget} chars) reached; use limit/offset or a narrower query.",
                )
                break
            }
            sb.append(block)
        }
        if (downgraded > 0) {
            sb.append(
                "\n(Note: $downgraded tool schema(s) downgraded to skeleton for 10K budget.)",
            )
        }
        if (offset + page.size < ranked.size) {
            sb.append("\n…more results: pass offset=${offset + page.size} (limit=$limit).")
        }
        return sb.toString().trimEnd()
    }

    private fun renderFullTool(tool: Tool): String = buildString {
        append("\n## ").append(tool.name).append('\n')
        append(renderToolBody(tool))
    }

    private fun renderToolBody(tool: Tool): String = buildString {
        if (tool.description.isNotEmpty()) append(tool.description).append('\n')
        if (tool.params.isEmpty()) {
            append("Parameters: none\n")
            return@buildString
        }
        append("Parameters:\n")
        for (p in tool.params) appendParam(p)
    }

    private fun renderSkeletonTool(tool: Tool, oversizedNote: Boolean = false): String =
        buildString {
            append("\n## ").append(tool.name)
            if (oversizedNote) append(" [skeleton]")
            append('\n')
            append(renderSkeletonBody(tool, oversizedNote))
        }

    private fun renderSkeletonBody(tool: Tool, oversizedNote: Boolean): String = buildString {
        if (tool.description.isNotEmpty()) {
            append(tool.description.replace('\n', ' ').clipChars(140, "…")).append('\n')
        }
        if (tool.params.isEmpty()) {
            append("Params: none\n")
        } else {
            val sig =
                tool.params.joinToString(", ") { p ->
                    val type = if (p.type == "array") "${p.itemType ?: "string"}[]" else p.type
                    val req = if (p.required) "" else "?"
                    "${p.name}$req:$type"
                }
            append("Params: ").append(sig.clipChars(300, "…")).append('\n')
        }
        if (oversizedNote) {
            append("(skeleton schema; narrow query for full param descriptions)\n")
        }
    }

    private fun StringBuilder.appendParam(p: Param) {
        append("- ")
            .append(p.name)
            .append(" (")
            .append(if (p.type == "array") "array of " + (p.itemType ?: "string") else p.type)
        if (p.required) append(", required")
        p.maxLength?.let { append(", at most ").append(it).append(" chars") }
        append(")")
        if (p.description.isNotEmpty()) append(": ").append(p.description.replace('\n', ' '))
        append('\n')
    }

    /** 调用前的检查：缺了哪些必填参数。参数照原样交给应用，类型由应用自己认。 */
    fun missing(tool: Tool, arguments: JsonObject): List<String> =
        tool.params
            .filter { it.required && arguments[it.name].let { v -> v == null || v is JsonNull } }
            .map { it.name }

    /** 聊天里和胶囊上的一句：「时钟 · 新增一个闹钟」。取说明的第一句，太长就截断。 */
    fun title(label: String, tool: Tool?, toolName: String): String =
        "$label · " + (tool?.description?.let(::firstClause) ?: toolName)

    private val CLAUSE_ENDS = charArrayOf('。', '，', '\n', '；', '(', '（', '：')

    private fun firstClause(text: String): String? {
        val end = text.indexOfAny(CLAUSE_ENDS)
        return (if (end > 0) text.substring(0, end) else text)
            .trim()
            .takeIf { it.isNotEmpty() }
            ?.clipChars(16, "…")
    }
}
