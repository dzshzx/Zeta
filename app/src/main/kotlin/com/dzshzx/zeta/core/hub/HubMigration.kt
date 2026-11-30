package com.dzshzx.zeta.core.hub

import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.DraftRecord
import com.dzshzx.zeta.core.DraftRecords
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.PrefStore
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.SessionSort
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
 * Android 端用户数据一次性迁往共用中枢的存盘文件（`hubDir/zeta.json`、`hubDir/zeta_drafts.json` 与 `hubDir/drafts/`）。
 *
 * 只能在 `zeta-hub` 拉起之前调用：中枢拉起后把这些文件读进内存、整份存盘，之后再写会被它覆盖（运行期的改动经 [HubSettingsSync] 推给它）。 严格遵循「读旧 →
 * 原子写新 → 回读逐项核对一致 → 写完成标记」，并保留旧 `zeta.xml` 数据不删；任何写入失败或核对不一致均绝不写完成标记，通过 [DiagLog.warn]
 * 记录原因，旧数据还在，修好后下次拉起中枢前重跑。
 */
object HubMigration {
    /** 设备清单与归属共用中枢的设置迁移完成标记（存在 `zeta.xml`）。 */
    const val KEY_MIGRATED_SETTINGS = "hubMigratedSettings"

    /** 置顶会话迁移完成标记（存在 `zeta.xml`）。 */
    const val KEY_MIGRATED_PINS = "hubMigratedPins"

    /** 输入草稿迁移完成标记（存在 `zeta.xml`）。 */
    const val KEY_MIGRATED_DRAFTS = "hubMigratedDrafts"

    /** 共用中枢草稿存盘文件名（对应 `hub/settings/drafts.go`）。 */
    const val DRAFTS_FILE_NAME = "zeta_drafts.json"

    /** 共用中枢草稿图片目录名（对应 `hub/settings/drafts.go`）。 */
    const val DRAFTS_IMAGE_DIR = "drafts"

    /** 置顶会话在 `zeta.xml` 与 `hubDir/zeta.json` 中的键名。 */
    const val KEY_PINNED_SESSIONS = "pinnedSessions"

    /** 归属共用中枢的旧 `zeta.xml` 键集合。 */
    val HUB_OWNED_PREF_KEYS: Set<String> =
        setOf(
            "remoteHosts",
            "backend",
            "paneAll",
            "sessionSort",
            "dark",
            "autoLoadRemoteImages",
            "autoUpdateCheck",
            "updateCheckedAt",
            "updateNotified",
            "remoteClaude",
            "autoCompact",
            "autoCompactPercent",
            "autoTitle",
        )

    /** 改动后（含备份导入）要经 [HubSettingsSync] 推给 `zeta-hub` 的 `zeta.xml` 键集合（含置顶会话；设备清单直走中枢单项 RPC）。 */
    val HUB_SYNC_PREF_KEYS: Set<String> = HUB_OWNED_PREF_KEYS - "remoteHosts" + KEY_PINNED_SESSIONS

    private const val KEY_HUB_SESSION_SORT = "desktopSessionSort"
    private const val HUB_SORT_MANUAL = "manual"
    private const val OLD_HARNESS_ITEM = "harness"
    private const val NEW_HARNESS_ITEM = "defaultHarness"
    private val DraftImageName = Regex("[A-Za-z0-9-]{1,64}")

    private val diskLock = Any()

    sealed interface Result {
        data object AlreadyMigrated : Result

        data object Migrated : Result

        data class Failed(val reason: String) : Result
    }

    /**
     * 将旧 `zeta.xml`（[prefs]）中的设备清单与归属共用中枢的设置迁移到 [hubDir]/zeta.json。 幂等：若 [KEY_MIGRATED_SETTINGS] 已为
     * `true` 则直接跳过。
     */
    fun migrateSettings(
        prefs: PrefStore,
        hubDir: File,
        writer: (File, Map<String, HubJsonEntry>) -> Unit = HubJsonStore::writeAtomic,
        reader: (File) -> Map<String, HubJsonEntry> = HubJsonStore::readEntries,
    ): Result {
        if (prefs.getBoolean(KEY_MIGRATED_SETTINGS, false)) return Result.AlreadyMigrated
        return synchronized(diskLock) {
            if (prefs.getBoolean(KEY_MIGRATED_SETTINGS, false))
                return@synchronized Result.AlreadyMigrated
            runMigration(prefs, hubDir, writer, reader)
        }
    }

    private fun runMigration(
        prefs: PrefStore,
        hubDir: File,
        writer: (File, Map<String, HubJsonEntry>) -> Unit,
        reader: (File) -> Map<String, HubJsonEntry>,
    ): Result {
        val target = HubJsonStore.fileIn(hubDir)
        val existing = runCatching {
            reader(target)
        }
            .getOrElse { err ->
                return fail("read existing zeta.json failed", err)
            }
        val migrated = extractHubEntries(prefs.all)
        val merged = LinkedHashMap(existing).apply { putAll(migrated) }
        runCatching { writer(target, merged) }
            .onFailure { err ->
                return fail("write zeta.json failed", err)
            }
        val reread = runCatching {
            reader(target)
        }
            .getOrElse { err ->
                return fail("reread zeta.json failed", err)
            }
        val mismatch = findMismatch(merged, reread)
        if (mismatch != null) return fail("verify mismatch on key '$mismatch'")
        if (!prefs.edit().putBoolean(KEY_MIGRATED_SETTINGS, true).commit()) {
            return fail("commit migration marker failed")
        }
        DiagLog.info(DiagTopic.App, "设备清单与中枢设置迁移完成，共写入 ${migrated.size} 项")
        return Result.Migrated
    }

    /**
     * 将旧 `zeta.xml`（[prefs]）中的置顶会话（`pinnedSessions`）规整去重排序后迁移到 [hubDir]/zeta.json。 幂等：若
     * [KEY_MIGRATED_PINS] 已为 `true` 则直接跳过；严格「读旧 → 原子写新 → 回读逐项核对一致 → 写标记」，保留旧数据不删。
     */
    fun migratePins(
        prefs: PrefStore,
        hubDir: File,
        writer: (File, Map<String, HubJsonEntry>) -> Unit = HubJsonStore::writeAtomic,
        reader: (File) -> Map<String, HubJsonEntry> = HubJsonStore::readEntries,
    ): Result {
        if (prefs.getBoolean(KEY_MIGRATED_PINS, false)) return Result.AlreadyMigrated
        return synchronized(diskLock) {
            if (prefs.getBoolean(KEY_MIGRATED_PINS, false))
                return@synchronized Result.AlreadyMigrated
            runPinsMigration(prefs, hubDir, writer, reader)
        }
    }

    private fun runPinsMigration(
        prefs: PrefStore,
        hubDir: File,
        writer: (File, Map<String, HubJsonEntry>) -> Unit,
        reader: (File) -> Map<String, HubJsonEntry>,
    ): Result {
        val target = HubJsonStore.fileIn(hubDir)
        val existing = runCatching {
            reader(target)
        }
            .getOrElse { err ->
                return failPins("read existing zeta.json failed", err)
            }
        val normalized = normalizePins(prefs.getStringSet(KEY_PINNED_SESSIONS, null).orEmpty())
        val expectedEntry = HubJsonEntry.stringSet(normalized)
        val merged = LinkedHashMap(existing).apply { put(KEY_PINNED_SESSIONS, expectedEntry) }
        runCatching { writer(target, merged) }
            .onFailure { err ->
                return failPins("write zeta.json failed", err)
            }
        val reread = runCatching {
            reader(target)
        }
            .getOrElse { err ->
                return failPins("reread zeta.json failed", err)
            }
        val mismatch = findMismatch(merged, reread)
        if (mismatch != null) return failPins("verify mismatch on key '$mismatch'")
        if (!prefs.edit().putBoolean(KEY_MIGRATED_PINS, true).commit()) {
            return failPins("commit pins migration marker failed")
        }
        DiagLog.info(DiagTopic.App, "置顶会话迁移完成，共写入 ${normalized.size} 项")
        return Result.Migrated
    }

    private fun failPins(reason: String, err: Throwable? = null): Result.Failed {
        val detail =
            if (err == null) reason else "$reason: ${err.message ?: err.javaClass.simpleName}"
        DiagLog.warn(DiagTopic.App, "置顶会话迁移失败（未写完成标记）：$detail")
        return Result.Failed(detail)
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

    /** 将置顶会话键集合规整：去掉首尾空白与空项、去重并稳定排序。 */
    internal fun normalizePins(pins: Collection<String>): List<String> =
        pins.asSequence().map { it.trim() }.filter { it.isNotEmpty() }.distinct().sorted().toList()

    private fun fail(reason: String, err: Throwable? = null): Result.Failed {
        val detail =
            if (err == null) reason else "$reason: ${err.message ?: err.javaClass.simpleName}"
        DiagLog.warn(DiagTopic.App, "设备清单与中枢设置迁移失败（未写完成标记）：$detail")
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

    /** 从旧 `zeta.xml` 快照 [all] 中提取应写入 `hubDir/zeta.json` 的类型化条目。 */
    internal fun extractHubEntries(all: Map<String, *>): LinkedHashMap<String, HubJsonEntry> {
        val out = LinkedHashMap<String, HubJsonEntry>()
        putStringEntries(all, out)
        putScalarEntries(all, out)
        extractRemoteClaudeEntries(all)?.let { out["remoteClaude"] = HubJsonEntry.stringSet(it) }
        return out
    }

    private fun putStringEntries(all: Map<String, *>, out: MutableMap<String, HubJsonEntry>) {
        (all["remoteHosts"] as? String)?.let { raw ->
            out["remoteHosts"] = HubJsonEntry.string(RemoteHosts.encode(RemoteHosts.decode(raw)))
        }
        (all["localName"] as? String)
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
            ?.let { out["localName"] = HubJsonEntry.string(it) }
        (all["cwd"] as? String)
            ?.trim()
            ?.takeIf { it.startsWith("/") }
            ?.let { out["localCwd"] = HubJsonEntry.string(it) }
        (all["backend"] as? String)
            ?.takeIf { it.isNotEmpty() }
            ?.let {
                out["backend"] = HubJsonEntry.string(it)
            }
        (all["sessionSort"] as? String)?.let {
            out[KEY_HUB_SESSION_SORT] = HubJsonEntry.string(normalizeHubSessionSort(it))
        }
    }

    private fun putScalarEntries(all: Map<String, *>, out: MutableMap<String, HubJsonEntry>) {
        (all["paneAll"] as? Boolean)?.let { out["paneAll"] = HubJsonEntry.bool(it) }
        if ("dark" in all) {
            (all["dark"] as? Boolean)?.let { out["dark"] = HubJsonEntry.bool(it) }
        }
        (all["autoLoadRemoteImages"] as? Boolean)?.let {
            out["autoLoadRemoteImages"] = HubJsonEntry.bool(it)
        }
        (all["autoUpdateCheck"] as? Boolean)?.let {
            out["autoUpdateCheck"] = HubJsonEntry.bool(it)
        }
        (all["updateCheckedAt"] as? Number)?.let {
            out["updateCheckedAt"] = HubJsonEntry.long(it.toLong())
        }
        (all["updateNotified"] as? Number)?.let {
            out["updateNotified"] = HubJsonEntry.int(it.toInt())
        }
    }

    private fun extractRemoteClaudeEntries(all: Map<String, *>): List<String>? {
        val rawSet = (all["remoteClaude"] as? Set<*>)?.filterIsInstance<String>()
        val hasLocalPref =
            "autoCompact" in all ||
                "autoCompactPercent" in all ||
                "autoTitle" in all ||
                OLD_HARNESS_ITEM in all
        if (rawSet == null && !hasLocalPref) return null
        val map = normalizeRemoteClaudePairs(rawSet.orEmpty())
        (all[OLD_HARNESS_ITEM] as? String)?.let { h ->
            map.putIfAbsent("${Backends.LOCAL}/$NEW_HARNESS_ITEM", Harnesses.normalize(h))
        }
        (all["autoCompact"] as? Boolean)?.let {
            map.putIfAbsent("${Backends.LOCAL}/autoCompact", it.toString())
        }
        (all["autoCompactPercent"] as? Int)
            ?.takeIf { it in 1..100 }
            ?.let {
                map.putIfAbsent("${Backends.LOCAL}/autoCompactPercent", it.toString())
            }
        (all["autoTitle"] as? Boolean)?.let {
            map.putIfAbsent("${Backends.LOCAL}/autoTitle", it.toString())
        }
        return map.entries.sortedBy { it.key }.map { "${it.key}=${it.value}" }
    }

    /**
     * 将旧 `remoteClaude` 键值规范为共用中枢格式：`<backend>/harness` 与本机 `harness` 统一转为
     * `<backend>/defaultHarness`。
     */
    internal fun normalizeRemoteClaudePairs(
        entries: Collection<String>,
    ): LinkedHashMap<String, String> {
        val legacyHarness = LinkedHashMap<String, String>()
        val normalized = LinkedHashMap<String, String>()
        for (entry in entries) {
            val parts = entry.split('=', limit = 2)
            if (parts.size != 2) continue
            val key = parts[0]
            val value = parts[1]
            when {
                key == OLD_HARNESS_ITEM ->
                    legacyHarness["${Backends.LOCAL}/$NEW_HARNESS_ITEM"] =
                        Harnesses.normalize(value)
                key.endsWith("/$OLD_HARNESS_ITEM") -> {
                    val backend = key.removeSuffix("/$OLD_HARNESS_ITEM")
                    if (backend.isNotEmpty()) {
                        legacyHarness["$backend/$NEW_HARNESS_ITEM"] = Harnesses.normalize(value)
                    }
                }
                key == NEW_HARNESS_ITEM ->
                    normalized["${Backends.LOCAL}/$NEW_HARNESS_ITEM"] = Harnesses.normalize(value)
                key.endsWith("/$NEW_HARNESS_ITEM") -> normalized[key] = Harnesses.normalize(value)
                else -> normalized[key] = value
            }
        }
        for ((key, value) in legacyHarness) {
            normalized.putIfAbsent(key, value)
        }
        return normalized
    }

    private fun normalizeHubSessionSort(raw: String): String =
        if (raw == HUB_SORT_MANUAL) HUB_SORT_MANUAL else SessionSort.of(raw).key
}
