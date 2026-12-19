package com.dzshzx.zeta.phone.tools

import android.content.Context
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import kotlinx.serialization.json.JsonObject

/**
 * 系统应用开给 HyperOS 系统智能体的工具，全部接给 Claude：装着哪些就有哪些，运行时现查，不写死。 哪些应用有、怎么调在 [AppToolCall]；解析、排版、哪些不给
 * Claude（被 Zeta 自己的工具取代的）在 [AppToolDefs]。
 *
 * 给 Claude 两个工具：`app_tools` 先看有哪些应用、某个应用的工具和参数，`app_tool` 再调用。不把上百个工具的长说明
 * 都放进工具清单：说明是小米写给它自己的助手的，很长，还提到这里没有的工具。
 */
internal object AppTools : PhoneToolGroup {
    private const val LIST = "app_tools"
    private const val CALL = "app_tool"

    private const val OUTPUT_LIMIT = 30_000

    private const val DEFAULT_TIMEOUT_S = 60
    private const val MAX_TIMEOUT_S = 600

    override val tools: List<PhoneTool> =
        listOf(
            tool(
                LIST,
                { Strings.phoneToolAppTools() },
                "List or search the tools that system apps expose to HyperOS's built-in assistant (Calendar birthdays/holidays, Recorder, Gallery, Notes, Weather, Wallet, Mi Share, cleaner, etc.). " +
                    "Supports filtering by app and/or keyword query (tokenized relevance ranking), pagination (limit/offset), and compact mode (include_params=false). Read before calling app_tool.",
                readOnly = true,
            ) {
                schema {
                    prop(
                        "app",
                        "string",
                        "Package name or app name from the list, e.g. com.android.calendar.",
                    )
                    prop(
                        "query",
                        "string",
                        "Keyword(s) to rank and filter tools across apps (or within the specified app).",
                    )
                    prop(
                        "limit",
                        "integer",
                        "Max tools/apps to return (1-${AppToolDefs.MAX_LIMIT}, default ${AppToolDefs.DEFAULT_LIMIT}).",
                    )
                    prop("offset", "integer", "Skip this many results for pagination (default 0).")
                    prop(
                        "include_params",
                        "boolean",
                        "Include full parameter schemas (default true for app/query, false for overview). Oversized schemas automatically downgrade to skeleton within 10K budget.",
                    )
                }
            },
            tool(
                CALL,
                { Strings.phoneToolAppTool() },
                "Call one of the system apps' tools listed by app_tools. The app does the work itself, as when its own assistant asks; " +
                    "the result is the app's reply.",
            ) {
                schema(required = listOf("tool")) {
                    prop(
                        "app",
                        "string",
                        "Package name or app name. May be omitted when only one app has this tool.",
                    )
                    prop("tool", "string", "Tool name, as listed by app_tools.")
                    prop("arguments", "object", "The tool's parameters, as described by app_tools.")
                    prop(
                        "timeout_seconds",
                        "integer",
                        "How long to wait for the app ($DEFAULT_TIMEOUT_S by default, up to $MAX_TIMEOUT_S). Raise it for tools that say they block until done.",
                    )
                }
            },
        )

    override fun call(call: CallContext, name: String, input: JsonObject): JsonObject = toolCall {
        when (name) {
            LIST -> toolText(list(call.context, input))
            CALL -> invoke(call.context, input)
            else -> toolFailure("没有这个工具：$name")
        }
    }

    override fun title(name: String, input: JsonObject): String {
        val query = appQuery(input)
        val apps = AppToolCall.known().mapNotNull(AppToolDefs::offered)
        return when (name) {
            LIST ->
                query?.let { q ->
                    Strings.phoneTitleAppToolsOf(AppToolDefs.find(apps, q)?.label ?: q)
                } ?: Strings.phoneTitleAppTools()
            CALL -> {
                val toolName = input.str("tool").orEmpty()
                val owner = AppToolDefs.owners(apps, query, toolName).singleOrNull()
                AppToolDefs.title(
                    owner?.label ?: query ?: Strings.phoneSystemApp(),
                    owner?.tools?.firstOrNull { it.name == toolName },
                    toolName,
                )
            }
            else -> name
        }
    }

    private fun appQuery(input: JsonObject): String? =
        input.str("app")?.trim()?.takeIf { it.isNotEmpty() }

    private fun offered(context: Context): List<AppToolDefs.App> =
        AppToolCall.apps(context).mapNotNull(AppToolDefs::offered)

    private fun list(context: Context, input: JsonObject): String {
        val apps = offered(context)
        val appName = appQuery(input)
        val query = input.str("query")?.trim()?.takeIf { it.isNotEmpty() }
        val limit =
            (input.int("limit") ?: AppToolDefs.DEFAULT_LIMIT).coerceIn(1, AppToolDefs.MAX_LIMIT)
        val offset = (input.int("offset") ?: 0).coerceAtLeast(0)
        val includeParams = input.bool("include_params") ?: true
        if (appName == null && query == null) {
            return AppToolDefs.overview(
                apps,
                limit =
                    (input.int("limit") ?: AppToolDefs.MAX_LIMIT).coerceIn(
                        1,
                        AppToolDefs.MAX_LIMIT,
                    ),
                offset = offset,
            )
        }
        if (appName == null && query != null) {
            return AppToolDefs.searchResults(
                apps = apps,
                query = query,
                limit = limit,
                offset = offset,
                includeParams = includeParams,
            )
        }
        val app = AppToolDefs.find(apps, appName!!) ?: throw BadInput(notFound(appName, apps))
        return AppToolDefs.details(
            app = app,
            query = query,
            limit = limit,
            offset = offset,
            includeParams = includeParams,
        )
    }

    private fun invoke(context: Context, input: JsonObject): JsonObject {
        val toolName =
            input.str("tool")?.trim()?.takeIf { it.isNotEmpty() }
                ?: throw BadInput("要给 tool（工具名，用 app_tools 查）")
        val query = appQuery(input)
        val all = AppToolCall.apps(context)
        val target = query?.let { AppToolDefs.find(all, it) }
        if (query == null || target != null) {
            AppToolDefs.supersededBy(target?.packageName, toolName)?.let {
                throw BadInput("$toolName 不在这里用：$it")
            }
        }
        val apps = all.mapNotNull(AppToolDefs::offered)
        val owners = AppToolDefs.owners(apps, query, toolName)
        val app =
            owners.singleOrNull()
                ?: throw BadInput(
                    when {
                        query != null -> notFound(query, apps)
                        owners.isEmpty() -> {
                            val near = AppToolDefs.nearMatchTools(apps, toolName, max = 5)
                            val hint =
                                if (near.isNotEmpty())
                                    "；近似候选：" +
                                        near.joinToString("、") {
                                            "${it.second.name}（${it.first.packageName}）"
                                        }
                                else ""
                            "没有哪个应用有工具 $toolName：先用 app_tools 查$hint"
                        }
                        else ->
                            "好几个应用都有 $toolName（" +
                                owners.joinToString("、") { "${it.packageName}（${it.label}）" } +
                                "），要给 app"
                    },
                )
        val tool =
            app.tools.firstOrNull { it.name == toolName }
                ?: throw BadInput(
                    run {
                        val near = AppToolDefs.nearMatchTools(listOf(app), toolName, max = 5)
                        val hint =
                            if (near.isNotEmpty())
                                "；近似候选：" + near.joinToString("、") { it.second.name }
                            else ""
                        "${app.label}（${app.packageName}）没有工具 $toolName：用 app_tools 加 app 查它有哪些$hint"
                    },
                )
        val arguments = input.obj("arguments") ?: JsonObject(emptyMap())
        val missing = AppToolDefs.missing(tool, arguments)
        if (missing.isNotEmpty()) throw BadInput("$toolName 缺必填参数：" + missing.joinToString("、"))
        val timeoutMs =
            (input.int("timeout_seconds") ?: DEFAULT_TIMEOUT_S).coerceIn(5, MAX_TIMEOUT_S) * 1000L
        val (reply) = AppToolCall.call(context, app.packageName, toolName, arguments, timeoutMs)
        val text =
            reply.text
                .ifEmpty { if (reply.isError) "（${app.label}报错，没有说明）" else "（${app.label}没有返回内容）" }
                .clipChars(OUTPUT_LIMIT, "\n…（太长，只交回前 $OUTPUT_LIMIT 字）")
        return if (reply.isError) toolFailure(text) else toolText(text)
    }

    private fun notFound(query: String, apps: List<AppToolDefs.App>): String {
        val near = AppToolDefs.nearMatchApps(apps, query, max = 4)
        val suggestion =
            if (near.isNotEmpty())
                "；你是不是找：" + near.joinToString("、") { "${it.packageName}（${it.label}）" }
            else ""
        return "没有叫「$query」的应用$suggestion；有工具的是：" +
            apps.joinToString("、") { "${it.packageName}（${it.label}）" }
    }
}
