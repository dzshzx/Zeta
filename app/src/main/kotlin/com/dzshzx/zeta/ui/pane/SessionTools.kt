package com.dzshzx.zeta.ui.pane

import com.dzshzx.zeta.core.callCore
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

class ExportedMarkdown(val title: String, val markdown: String, val fileName: String)

/** 让主机 [backend] 上的核心把会话 [session] 导出成 Markdown（`sessions.export`）。没成返回 null。耗时，别在主线程调用。 */
fun exportMarkdown(bridge: HubBridge?, backend: String, session: String): ExportedMarkdown? =
    runCatching {
        bridge?.callCore(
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
    bridge: HubBridge?,
    backend: String,
    sessions: List<String>,
): List<ExportedMarkdown> = sessions.mapNotNull { exportMarkdown(bridge, backend, it) }

private const val EXPORT_TIMEOUT_MS = 120_000L

fun exportedMarkdown(result: JsonElement): ExportedMarkdown? {
    val o = result as? JsonObject ?: return null
    return ExportedMarkdown(
        o.str("title").orEmpty(),
        o.str("markdown") ?: return null,
        o.str("file_name").orEmpty(),
    )
}

private val FileNameUnsafe = Regex("[\\\\/:*?\"<>|\\p{C}]")
private val Whitespace = Regex("\\s+")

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
