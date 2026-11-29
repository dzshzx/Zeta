package com.dzshzx.zeta.ui.pane

import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.callCore
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** 导出成 Markdown 的一个会话（核心的 `sessions.export`）：标题、正文和核心建议的文件名。 */
class ExportedMarkdown(val title: String, val markdown: String, val fileName: String)

/** 让主机 [backend] 上的核心把会话 [session] 导出成 Markdown（`sessions.export`）。没成返回 null。耗时，别在主线程调用。 */
fun exportMarkdown(hub: ConversationHub, backend: String, session: String): ExportedMarkdown? =
    runCatching {
        hub.callCore(
            backend,
            "sessions.export",
            buildJsonObject { put("session", session) },
            EXPORT_TIMEOUT_MS,
        )
    }
    .getOrNull()
    ?.let(::exportedMarkdown)

/** 一次导出几个会话（每个调一次 `sessions.export`），按 [sessions] 的顺序返回导出成了的那些（导不出来的不在里面）。耗时，别在主线程调用。 */
fun exportMarkdowns(
    hub: ConversationHub,
    backend: String,
    sessions: List<String>,
): List<ExportedMarkdown> = sessions.mapNotNull { exportMarkdown(hub, backend, it) }

/** 一个会话的导出最多等多久：几十 MB 的记录要读一会儿。 */
private const val EXPORT_TIMEOUT_MS = 120_000L

/** 核心的 `sessions.export` 的结果 `{title, markdown, file_name}`；不成样子时是 null。 */
fun exportedMarkdown(result: JsonElement): ExportedMarkdown? {
    val o = result as? JsonObject ?: return null
    return ExportedMarkdown(
        o.str("title").orEmpty(),
        o.str("markdown") ?: return null,
        o.str("file_name").orEmpty(),
    )
}

/** `sessions.search` 推来的一行（`sessions.match`）里的会话 id 和命中处的摘要；别的消息是 null。 */
fun searchHitOf(o: JsonObject): Pair<String, String>? =
    if (o.str("type") != "sessions.match") null
    else (o.str("id") ?: return null) to o.str("snippet").orEmpty()

private val FileNameUnsafe = Regex("[\\\\/:*?\"<>|\\p{C}]")
private val Whitespace = Regex("\\s+")

/** 导出文件的默认名字：Zeta-标题-年月日-时分.md。几个会话一起导出时标题写“N个对话”，设置备份写“设置”、扩展名 json。 */
fun exportFileName(
    title: String,
    now: Long = System.currentTimeMillis(),
    extension: String = "md",
): String {
    val clean =
        title.replace(Whitespace, " ").replace(FileNameUnsafe, "").trim().take(40).trim().ifBlank {
            Strings.sidebarExportNameFallback()
        }
    return "Zeta-$clean-" +
        SimpleDateFormat("yyyyMMdd-HHmm", Locale.US).format(Date(now)) +
        "." +
        extension
}
