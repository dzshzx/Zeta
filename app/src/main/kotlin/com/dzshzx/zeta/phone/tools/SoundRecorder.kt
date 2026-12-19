package com.dzshzx.zeta.phone.tools

import com.dzshzx.zeta.core.singleLine
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * 小米录音机（com.android.soundrecorder）5 表批量读取与全文检索（按 U1）。
 *
 * 录音机的 Provider（authority `records`）只认系统身份调用方（`RootProvider(system=true)`）：
 * 1. `records`：文件名、sha1、备注与旧版正文；
 * 2. `summary`：AI 摘要（`summary_result`）；
 * 3. `outline_summary`：HyperOS 4.0 新增明文大纲摘要（`outline_summary`/`summary_result`/`content`）；
 * 4. `recognition_sentence`：逐句转写（`speaker`, `content`）；
 * 5. `transcription_records`：整段转写（HyperOS 4.0 置空 `original_content`，优先 `polish_result`）。
 */
internal object SoundRecorder {
    const val RECORDS = "content://records/records"
    const val SUMMARY = "content://records/summary"
    const val OUTLINE_SUMMARY = "content://records/outline_summary"
    const val SENTENCES = "content://records/recognition_sentence"
    const val TRANSCRIPTS = "content://records/transcription_records"

    /** 逐句转写最多取这么多句。 */
    const val SENTENCE_ROWS = 400
    const val SEARCH_MATCH_CAP = 30

    private const val SUMMARY_CAP = 2_000
    private const val SNIPPET_CAP = 180

    /** 按文件名找录音机里的这条录音（同名的取最新的）。 */
    fun recordOp(fileName: String): JsonObject =
        PersonalQueries.queryOp(
            RECORDS,
            listOf("_id", "sha1", "file_name", "remark", "content"),
            listOf("file_name = ?" to listOf(fileName)),
            "_id DESC",
            1,
            0,
            PersonalQueries.ITEM_MAX,
        )

    /** 5 表查询里按 sha1 一次批量取回的 4 张附表（配合 records 共 5 表）。 */
    fun textOps(sha1: String): List<JsonObject> =
        listOf(
            PersonalQueries.queryOp(
                SUMMARY,
                listOf("summary_result"),
                listOf("sha1 = ?" to listOf(sha1)),
                "_id DESC",
                1,
                0,
                PersonalQueries.ITEM_MAX,
            ),
            PersonalQueries.queryOp(
                OUTLINE_SUMMARY,
                emptyList(),
                listOf("sha1 = ?" to listOf(sha1)),
                "_id DESC",
                1,
                0,
                PersonalQueries.ITEM_MAX,
            ),
            PersonalQueries.queryOp(
                SENTENCES,
                listOf("speaker", "content"),
                listOf("sha1 = ?" to listOf(sha1)),
                "_id ASC",
                SENTENCE_ROWS,
                0,
                1_000,
            ),
            PersonalQueries.queryOp(
                TRANSCRIPTS,
                listOf("polish_result", "original_content"),
                listOf("file_sha1 = ?" to listOf(sha1)),
                "_id DESC",
                1,
                0,
                8_000,
            ),
        )

    /** U1 全文检索：一次批量对 5 张录音机表执行 `LIKE ? ESCAPE '\'`。 */
    fun searchOps(query: String, limit: Int = SEARCH_MATCH_CAP): List<JsonObject> {
        val pattern = PersonalQueries.likePattern(query)
        val cap = limit.coerceIn(1, 50)
        return listOf(
            PersonalQueries.queryOp(
                RECORDS,
                listOf("_id", "sha1", "file_name", "remark", "content"),
                listOf(
                    "(file_name LIKE ? ESCAPE '\\' OR remark LIKE ? ESCAPE '\\' OR content LIKE ? ESCAPE '\\')" to
                        listOf(pattern, pattern, pattern),
                ),
                "_id DESC",
                cap,
                0,
                1_000,
            ),
            PersonalQueries.queryOp(
                SUMMARY,
                listOf("sha1", "summary_result"),
                listOf("summary_result LIKE ? ESCAPE '\\'" to listOf(pattern)),
                "_id DESC",
                cap,
                0,
                1_000,
            ),
            PersonalQueries.queryOp(
                OUTLINE_SUMMARY,
                emptyList(),
                listOf("summary_result LIKE ? ESCAPE '\\'" to listOf(pattern)),
                "_id DESC",
                cap,
                0,
                1_000,
            ),
            PersonalQueries.queryOp(
                SENTENCES,
                listOf("sha1", "speaker", "content"),
                listOf("content LIKE ? ESCAPE '\\'" to listOf(pattern)),
                "_id DESC",
                cap * 2,
                0,
                500,
            ),
            PersonalQueries.queryOp(
                TRANSCRIPTS,
                listOf("file_sha1", "polish_result", "original_content"),
                listOf(
                    "(polish_result LIKE ? ESCAPE '\\' OR original_content LIKE ? ESCAPE '\\')" to
                        listOf(pattern, pattern),
                ),
                "_id DESC",
                cap,
                0,
                1_500,
            ),
        )
    }

    /** 按 sha1 列表反查 records 表拿文件名。 */
    fun recordsBySha1Op(sha1s: List<String>): JsonObject {
        val unique = sha1s.distinct().take(SEARCH_MATCH_CAP)
        val placeholders = unique.joinToString(",") { "?" }
        return PersonalQueries.queryOp(
            RECORDS,
            listOf("_id", "sha1", "file_name", "remark"),
            listOf("sha1 IN ($placeholders)" to unique),
            "_id DESC",
            unique.size,
            0,
            500,
        )
    }

    data class TranscriptHit(
        val sha1: String,
        val fileName: String?,
        val field: String,
        val snippet: String,
    )

    /** 合并 5 表全文命中，按 sha1 去重并提取包含 [query] 的上下文片段。 */
    fun mergeSearchHits(
        query: String,
        recordsRows: List<Row>,
        summaryRows: List<Row>,
        outlineRows: List<Row>,
        sentenceRows: List<Row>,
        transcriptRows: List<Row>,
        sha1ToFileName: Map<String, String> = emptyMap(),
    ): List<TranscriptHit> {
        val names = HashMap<String, String>(sha1ToFileName)
        for (r in recordsRows) {
            val sha1 = r.text("sha1")?.takeIf { it.isNotBlank() } ?: continue
            val fn = r.text("file_name")?.takeIf { it.isNotBlank() } ?: continue
            names.putIfAbsent(sha1, fn)
        }
        val hits = LinkedHashMap<String, TranscriptHit>()
        fun addHit(sha1: String?, field: String, raw: String?) {
            val key = sha1?.trim()?.takeIf { it.isNotEmpty() } ?: return
            if (key in hits) return
            val plain =
                when (field) {
                    "摘要",
                    "大纲摘要" -> summary(raw)
                    else -> text(raw)
                }
            if (plain.isBlank()) return
            hits[key] = TranscriptHit(key, names[key], field, snippetAround(plain, query))
        }
        for (r in outlineRows) addHit(r.text("sha1"), "大纲摘要", outlineText(r))
        for (r in summaryRows) addHit(r.text("sha1"), "摘要", r.text("summary_result"))
        for (r in transcriptRows) {
            val body =
                r.text("polish_result")?.takeIf { it.isNotBlank() } ?: r.text("original_content")
            addHit(r.text("file_sha1"), "转写", body)
        }
        for (r in sentenceRows) addHit(r.text("sha1"), "转写", r.text("content"))
        for (r in recordsRows) {
            val body =
                listOfNotNull(r.text("remark"), r.text("content"), r.text("file_name"))
                    .firstOrNull { it.contains(query, ignoreCase = true) }
            addHit(r.text("sha1"), "备注", body)
        }
        return hits.values.toList()
    }

    internal fun snippetAround(text: String, query: String): String {
        val flat = text.singleLine()
        if (flat.length <= SNIPPET_CAP) return flat
        val idx = flat.indexOf(query, ignoreCase = true)
        if (idx < 0) {
            var end = SNIPPET_CAP.coerceAtMost(flat.length)
            if (
                end > 0 &&
                    end < flat.length &&
                    Character.isLowSurrogate(flat[end]) &&
                    Character.isHighSurrogate(flat[end - 1])
            ) {
                end--
            }
            return flat.substring(0, end) + "…"
        }
        var start = (idx - 40).coerceAtLeast(0)
        if (
            start > 0 &&
                start < flat.length &&
                Character.isLowSurrogate(flat[start]) &&
                Character.isHighSurrogate(flat[start - 1])
        ) {
            start--
        }
        var end = (start + SNIPPET_CAP).coerceAtMost(flat.length)
        if (
            end > start &&
                end < flat.length &&
                Character.isLowSurrogate(flat[end]) &&
                Character.isHighSurrogate(flat[end - 1])
        ) {
            end--
        }
        return (if (start > 0) "…" else "") +
            flat.substring(start, end) +
            if (end < flat.length) "…" else ""
    }

    internal fun outlineText(row: Row): String? =
        listOf("summary_result", "outline_summary", "outline_result", "content", "result")
            .firstNotNullOfOrNull { key -> row.text(key)?.trim()?.takeIf(String::isNotEmpty) }

    /** 录音机存的文字有的是纯文字、有的是 JSON：JSON 的话取出其中的文字（字符串值，去掉编号、时间这类），每段一行。 */
    fun text(value: String?): String {
        val raw = value?.trim().orEmpty()
        if (raw.isEmpty() || raw[0] != '{' && raw[0] != '[') return raw
        val element = runCatching { Json.parseToJsonElement(raw) }.getOrNull() ?: return raw
        val out = ArrayList<String>()
        fun walk(e: JsonElement) {
            when (e) {
                is JsonObject -> e.values.forEach(::walk)
                is JsonArray -> e.forEach(::walk)
                is JsonPrimitive ->
                    if (e.isString && looksLikeText(e.content)) out += e.content.trim()
            }
        }
        walk(element)
        return out.joinToString("\n")
    }

    /** 摘要：主题加正文（summaryContent，旧的在 resultContent），正文本身也可能是 JSON。不是 JSON 对象时按 [text] 取。 */
    fun summary(value: String?): String {
        val raw = value?.trim().orEmpty()
        val obj =
            runCatching { Json.parseToJsonElement(raw) as? JsonObject }.getOrNull()
                ?: return text(raw)
        fun field(key: String): String? =
            when (val e = obj[key]) {
                    null -> null
                    is JsonPrimitive -> if (e.isString) text(e.content) else null
                    else -> text(e.toString())
                }
                ?.trim()
                ?.takeIf(String::isNotEmpty)
        val body =
            field("summaryContent")
                ?: field("outlineContent")
                ?: field("resultContent")
                ?: field("outline")
        return listOfNotNull(field("theme")?.let { "主题：$it" }, body).joinToString("\n")
    }

    private val NOT_TEXT =
        Regex("[0-9a-fA-F-]{16,}|[0-9 :./TZ+-]+|[a-z]{2}([_-][A-Za-z]{2})?|https?://\\S+")

    private fun looksLikeText(s: String): Boolean = s.isNotBlank() && !NOT_TEXT.matches(s.trim())

    /**
     * 排成附在录音后面的几段：备注、大纲摘要、摘要、转写（优先 `polish_result` 与逐句转写，其次 `original_content`，最后 records
     * 表里的）。都没有时返回一句说明。
     */
    fun format(
        record: Row,
        summary: List<Row>,
        sentences: List<Row>,
        transcripts: List<Row>,
        outlineSummary: List<Row> = emptyList(),
    ): String {
        val parts = ArrayList<String>()
        record.text("remark")?.trim()?.takeIf(String::isNotEmpty)?.let {
            parts += "录音机备注：" + PersonalQueries.clip(it, 500)
        }
        outlineSummary
            .firstNotNullOfOrNull { summary(outlineText(it)).takeIf(String::isNotEmpty) }
            ?.let { parts += "录音机大纲摘要：\n" + PersonalQueries.clip(it, SUMMARY_CAP, full = true) }
        summary
            .firstNotNullOfOrNull { summary(it.text("summary_result")).takeIf(String::isNotEmpty) }
            ?.let { parts += "录音机摘要：\n" + PersonalQueries.clip(it, SUMMARY_CAP, full = true) }
        val polished = transcripts.firstNotNullOfOrNull {
            text(it.text("polish_result")).takeIf(String::isNotEmpty)
        }
        val bySentence =
            sentences
                .mapNotNull { r ->
                    val said =
                        text(r.text("content")).replace('\n', ' ').trim().takeIf(String::isNotEmpty)
                            ?: return@mapNotNull null
                    r.text("speaker")?.trim()?.takeIf(String::isNotEmpty)?.let {
                        (if (it.all(Char::isDigit)) "说话人$it" else it) + "：" + said
                    } ?: said
                }
                .joinToString("\n")
        val transcript =
            polished
                ?: bySentence.ifEmpty {
                    transcripts.firstNotNullOfOrNull {
                        text(it.text("original_content")).takeIf(String::isNotEmpty)
                    } ?: text(record.text("content"))
                }
        if (transcript.isNotEmpty()) {
            val cut =
                if (polished == null && sentences.size >= SENTENCE_ROWS) "（只取了前 $SENTENCE_ROWS 句）"
                else ""
            parts +=
                "录音机转写$cut：\n" +
                    PersonalQueries.clip(transcript, PersonalQueries.ITEM_MAX, full = true)
        }
        return parts.joinToString("\n").ifEmpty { "录音机里这条录音没有备注、摘要或转写。" }
    }
}
