package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.DraftRecords
import com.dzshzx.zeta.core.PrefStore
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import java.io.File
import java.io.IOException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

/**
 * `hubDir/zeta.json` 中的单条类型化设置项，格式严格对齐 `hub/settings/store.go`：`{"t":类型,"v":值}`。
 *
 * 类型标记：`s`（字符串）、`i`（32 位整数）、`l`（64 位整数）、`b`（布尔）、`set`（字符串数组）；文件里原有其他合法类型（如 `f`）在合并写入时原样保留。
 */
data class HubJsonEntry(val type: String, val value: JsonElement) {
    fun toJsonObject(): JsonObject = buildJsonObject {
        put("t", type)
        put("v", value)
    }

    companion object {
        const val TYPE_STRING = "s"
        const val TYPE_INT = "i"
        const val TYPE_LONG = "l"
        const val TYPE_BOOL = "b"
        const val TYPE_SET = "set"

        fun string(v: String) = HubJsonEntry(TYPE_STRING, JsonPrimitive(v))

        fun int(v: Int) = HubJsonEntry(TYPE_INT, JsonPrimitive(v))

        fun long(v: Long) = HubJsonEntry(TYPE_LONG, JsonPrimitive(v))

        fun bool(v: Boolean) = HubJsonEntry(TYPE_BOOL, JsonPrimitive(v))

        fun stringSet(values: List<String>) =
            HubJsonEntry(TYPE_SET, buildJsonArray { values.forEach { add(JsonPrimitive(it)) } })

        /** 从顶层 JSON 项解码 `{"t":...,"v":...}`；结构不合要求时返回 null（对齐 `store.go` 跳过坏项）。 */
        fun fromJson(element: JsonElement): HubJsonEntry? {
            val obj = element as? JsonObject ?: return null
            val type =
                (obj["t"] as? JsonPrimitive)
                    ?.takeIf { it.isString }
                    ?.contentOrNull
                    ?.takeIf { it.isNotEmpty() } ?: return null
            val value = obj["v"]?.takeIf { it !is JsonNull } ?: return null
            return HubJsonEntry(type, value)
        }
    }
}

/** 读写共用中枢设置文件 `hubDir/zeta.json`：原子写入（先写同目录临时文件并落盘再 rename），保留未知键，支持写后回读核对。 */
object HubJsonStore {
    const val FILE_NAME = "zeta.json"

    private val json = Json { ignoreUnknownKeys = false }

    fun fileIn(hubDir: File): File = File(hubDir, FILE_NAME)

    /** 读取已有条目；文件不存在时返回空表，读取或解析失败抛出 [IOException]。 */
    fun readEntries(file: File): LinkedHashMap<String, HubJsonEntry> {
        if (!file.exists()) return LinkedHashMap()
        if (!file.isFile) throw IOException("not a regular file: ${file.path}")
        val text = file.readText(Charsets.UTF_8)
        val root =
            runCatching { json.parseToJsonElement(text) as? JsonObject }.getOrNull()
                ?: throw IOException("invalid JSON object in ${file.path}")
        val out = LinkedHashMap<String, HubJsonEntry>()
        for ((key, raw) in root) {
            HubJsonEntry.fromJson(raw)?.let { out[key] = it }
        }
        return out
    }

    /** 原子写入 `file`：确保父目录存在，先写同目录临时文件并 `sync`，再原子替换为目标文件。 */
    fun writeAtomic(file: File, entries: Map<String, HubJsonEntry>) {
        val root = buildJsonObject {
            for ((key, entry) in entries) {
                put(key, entry.toJsonObject())
            }
        }
        writeFileAtomic(file, root.toString().toByteArray(Charsets.UTF_8))
    }

    /** 比较两条 [HubJsonEntry] 是否语义完全一致（类型相同且解码后的值相等）。 */
    fun entriesEqual(a: HubJsonEntry?, b: HubJsonEntry?): Boolean {
        if (a == null || b == null || a.type != b.type) return false
        return when (a.type) {
            HubJsonEntry.TYPE_STRING -> a.stringValue() == b.stringValue()
            HubJsonEntry.TYPE_BOOL -> a.boolValue() == b.boolValue()
            HubJsonEntry.TYPE_INT -> a.intValue() == b.intValue()
            HubJsonEntry.TYPE_LONG -> a.longValue() == b.longValue()
            HubJsonEntry.TYPE_SET -> a.stringSetValue() == b.stringSetValue()
            else -> a.value == b.value
        }
    }

    private fun HubJsonEntry.stringValue(): String? =
        (value as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull

    private fun HubJsonEntry.boolValue(): Boolean? =
        (value as? JsonPrimitive)?.takeUnless { it.isString }?.booleanOrNull

    private fun HubJsonEntry.intValue(): Int? =
        (value as? JsonPrimitive)?.takeUnless { it.isString }?.intOrNull

    private fun HubJsonEntry.longValue(): Long? =
        (value as? JsonPrimitive)?.takeUnless { it.isString }?.longOrNull

    private fun HubJsonEntry.stringSetValue(): List<String>? {
        val array = value as? JsonArray ?: return null
        val out = ArrayList<String>(array.size)
        for (item in array) {
            val s = (item as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull ?: return null
            out += s
        }
        return out
    }
}

/**
 * Android 端输入草稿一次性迁往共用中枢的存盘文件（`hubDir/zeta_drafts.json` 与 `hubDir/drafts/`）。
 *
 * 只能在 `zeta-hub` 拉起之前调用：中枢拉起后把草稿文件读进内存并自行维护。严格遵循「读旧 → 原子写新 → 回读逐项与图片字节核对一致 → 写完成标记」，
 * 任何写入失败或核对不一致均绝不写完成标记，通过 [DiagLog.warn] 记录原因，下次拉起中枢前重跑。
 */
object HubMigration {
    /** 输入草稿迁移完成标记（存在 `zeta.xml`）。 */
    const val KEY_MIGRATED_DRAFTS = "hubMigratedDrafts"

    /** 共用中枢草稿存盘文件名（对应 `hub/settings/drafts.go`）。 */
    const val DRAFTS_FILE_NAME = "zeta_drafts.json"

    /** 共用中枢草稿图片目录名（对应 `hub/settings/drafts.go`）。 */
    const val DRAFTS_IMAGE_DIR = "drafts"

    private val DraftImageName = Regex("[A-Za-z0-9-]{1,64}")

    private val diskLock = Any()

    sealed interface Result {
        data object AlreadyMigrated : Result

        data object Migrated : Result

        data class Failed(val reason: String) : Result
    }

    /**
     * 将旧 `zeta_drafts`（[draftPrefs]）与旧草稿图片目录（[oldImageDir]）中的输入草稿规整后迁移到 [hubDir]/zeta_drafts.json 与
     * [hubDir]/drafts/。幂等：若 [KEY_MIGRATED_DRAFTS] 已为 `true` 则直接跳过； 严格「读旧 → 原子写新 → 回读逐项与图片字节核对一致 →
     * 写标记」，保留旧数据不删。
     */
    fun migrateDrafts(
        prefs: PrefStore,
        draftPrefs: PrefStore,
        oldImageDir: File,
        hubDir: File,
        writer: (File, Map<String, HubJsonEntry>) -> Unit = HubJsonStore::writeAtomic,
        reader: (File) -> Map<String, HubJsonEntry> = HubJsonStore::readEntries,
    ): Result {
        if (prefs.getBoolean(KEY_MIGRATED_DRAFTS, false)) return Result.AlreadyMigrated
        return synchronized(diskLock) {
            if (prefs.getBoolean(KEY_MIGRATED_DRAFTS, false))
                return@synchronized Result.AlreadyMigrated
            runDraftsMigration(prefs, draftPrefs, oldImageDir, hubDir, writer, reader)
        }
    }

    private fun runDraftsMigration(
        prefs: PrefStore,
        draftPrefs: PrefStore,
        oldImageDir: File,
        hubDir: File,
        writer: (File, Map<String, HubJsonEntry>) -> Unit,
        reader: (File) -> Map<String, HubJsonEntry>,
    ): Result {
        val kept =
            DraftRecords.fit(DraftRecords.decode(draftPrefs.getString(ComposerDrafts.KEY, null)))
        if (kept.isEmpty()) {
            return if (prefs.edit().putBoolean(KEY_MIGRATED_DRAFTS, true).commit()) {
                DiagLog.info(DiagTopic.App, "输入草稿为空，直接标记迁移完成")
                Result.Migrated
            } else {
                failDrafts("commit drafts migration marker failed")
            }
        }
        val target = File(hubDir, DRAFTS_FILE_NAME)
        val existing = runCatching {
            reader(target)
        }
            .getOrElse { err ->
                return failDrafts("read existing zeta_drafts.json failed", err)
            }
        val encoded = DraftRecords.encode(kept)
        val merged =
            LinkedHashMap(existing).apply { put(ComposerDrafts.KEY, HubJsonEntry.string(encoded)) }
        runCatching { writer(target, merged) }
            .onFailure { err ->
                return failDrafts("write zeta_drafts.json failed", err)
            }
        val copiedImages = runCatching {
            copyDraftImages(kept, oldImageDir, File(hubDir, DRAFTS_IMAGE_DIR))
        }
            .getOrElse { err ->
                return failDrafts("copy draft images failed", err)
            }
        val verifyProblem = verifyDraftsMigration(target, merged, kept, copiedImages, reader)
        if (verifyProblem != null) return failDrafts(verifyProblem)
        if (!prefs.edit().putBoolean(KEY_MIGRATED_DRAFTS, true).commit()) {
            return failDrafts("commit drafts migration marker failed")
        }
        DiagLog.info(
            DiagTopic.App,
            "输入草稿迁移完成，共写入 ${kept.size} 份草稿、${copiedImages.size} 张图片",
        )
        return Result.Migrated
    }

    private fun copyDraftImages(
        kept: List<DraftRecord>,
        oldImageDir: File,
        newImageDir: File,
    ): Map<String, Pair<File, File>> {
        val ids =
            kept
                .flatMap { it.images }
                .map { it.id }
                .filter { DraftImageName.matches(it) }
                .distinct()
        val copied = LinkedHashMap<String, Pair<File, File>>()
        for (id in ids) {
            val src = File(oldImageDir, id)
            if (!src.isFile) continue
            val dst = File(newImageDir, id)
            writeFileAtomic(dst, src.readBytes())
            copied[id] = src to dst
        }
        return copied
    }

    private fun verifyDraftsMigration(
        target: File,
        merged: Map<String, HubJsonEntry>,
        kept: List<DraftRecord>,
        copiedImages: Map<String, Pair<File, File>>,
        reader: (File) -> Map<String, HubJsonEntry>,
    ): String? {
        val reread = runCatching {
            reader(target)
        }
            .getOrElse { err ->
                return "reread zeta_drafts.json failed: ${err.message ?: err.javaClass.simpleName}"
            }
        val mismatch = findMismatch(merged, reread)
        if (mismatch != null) return "verify mismatch on key '$mismatch'"
        val raw =
            (reread[ComposerDrafts.KEY]?.value as? JsonPrimitive)
                ?.takeIf { it.isString }
                ?.contentOrNull
        if (DraftRecords.decode(raw) != kept) return "decoded drafts mismatch"
        return verifyDraftImages(copiedImages)
    }

    private fun verifyDraftImages(copiedImages: Map<String, Pair<File, File>>): String? {
        for ((id, pair) in copiedImages) {
            val (src, dst) = pair
            val same = runCatching {
                dst.isFile && src.readBytes().contentEquals(dst.readBytes())
            }
                .getOrDefault(false)
            if (!same) return "verify image '$id' byte mismatch"
        }
        return null
    }

    private fun failDrafts(reason: String, err: Throwable? = null): Result.Failed {
        val detail =
            if (err == null) reason else "$reason: ${err.message ?: err.javaClass.simpleName}"
        DiagLog.warn(DiagTopic.App, "输入草稿迁移失败（未写完成标记）：$detail")
        return Result.Failed(detail)
    }

    private fun findMismatch(
        expected: Map<String, HubJsonEntry>,
        actual: Map<String, HubJsonEntry>,
    ): String? {
        for ((key, want) in expected) {
            if (!HubJsonStore.entriesEqual(want, actual[key])) return key
        }
        return null
    }
}
