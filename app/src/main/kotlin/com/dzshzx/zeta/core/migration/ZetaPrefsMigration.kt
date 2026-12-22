package com.dzshzx.zeta.core.migration

import android.content.Context
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.hub.moveReplacing
import java.io.BufferedInputStream
import java.io.ByteArrayInputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.channels.FileChannel
import java.nio.file.Files
import java.nio.file.LinkOption
import java.nio.file.Path
import java.nio.file.StandardOpenOption
import java.util.Locale
import javax.xml.XMLConstants
import javax.xml.parsers.DocumentBuilderFactory
import javax.xml.parsers.SAXParser
import javax.xml.parsers.SAXParserFactory
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.w3c.dom.Element
import org.w3c.dom.Node
import org.xml.sax.Attributes
import org.xml.sax.EntityResolver
import org.xml.sax.InputSource
import org.xml.sax.SAXException
import org.xml.sax.ext.LexicalHandler
import org.xml.sax.helpers.DefaultHandler

/** 迁移事务的 4 个可注入崩溃检查点，供崩溃恢复对抗单测覆验字节等价恢复。 */
internal enum class MigrationCheckpoint {
    AFTER_BACKUP,
    AFTER_TEMP_WRITE,
    AFTER_COMMIT_RENAME,
    BEFORE_COMMIT_LOG,
}

/** `zeta.xml` 迁移执行结果。 */
internal sealed interface MigrationResult {
    /** 全新安装，磁盘尚无 `zeta.xml`。 */
    data object NoFile : MigrationResult

    /** `zeta.xml` 已提交为 schema v2 且状态洁净，未发生任何重写。 */
    data object AlreadyUpToDate : MigrationResult

    /** 本次成功从 v1 原子升级至 schema v2 并生成不可变 `.pre-v2.bak`。 */
    data object Migrated : MigrationResult

    /** 崩溃发生在提交重命名之后：核验 `zeta.xml` 已是 v2 后跳过回放，仅补齐提交日志并清理残余临时文件。 */
    data object RecoveredCommitted : MigrationResult
}

/** Fail-closed 迁移异常：发生时原 `zeta.xml` 保持字节不变。 */
internal class MigrationException(message: String, cause: Throwable? = null) :
    RuntimeException(message, cause)

/**
 * Android 侧唯一的 v1 → v2 迁移管线，同时服务：
 * 1. `ZetaApp.onCreate()` 全变体最早期同步迁移 `shared_prefs/zeta.xml`（阻断 `ScheduleReceiver` 冷启动绕过）；
 * 2. `SettingsBackupCore` 导入 `version == 1` SAF 备份复用同一数据转换管线。
 *
 * 全部 Android 侧 v1 `"claude"` 迁移字面量唯一收口于本模块 [LEGACY_CLAUDE_HARNESS]。
 */
internal object ZetaPrefsMigration {
    /** 唯一收口的 Android v1 遗留工具字面量：旧任务/规则迁移时显式补齐此值并禁用归档，绝不静默改写为其他工具。 */
    internal const val LEGACY_CLAUDE_HARNESS = "claude"

    const val KEY_SCHEMA_VERSION = "schemaVersion"
    const val SCHEMA_VERSION_V1 = 1
    const val SCHEMA_VERSION_V2 = 2

    private const val KEY_SCHEDULED_TASKS = "scheduledTasks"
    private const val KEY_NOTIFY_RULES = "notifyRules"
    private const val KEY_ASSISTANT_HARNESS = "assistantHarness"

    const val BACKUP_SUFFIX = ".pre-v2.bak"
    const val TEMP_SUFFIX = ".v2.tmp"
    const val COMMIT_LOG_SUFFIX = ".v2.committed"
    const val LOCK_SUFFIX = ".migrate.lock"

    private val processLock = Any()
    private val strictJson = Json { isLenient = false }

    @Volatile internal var lastStartupError: Throwable? = null

    /**
     * 在 `ZetaApp.onCreate()` 最早期同步执行 `zeta.xml` 迁移（先于 `SharedPreferences` 加载、组件回调与任何
     * BroadcastReceiver/Service）。损坏或高版本文件按 fail-closed 保留原文件不变并记录诊断日志。
     */
    fun migrateOnStartup(context: Context): Result<MigrationResult> {
        val base = context.applicationContext ?: context
        val prefsFile = File(File(base.dataDir, "shared_prefs"), "${Settings.FILE}.xml")
        val outcome = runCatching { migratePrefsFile(prefsFile) }
        outcome.onSuccess { res ->
            lastStartupError = null
            if (res == MigrationResult.Migrated || res == MigrationResult.RecoveredCommitted) {
                ZetaRuntime.ifCreated()?.let { rt ->
                    rt.schedules.invalidateCache()
                    rt.notifyRules.invalidateCache()
                }
            }
        }
        outcome.onFailure { err ->
            lastStartupError = err
            try {
                DiagLog.warn(
                    DiagTopic.App,
                    "zeta.xml v2 迁移已 fail-closed 保留原文件：${err.message ?: err.javaClass.simpleName}",
                )
            } catch (_: Throwable) {}
        }
        return outcome
    }

    /**
     * 事务性迁移指定 `zeta.xml` 文件：
     * - 全新安装无文件返回 [MigrationResult.NoFile]，不建空文件；
     * - 已提交 `schemaVersion == 2` 且无残余临时文件时零写入返回 [MigrationResult.AlreadyUpToDate]（inode/mtime 不变）；
     * - 崩溃恢复重放前先核验 `zeta.xml` 是否已提交 `schemaVersion == 2`，防回滚窗口期新写入；
     * - 生成不可变 `.pre-v2.bak`，通过临时文件 + fsync + 原子重命名提交，损坏/高版本/只读目录一律 fail-closed。
     */
    fun migratePrefsFile(
        prefsFile: File,
        checkpointHook: (MigrationCheckpoint) -> Unit = {},
    ): MigrationResult {
        val parent =
            prefsFile.parentFile
                ?: throw MigrationException("cannot resolve parent dir: ${prefsFile.path}")
        val backupFile = File(parent, "${prefsFile.name}$BACKUP_SUFFIX")
        val tempFile = File(parent, "${prefsFile.name}$TEMP_SUFFIX")
        val commitFile = File(parent, "${prefsFile.name}$COMMIT_LOG_SUFFIX")
        val lockFile = File(parent, "${prefsFile.name}$LOCK_SUFFIX")

        // 快路径：无文件直接返回；已提交 v2 且状态洁净时零写入返回，保证重复运行 0 字节差异且不碰 inode/mtime。
        if (!prefsFile.exists() && !backupFile.exists() && !tempFile.exists()) {
            return MigrationResult.NoFile
        }
        if (prefsFile.isFile && !tempFile.exists() && isCommitLogV2(commitFile)) {
            if (SharedPrefsXmlCodec.scanSchemaVersionFast(prefsFile) == SCHEMA_VERSION_V2) {
                return MigrationResult.AlreadyUpToDate
            }
        }

        return synchronized(processLock) {
            withExclusiveFileLock(lockFile) {
                migrateLocked(
                    prefsFile = prefsFile,
                    parent = parent,
                    backupFile = backupFile,
                    tempFile = tempFile,
                    commitFile = commitFile,
                    checkpointHook = checkpointHook,
                )
            }
        }
    }

    private fun isCommitLogV2(commitFile: File): Boolean =
        try {
            commitFile.isFile &&
                commitFile.length() in 1L..64L &&
                commitFile.readText(Charsets.UTF_8).trim() ==
                    "$KEY_SCHEMA_VERSION=$SCHEMA_VERSION_V2"
        } catch (_: IOException) {
            false
        }

    private fun migrateLocked(
        prefsFile: File,
        parent: File,
        backupFile: File,
        tempFile: File,
        commitFile: File,
        checkpointHook: (MigrationCheckpoint) -> Unit,
    ): MigrationResult {
        val sourceBytes: ByteArray
        if (!prefsFile.exists()) {
            if (!backupFile.exists()) {
                tempFile.delete()
                return MigrationResult.NoFile
            }
            sourceBytes = readBytesStrict(backupFile)
        } else {
            sourceBytes = readBytesStrict(prefsFile)
        }

        val entries = SharedPrefsXmlCodec.parse(sourceBytes)
        val version = readSchemaVersionStrict(entries)

        // 崩溃恢复重放前先核验目标 zeta.xml 是否已提交 schemaVersion == 2：已提交绝不回放 .pre-v2.bak 或重写 zeta.xml。
        if (prefsFile.exists() && version == SCHEMA_VERSION_V2) {
            var recovered = false
            if (tempFile.exists()) {
                if (!tempFile.delete()) {
                    throw MigrationException("cannot remove stale temp file: ${tempFile.path}")
                }
                recovered = true
            }
            if (!commitFile.isFile) {
                writeCommitLog(commitFile, parent)
                recovered = true
            }
            return if (recovered) MigrationResult.RecoveredCommitted
            else MigrationResult.AlreadyUpToDate
        }

        // 先在内存中完成全部校验与 v1 -> v2 转换，任何损坏输入都在触碰磁盘前 fail-closed 退出。
        val migratedEntries = migratePrefsEntriesV1ToV2(entries)
        val v2Bytes = SharedPrefsXmlCodec.encode(migratedEntries)
        val verifiedVersion = readSchemaVersionStrict(SharedPrefsXmlCodec.parse(v2Bytes))
        if (verifiedVersion != SCHEMA_VERSION_V2) {
            throw MigrationException(
                "migrated output failed self-check: schemaVersion=$verifiedVersion",
            )
        }

        // 1. 生成不可变 .pre-v2.bak（已存在时绝不覆盖，防止崩溃重试破坏原始备份）。
        if (!backupFile.exists()) {
            val backupTmp = File(parent, "${prefsFile.name}$BACKUP_SUFFIX.tmp")
            writeFsyncFile(backupTmp, sourceBytes)
            atomicMove(backupTmp.toPath(), backupFile.toPath())
            fsyncDirectory(parent)
        }
        checkpointHook(MigrationCheckpoint.AFTER_BACKUP)

        // 2. 写入新版本临时文件并 fsync。
        writeFsyncFile(tempFile, v2Bytes)
        checkpointHook(MigrationCheckpoint.AFTER_TEMP_WRITE)

        // 3. 原子重命名提交至 zeta.xml 并 fsync 父目录。
        atomicMove(tempFile.toPath(), prefsFile.toPath())
        fsyncDirectory(parent)
        checkpointHook(MigrationCheckpoint.AFTER_COMMIT_RENAME)

        // 4. 写入提交完成日志。
        checkpointHook(MigrationCheckpoint.BEFORE_COMMIT_LOG)
        writeCommitLog(commitFile, parent)
        return MigrationResult.Migrated
    }

    /**
     * SAF v1 备份与 `zeta.xml` 共用的核心字段转换：
     * - `scheduledTasks` 与 `notifyRules` 中缺失或为 `"claude"` 的项显式补 `"harness":"claude"`，并置
     *   `enabled=false` + `archived=true`、移除 `"allowAll"`（绝不静默改写为 `"agy"`）；
     * - `assistantHarness` 经 `trim().lowercase(Locale.ROOT)` 规整：空串/空白或 `"claude"` 时清空为
     *   跟随主机默认（`null`），其余值写回小写；
     * - 显式指定其他工具（如 `"agy"` / `"codex"`）的任务与规则保留，并将 `"harness"` 规整为小写。
     */
    fun migrateBackupSettingsV1ToV2(settings: JsonObject): JsonObject {
        val out = LinkedHashMap<String, JsonElement>(settings.size)
        for ((key, value) in settings) {
            out[key] =
                when (key) {
                    KEY_SCHEDULED_TASKS,
                    KEY_NOTIFY_RULES ->
                        if (value is JsonArray) migrateLegacyHarnessArray(value, strict = false)
                        else value
                    KEY_ASSISTANT_HARNESS -> {
                        if (value is JsonPrimitive && value.isString) {
                            normalizeAssistantHarness(value.content)?.let(::JsonPrimitive)
                                ?: JsonNull
                        } else {
                            value
                        }
                    }
                    else -> value
                }
        }
        return JsonObject(out)
    }

    internal fun migrateLegacyHarnessArray(array: JsonArray, strict: Boolean): JsonArray =
        JsonArray(
            array.mapIndexed { index, element ->
                when (element) {
                    is JsonObject -> migrateLegacyHarnessItem(element, strict, index)
                    else -> {
                        if (strict) {
                            throw MigrationException("migration entry #$index is not a JSON object")
                        }
                        element
                    }
                }
            },
        )

    internal fun migrateLegacyHarnessItem(
        item: JsonObject,
        strict: Boolean,
        index: Int = 0,
    ): JsonObject {
        val harnessElement = item["harness"]
        val harnessValue: String? =
            when (harnessElement) {
                null,
                JsonNull -> null
                is JsonPrimitive -> {
                    if (harnessElement.isString) {
                        harnessElement.content.trim().takeIf { it.isNotEmpty() }
                    } else if (strict) {
                        throw MigrationException("migration entry #$index harness is not a string")
                    } else {
                        return item
                    }
                }
                else -> {
                    if (strict) {
                        throw MigrationException("migration entry #$index harness has invalid type")
                    }
                    return item
                }
            }
        if (harnessValue != null) {
            val normalized = harnessValue.lowercase(Locale.ROOT)
            if (normalized != LEGACY_CLAUDE_HARNESS) {
                if (harnessElement is JsonPrimitive && harnessElement.content == normalized) {
                    return item
                }
                val out = LinkedHashMap<String, JsonElement>(item.size)
                out.putAll(item)
                out["harness"] = JsonPrimitive(normalized)
                return JsonObject(out)
            }
        }
        val out = LinkedHashMap<String, JsonElement>(item.size + 1)
        out.putAll(item)
        out["harness"] = JsonPrimitive(LEGACY_CLAUDE_HARNESS)
        return normalizeArchivedJson(JsonObject(out))
    }

    private fun normalizeAssistantHarness(raw: String): String? =
        raw.trim().lowercase(Locale.ROOT).takeIf { it.isNotEmpty() && it != LEGACY_CLAUDE_HARNESS }

    private fun migratePrefsEntriesV1ToV2(
        entries: LinkedHashMap<String, PrefValue>,
    ): LinkedHashMap<String, PrefValue> {
        val out = LinkedHashMap<String, PrefValue>(entries.size + 1)
        for ((key, value) in entries) {
            when (key) {
                KEY_SCHEDULED_TASKS,
                KEY_NOTIFY_RULES -> {
                    val text =
                        (value as? PrefValue.Str)?.value
                            ?: throw MigrationException("$key in zeta.xml is not a string")
                    val migrated = migrateJsonArrayTextStrict(key, text)
                    out[key] = PrefValue.Str(migrated)
                }
                KEY_ASSISTANT_HARNESS -> {
                    if (value is PrefValue.Str) {
                        normalizeAssistantHarness(value.value)?.let { out[key] = PrefValue.Str(it) }
                    } else {
                        out[key] = value
                    }
                }
                KEY_SCHEMA_VERSION -> out[key] = PrefValue.IntVal(SCHEMA_VERSION_V2)
                else -> out[key] = value
            }
        }
        out[KEY_SCHEMA_VERSION] = PrefValue.IntVal(SCHEMA_VERSION_V2)
        return out
    }

    private fun migrateJsonArrayTextStrict(key: String, raw: String): String {
        if (raw.isBlank()) {
            return "[]"
        }
        val parsed =
            try {
                strictJson.parseToJsonElement(raw)
            } catch (err: Exception) {
                throw MigrationException("$key contains malformed JSON: ${err.message}", err)
            }
        val array =
            parsed as? JsonArray
                ?: throw MigrationException(
                    "$key must be a JSON array, got ${parsed.javaClass.simpleName}",
                )
        return migrateLegacyHarnessArray(array, strict = true).toString()
    }

    private fun readBytesStrict(file: File): ByteArray =
        try {
            file.readBytes()
        } catch (err: IOException) {
            throw MigrationException("failed to read prefs file: ${file.path}", err)
        }

    private fun readSchemaVersionStrict(entries: Map<String, PrefValue>): Int? {
        val entry = entries[KEY_SCHEMA_VERSION] ?: return null
        val intVal =
            entry as? PrefValue.IntVal
                ?: throw MigrationException("$KEY_SCHEMA_VERSION is not an int: $entry")
        if (intVal.value < SCHEMA_VERSION_V1 || intVal.value > SCHEMA_VERSION_V2) {
            throw MigrationException(
                "unsupported zeta.xml schemaVersion=${intVal.value} (supported: $SCHEMA_VERSION_V1..$SCHEMA_VERSION_V2)",
            )
        }
        return intVal.value
    }

    private fun <T> withExclusiveFileLock(lockFile: File, block: () -> T): T {
        val raf =
            try {
                RandomAccessFile(lockFile, "rw")
            } catch (err: IOException) {
                throw MigrationException(
                    "failed to open migration lock ${lockFile.path}: ${err.message}",
                    err,
                )
            }
        return raf.use { file ->
            val lock =
                try {
                    file.channel.lock()
                } catch (err: IOException) {
                    throw MigrationException(
                        "failed to acquire migration lock ${lockFile.path}: ${err.message}",
                        err,
                    )
                }
            try {
                block()
            } finally {
                try {
                    lock.release()
                } catch (_: IOException) {}
            }
        }
    }

    private fun writeCommitLog(commitFile: File, parent: File) {
        val commitTmp = File(parent, "${commitFile.name}.tmp")
        writeFsyncFile(commitTmp, "schemaVersion=$SCHEMA_VERSION_V2\n".toByteArray(Charsets.UTF_8))
        atomicMove(commitTmp.toPath(), commitFile.toPath())
        fsyncDirectory(parent)
    }

    private fun writeFsyncFile(file: File, bytes: ByteArray) {
        try {
            FileChannel.open(
                    file.toPath(),
                    StandardOpenOption.CREATE,
                    StandardOpenOption.TRUNCATE_EXISTING,
                    StandardOpenOption.WRITE,
                )
                .use { channel ->
                    val buf = ByteBuffer.wrap(bytes)
                    while (buf.hasRemaining()) {
                        channel.write(buf)
                    }
                    channel.force(true)
                }
        } catch (err: IOException) {
            file.delete()
            throw MigrationException("failed to write and fsync ${file.path}: ${err.message}", err)
        }
    }

    private fun atomicMove(from: Path, to: Path) {
        try {
            moveReplacing(from, to)
        } catch (err: IOException) {
            throw MigrationException(
                "failed to atomically commit $from -> $to: ${err.message}",
                err,
            )
        }
    }

    private fun fsyncDirectory(dir: File) {
        try {
            FileChannel.open(dir.toPath(), StandardOpenOption.READ).use { it.force(true) }
        } catch (_: IOException) {
            // 部分虚拟文件系统不允许对目录描述符调用 fsync；文件本身已完成 fsync + 原子重命名。
        }
    }
}

internal sealed interface PrefValue {
    data class Str(val value: String) : PrefValue

    data class IntVal(val value: Int) : PrefValue

    data class LongVal(val value: Long) : PrefValue

    data class FloatVal(val value: Float) : PrefValue

    data class BoolVal(val value: Boolean) : PrefValue

    data class StringSetVal(val values: List<String>) : PrefValue

    data object NullVal : PrefValue
}

/** 严格解析与确定性输出 Android `SharedPreferences` XML（`<map>...</map>`）。 */
internal object SharedPrefsXmlCodec {
    internal const val FEATURE_DISALLOW_DOCTYPE =
        "http://apache.org/xml/features/disallow-doctype-decl"
    internal const val FEATURE_LOAD_EXTERNAL_DTD =
        "http://apache.org/xml/features/nonvalidating/load-external-dtd"
    internal const val FEATURE_EXTERNAL_GENERAL_ENTITIES =
        "http://xml.org/sax/features/external-general-entities"
    internal const val FEATURE_EXTERNAL_PARAMETER_ENTITIES =
        "http://xml.org/sax/features/external-parameter-entities"
    internal const val PROP_LEXICAL_HANDLER = "http://xml.org/sax/properties/lexical-handler"

    private val failClosedEntityResolver = EntityResolver { _, _ ->
        throw SAXException("external entity resolution is disallowed")
    }

    private open class FailClosedXmlHandler(private val dtdMessage: String) :
        DefaultHandler(), LexicalHandler {
        override fun resolveEntity(publicId: String?, systemId: String?): InputSource {
            throw SAXException("external entity resolution is disallowed")
        }

        override fun startDTD(name: String?, publicId: String?, systemId: String?) {
            throw SAXException(dtdMessage)
        }

        override fun endDTD() {}

        override fun startEntity(name: String?) {}

        override fun endEntity(name: String?) {}

        override fun startCDATA() {}

        override fun endCDATA() {}

        override fun comment(ch: CharArray?, start: Int, length: Int) {}
    }

    private class CachedSaxFactory(val factory: SAXParserFactory, val disallowDoctypeSet: Boolean)

    private val cachedSecureSaxFactory = ThreadLocal<CachedSaxFactory>()

    private fun resolveSecureSaxFactory(
        factoryProvider: (() -> SAXParserFactory)?,
    ): CachedSaxFactory {
        if (factoryProvider == null) {
            cachedSecureSaxFactory.get()?.let {
                return it
            }
        }
        val factory = (factoryProvider?.invoke() ?: SAXParserFactory.newInstance())
        val disallowDoctypeSet = configureSecureSaxFactory(factory)
        val cached = CachedSaxFactory(factory, disallowDoctypeSet)
        if (factoryProvider == null) {
            cachedSecureSaxFactory.set(cached)
        }
        return cached
    }

    private fun configureSecureSaxFactory(factory: SAXParserFactory): Boolean {
        factory.isNamespaceAware = false
        // Android ART 内置 Expat 解析器未覆写 setXIncludeAware，直接调用会抛
        // UnsupportedOperationException。
        try {
            factory.isXIncludeAware = false
        } catch (_: UnsupportedOperationException) {}
        factory.trySetFeature(XMLConstants.FEATURE_SECURE_PROCESSING, true)
        // 实测 Android ART Harmony SAXParserFactoryImpl 不支持 disallow-doctype-decl
        // （抛 SAXNotRecognizedException），但支持 lexical-handler 并在 startDTD 中
        // fail-closed 拒绝 DTD；二者皆不可用时回退 DOM 严格解析。
        val disallowDoctypeSet = factory.trySetFeature(FEATURE_DISALLOW_DOCTYPE, true)
        factory.trySetFeature(FEATURE_LOAD_EXTERNAL_DTD, false)
        factory.trySetFeature(FEATURE_EXTERNAL_GENERAL_ENTITIES, false)
        factory.trySetFeature(FEATURE_EXTERNAL_PARAMETER_ENTITIES, false)
        return disallowDoctypeSet
    }

    private fun setLexicalHandler(parser: SAXParser, handler: LexicalHandler): Boolean =
        try {
            parser.setProperty(PROP_LEXICAL_HANDLER, handler)
            true
        } catch (_: Exception) {
            false
        }

    /**
     * 稳态冷启动轻量流式校验：基于 [BufferedInputStream] 直接流式扫描 [file]，避免整文件读入字节数组与 DOM 分配。
     * 仅对非符号链接常规文件生效；若文件不可读或读取中出现 I/O 错误，按 fail-closed 抛出 [MigrationException]。
     */
    fun scanSchemaVersionFast(
        file: File,
        factoryProvider: (() -> SAXParserFactory)? = null,
    ): Int? {
        val path = file.toPath()
        if (!Files.isRegularFile(path, LinkOption.NOFOLLOW_LINKS)) return null
        val input =
            try {
                Files.newInputStream(path)
            } catch (err: IOException) {
                throw MigrationException("failed to read prefs file: ${file.path}", err)
            }
        return try {
            BufferedInputStream(input).use { stream ->
                stream.mark(1)
                val first = stream.read()
                if (first < 0) return@use null
                stream.reset()
                scanSchemaVersionFastStream(stream, factoryProvider, rethrowIo = true)
            }
        } catch (err: IOException) {
            throw MigrationException("failed to read prefs file: ${file.path}", err)
        }
    }

    /**
     * 稳态冷启动轻量流式校验：只用 [SAXParserFactory] 扫描事件流（零 DOM 树、零值字符串与条目 Map 分配），同时保留 fail-closed 严格检查（禁
     * DOCTYPE/外部实体、核验 `<map>` 根与子节点结构及 `name`/`value` 属性）。返回 `null` 表示损坏、截断、缺失 `schemaVersion`
     * 或类型不符，由调用方回退严格 DOM 解析/报错。
     */
    fun scanSchemaVersionFast(
        bytes: ByteArray,
        factoryProvider: (() -> SAXParserFactory)? = null,
    ): Int? {
        if (bytes.isEmpty()) return null
        return scanSchemaVersionFastStream(
            ByteArrayInputStream(bytes),
            factoryProvider,
            rethrowIo = false,
        )
    }

    private fun scanSchemaVersionFastStream(
        stream: InputStream,
        factoryProvider: (() -> SAXParserFactory)?,
        rethrowIo: Boolean = false,
    ): Int? {
        val cached =
            try {
                resolveSecureSaxFactory(factoryProvider)
            } catch (_: Exception) {
                return null
            }
        var depth = 0
        var seenRoot = false
        var schemaVersion: Int? = null
        var inSet = false
        var currentTag = ""
        val handler =
            object : FailClosedXmlHandler("unexpected DTD") {
                override fun startElement(
                    uri: String?,
                    localName: String?,
                    qName: String?,
                    attributes: Attributes,
                ) {
                    val tag = qName.orEmpty()
                    when (depth) {
                        0 -> {
                            if (seenRoot || tag != "map") {
                                throw SAXException("root must be <map>")
                            }
                            seenRoot = true
                        }
                        1 -> {
                            val name =
                                attributes.getValue("name")
                                    ?: throw SAXException("<$tag> missing name")
                            when (tag) {
                                "int" -> {
                                    val raw =
                                        attributes.getValue("value")
                                            ?: throw SAXException("<int> missing value")
                                    val parsed =
                                        raw.toIntOrNull() ?: throw SAXException("invalid int")
                                    if (name == ZetaPrefsMigration.KEY_SCHEMA_VERSION) {
                                        schemaVersion = parsed
                                    }
                                }
                                "long" -> {
                                    val raw =
                                        attributes.getValue("value")
                                            ?: throw SAXException("<long> missing value")
                                    raw.toLongOrNull() ?: throw SAXException("invalid long")
                                    if (name == ZetaPrefsMigration.KEY_SCHEMA_VERSION) {
                                        throw SAXException("schemaVersion must be int")
                                    }
                                }
                                "float" -> {
                                    val raw =
                                        attributes.getValue("value")
                                            ?: throw SAXException("<float> missing value")
                                    raw.toFloatOrNull() ?: throw SAXException("invalid float")
                                    if (name == ZetaPrefsMigration.KEY_SCHEMA_VERSION) {
                                        throw SAXException("schemaVersion must be int")
                                    }
                                }
                                "boolean" -> {
                                    val raw =
                                        attributes.getValue("value")
                                            ?: throw SAXException("<boolean> missing value")
                                    if (raw != "true" && raw != "false") {
                                        throw SAXException("invalid boolean")
                                    }
                                    if (name == ZetaPrefsMigration.KEY_SCHEMA_VERSION) {
                                        throw SAXException("schemaVersion must be int")
                                    }
                                }
                                "string",
                                "null" -> {
                                    if (name == ZetaPrefsMigration.KEY_SCHEMA_VERSION) {
                                        throw SAXException("schemaVersion must be int")
                                    }
                                }
                                "set" -> {
                                    if (name == ZetaPrefsMigration.KEY_SCHEMA_VERSION) {
                                        throw SAXException("schemaVersion must be int")
                                    }
                                    inSet = true
                                }
                                else -> throw SAXException("unsupported element <$tag>")
                            }
                        }
                        2 -> {
                            if (!inSet || tag != "string") {
                                throw SAXException("unsupported nested element <$tag>")
                            }
                        }
                        else -> throw SAXException("unsupported nesting depth $depth")
                    }
                    currentTag = tag
                    depth++
                }

                override fun endElement(uri: String?, localName: String?, qName: String?) {
                    depth--
                    if (depth == 1) {
                        inSet = false
                        currentTag = "map"
                    } else if (depth == 2 && inSet) {
                        currentTag = "set"
                    } else if (depth == 0) {
                        currentTag = ""
                    }
                }

                override fun processingInstruction(target: String?, data: String?) {
                    throw SAXException("unexpected processing instruction")
                }

                override fun characters(ch: CharArray, start: Int, length: Int) {
                    val allowText = (depth == 2 && currentTag == "string") || (depth == 3 && inSet)
                    if (!allowText) {
                        for (i in start until start + length) {
                            if (!ch[i].isWhitespace()) {
                                throw SAXException("unexpected text node")
                            }
                        }
                    }
                }

                override fun startCDATA() {
                    throw SAXException("unexpected CDATA")
                }
            }
        return try {
            val parser = cached.factory.newSAXParser()
            if (!setLexicalHandler(parser, handler)) return null
            parser.parse(stream, handler)
            if (seenRoot && depth == 0) schemaVersion else null
        } catch (err: IOException) {
            if (rethrowIo) throw err
            null
        } catch (_: Exception) {
            null
        }
    }

    private fun SAXParserFactory.trySetFeature(name: String, value: Boolean): Boolean =
        try {
            setFeature(name, value)
            true
        } catch (_: Exception) {
            false
        }

    /**
     * 当 DOM 工厂不支持 `disallow-doctype-decl` 时（如 Android ART Harmony `DocumentBuilderFactoryImpl`），在构建
     * DOM 前用 SAX 预检硬性拒绝任何 `<!DOCTYPE>` 与外部实体： 避免底层 DOM 实现忽略 DTD 或在返回文档前触发外部 I/O / 实体展开副作用。
     */
    private fun rejectDoctypeWithSax(
        bytes: ByteArray,
        saxFactoryProvider: (() -> SAXParserFactory)?,
    ) {
        val cached =
            try {
                resolveSecureSaxFactory(saxFactoryProvider)
            } catch (err: Exception) {
                throw MigrationException(
                    "zeta.xml DTD precheck unavailable: ${err.message}",
                    err,
                )
            }
        val handler = FailClosedXmlHandler("DOCTYPE is disallowed")
        try {
            val parser = cached.factory.newSAXParser()
            val lexicalHandlerSet = setLexicalHandler(parser, handler)
            if (!cached.disallowDoctypeSet && !lexicalHandlerSet) {
                throw MigrationException(
                    "zeta.xml parser cannot enforce DOCTYPE rejection (disallow-doctype-decl and lexical-handler unsupported)",
                )
            }
            parser.parse(ByteArrayInputStream(bytes), handler)
        } catch (err: MigrationException) {
            throw err
        } catch (err: Exception) {
            throw MigrationException("zeta.xml XML parse failed: ${err.message}", err)
        }
    }

    fun parse(
        bytes: ByteArray,
        factoryProvider: () -> DocumentBuilderFactory = { DocumentBuilderFactory.newInstance() },
        saxFactoryProvider: (() -> SAXParserFactory)? = null,
    ): LinkedHashMap<String, PrefValue> {
        if (bytes.isEmpty()) throw MigrationException("zeta.xml is empty")
        val doc =
            try {
                var disallowDoctypeSet = false
                val factory =
                    factoryProvider().apply {
                        isNamespaceAware = false
                        // Android ART 内置 Harmony 解析器未覆写 setXIncludeAware，直接调用会抛
                        // UnsupportedOperationException；且实测其不支持 disallow-doctype-decl
                        // （抛 ParserConfigurationException），须与前置 SAX startDTD 校验、
                        // fail-closed EntityResolver 及解析后 doc.doctype 校验多层配合。
                        try {
                            isXIncludeAware = false
                        } catch (_: UnsupportedOperationException) {}
                        try {
                            isExpandEntityReferences = false
                        } catch (_: UnsupportedOperationException) {}
                        trySetFeature(XMLConstants.FEATURE_SECURE_PROCESSING, true)
                        disallowDoctypeSet = trySetFeature(FEATURE_DISALLOW_DOCTYPE, true)
                        trySetFeature(FEATURE_LOAD_EXTERNAL_DTD, false)
                        trySetFeature(FEATURE_EXTERNAL_GENERAL_ENTITIES, false)
                        trySetFeature(FEATURE_EXTERNAL_PARAMETER_ENTITIES, false)
                    }
                if (!disallowDoctypeSet) {
                    rejectDoctypeWithSax(bytes, saxFactoryProvider)
                }
                val builder = factory.newDocumentBuilder()
                builder.setEntityResolver(failClosedEntityResolver)
                builder.parse(ByteArrayInputStream(bytes))
            } catch (err: MigrationException) {
                throw err
            } catch (err: Exception) {
                throw MigrationException("zeta.xml XML parse failed: ${err.message}", err)
            }
        if (doc.doctype != null) {
            throw MigrationException("zeta.xml DOCTYPE is disallowed")
        }
        val docChildren = doc.childNodes
        for (i in 0 until docChildren.length) {
            if (docChildren.item(i).nodeType == Node.DOCUMENT_TYPE_NODE) {
                throw MigrationException("zeta.xml DOCTYPE is disallowed")
            }
        }
        val root = doc.documentElement ?: throw MigrationException("zeta.xml missing root element")
        if (root.tagName != "map") {
            throw MigrationException("zeta.xml root element must be <map>, got <${root.tagName}>")
        }
        val result = LinkedHashMap<String, PrefValue>()
        val children = root.childNodes
        for (i in 0 until children.length) {
            val node = children.item(i)
            when (node.nodeType) {
                Node.TEXT_NODE,
                Node.COMMENT_NODE -> {
                    if (node.nodeType == Node.TEXT_NODE && !node.textContent.isNullOrBlank()) {
                        throw MigrationException("zeta.xml <map> contains unexpected text node")
                    }
                }
                Node.ELEMENT_NODE -> {
                    val elem = node as Element
                    val name =
                        if (elem.hasAttribute("name")) elem.getAttribute("name")
                        else
                            throw MigrationException(
                                "zeta.xml <${elem.tagName}> missing name attribute",
                            )
                    result[name] = parseElementValue(elem)
                }
                else ->
                    throw MigrationException("zeta.xml unsupported XML node type: ${node.nodeType}")
            }
        }
        return result
    }

    private fun parseElementValue(elem: Element): PrefValue =
        when (elem.tagName) {
            "string" -> PrefValue.Str(elem.textContent.orEmpty())
            "int" ->
                PrefValue.IntVal(
                    requireValueAttr(elem).toIntOrNull()
                        ?: throw MigrationException(
                            "invalid int value: ${elem.getAttribute("value")}",
                        ),
                )
            "long" ->
                PrefValue.LongVal(
                    requireValueAttr(elem).toLongOrNull()
                        ?: throw MigrationException(
                            "invalid long value: ${elem.getAttribute("value")}",
                        ),
                )
            "float" -> {
                val parsed =
                    requireValueAttr(elem).toFloatOrNull()
                        ?: throw MigrationException(
                            "invalid float value: ${elem.getAttribute("value")}",
                        )
                PrefValue.FloatVal(parsed)
            }
            "boolean" -> {
                val raw = requireValueAttr(elem)
                when (raw) {
                    "true" -> PrefValue.BoolVal(true)
                    "false" -> PrefValue.BoolVal(false)
                    else -> throw MigrationException("invalid boolean value: $raw")
                }
            }
            "set" -> {
                val list = ArrayList<String>()
                val items = elem.childNodes
                for (j in 0 until items.length) {
                    val child = items.item(j)
                    when (child.nodeType) {
                        Node.TEXT_NODE,
                        Node.COMMENT_NODE -> {
                            if (
                                child.nodeType == Node.TEXT_NODE &&
                                    !child.textContent.isNullOrBlank()
                            ) {
                                throw MigrationException("<set> contains unexpected text node")
                            }
                        }
                        Node.ELEMENT_NODE -> {
                            val sub = child as Element
                            if (sub.tagName != "string") {
                                throw MigrationException(
                                    "<set> only supports <string>, got <${sub.tagName}>",
                                )
                            }
                            list += sub.textContent.orEmpty()
                        }
                        else ->
                            throw MigrationException(
                                "<set> unsupported XML node type: ${child.nodeType}",
                            )
                    }
                }
                PrefValue.StringSetVal(list)
            }
            "null" -> PrefValue.NullVal
            else -> throw MigrationException("zeta.xml unsupported element: <${elem.tagName}>")
        }

    private fun DocumentBuilderFactory.trySetFeature(name: String, value: Boolean): Boolean =
        try {
            setFeature(name, value)
            true
        } catch (_: Exception) {
            false
        }

    private fun requireValueAttr(elem: Element): String {
        if (!elem.hasAttribute("value")) {
            throw MigrationException("zeta.xml <${elem.tagName}> missing value attribute")
        }
        return elem.getAttribute("value")
    }

    fun encode(entries: Map<String, PrefValue>): ByteArray {
        val sb = StringBuilder()
        sb.append("<?xml version='1.0' encoding='utf-8' standalone='yes' ?>\n")
        sb.append("<map>\n")
        for ((key, value) in entries) {
            val escapedKey = escapeAttr(key)
            when (value) {
                is PrefValue.Str ->
                    sb.append("    <string name=\"")
                        .append(escapedKey)
                        .append("\">")
                        .append(escapeText(value.value))
                        .append("</string>\n")
                is PrefValue.IntVal ->
                    sb.append("    <int name=\"")
                        .append(escapedKey)
                        .append("\" value=\"")
                        .append(value.value)
                        .append("\" />\n")
                is PrefValue.LongVal ->
                    sb.append("    <long name=\"")
                        .append(escapedKey)
                        .append("\" value=\"")
                        .append(value.value)
                        .append("\" />\n")
                is PrefValue.FloatVal ->
                    sb.append("    <float name=\"")
                        .append(escapedKey)
                        .append("\" value=\"")
                        .append(value.value)
                        .append("\" />\n")
                is PrefValue.BoolVal ->
                    sb.append("    <boolean name=\"")
                        .append(escapedKey)
                        .append("\" value=\"")
                        .append(value.value)
                        .append("\" />\n")
                is PrefValue.StringSetVal -> {
                    sb.append("    <set name=\"").append(escapedKey).append("\">\n")
                    for (item in value.values) {
                        sb.append("        <string>").append(escapeText(item)).append("</string>\n")
                    }
                    sb.append("    </set>\n")
                }
                PrefValue.NullVal ->
                    sb.append("    <null name=\"").append(escapedKey).append("\" />\n")
            }
        }
        sb.append("</map>\n")
        return sb.toString().toByteArray(Charsets.UTF_8)
    }

    private fun escapeAttr(text: String): String =
        buildString(text.length) {
            for (ch in text) {
                when (ch) {
                    '&' -> append("&amp;")
                    '<' -> append("&lt;")
                    '>' -> append("&gt;")
                    '"' -> append("&quot;")
                    '\'' -> append("&apos;")
                    '\r' -> append("&#13;")
                    '\n' -> append("&#10;")
                    else -> append(ch)
                }
            }
        }

    private fun escapeText(text: String): String =
        buildString(text.length) {
            for (ch in text) {
                when (ch) {
                    '&' -> append("&amp;")
                    '<' -> append("&lt;")
                    '>' -> append("&gt;")
                    '"' -> append("&quot;")
                    '\r' -> append("&#13;")
                    else -> append(ch)
                }
            }
        }
}
