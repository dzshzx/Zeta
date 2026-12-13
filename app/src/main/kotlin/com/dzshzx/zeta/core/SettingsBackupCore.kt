package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.notify.NotifyRule
import com.dzshzx.zeta.core.notify.NotifyRules
import com.dzshzx.zeta.core.schedule.ScheduleAlarms
import com.dzshzx.zeta.core.schedule.ScheduledTask
import com.dzshzx.zeta.core.schedule.Schedules
import com.dzshzx.zeta.i18n.Strings
import java.time.Instant
import java.time.ZoneId
import java.util.UUID
import kotlin.math.roundToInt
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
import kotlinx.serialization.json.floatOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.put

/** 文件里一项设置的校验结果：合格时是规整后的值，否则是原因。 */
sealed interface Checked {
    data class Ok(val value: JsonElement) : Checked

    data class Bad(val reason: String) : Checked
}

/**
 * 一项可以备份的设置规格（不含界面文案）：文件里的键和 SharedPreferences `zeta` 里的键相同。 [read] 从存储快照取有效值；[check]
 * 校验文件里的值；[write] 转换为写回存储的值（null 表示删掉这一键，回到默认）。
 */
class BackupKeySpec(
    val key: String,
    val read: (Map<String, *>) -> JsonElement,
    val check: (JsonElement) -> Checked,
    val write: (JsonElement) -> Any?,
    val nullable: Boolean = false,
)

/** 导入时跳过的一项（键与原因）。 */
data class BackupSkip(val key: String, val reason: String)

/** 导入会改的一项（键、当前值、备份值）。 */
data class BackupChange(val key: String, val from: JsonElement, val to: JsonElement)

/** 解析与校验备份文件的结果。 */
sealed interface ParsedBackup {
    data class Invalid(val reason: String) : ParsedBackup

    data class Valid(
        val version: Int,
        val app: String?,
        val exportedAt: String?,
        val values: Map<String, JsonElement>,
        val skipped: List<BackupSkip>,
    ) : ParsedBackup
}

/** 导入计划：要改的、和当前一样的键、跳过的项。 */
data class BackupPlan(
    val changes: List<BackupChange>,
    val unchangedKeys: List<String>,
    val skipped: List<BackupSkip>,
)

/**
 * Zeta 设置备份的核心转换、键白名单、校验与导入计划。
 *
 * 这里不依赖界面层文案或显示格式，界面层在 `SettingsBackup.kt` 为各项补充名称和展示字符串。
 */
object SettingsBackupCore {
    const val FORMAT = "zeta-settings"
    const val VERSION = 1

    /** 备份文件只有几 KB；比这大的不当它是备份。 */
    const val MAX_BYTES = 256 * 1024

    private const val MAX_PINNED = 1000
    private val ModelPattern = Regex("[A-Za-z0-9][A-Za-z0-9._:/@\\[\\]-]{0,127}")

    /** 存储里有、但不导出的键：都和这台手机绑在一起，搬到别处没有意义或者会出错。 */
    val machineKeys: Map<String, () -> String> =
        mapOf(
            "rootfs" to Strings::settingsBackupMachineRootfs,
            "user" to Strings::settingsBackupMachineUser,
            "uid" to Strings::settingsBackupMachineUser,
            "gid" to Strings::settingsBackupMachineUser,
            "home" to Strings::settingsBackupMachineUser,
            "phoneDisplay" to Strings::settingsBackupMachinePhoneDisplay,
            "updateDevManifest" to Strings::settingsBackupMachineUpdateDevManifest,
            "updateDevCert" to Strings::settingsBackupMachineUpdateDevCert,
            "mutedApps" to Strings::settingsBackupMachineMutedApps,
            "updateCheckedAt" to Strings::settingsBackupMachineAlarms,
            "updateNotified" to Strings::settingsBackupMachineAlarms,
            ScheduleAlarms.ARMED to Strings::settingsBackupMachineAlarms,
        )

    /** 归属本机核心或本机 CLI 配置文件的备份键（须具备本机 Linux 环境才能写入）。 */
    val LOCAL_CORE_CLAUDE_KEYS: Set<String> =
        setOf("autoTitle", "autoCompact", "autoCompactPercent")
    val LOCAL_CORE_KEYS: Set<String> = LOCAL_CORE_CLAUDE_KEYS + setOf("defaultHarness", "cwd")

    /** 归属共用中枢或本机核心的备份键（导出/比对经中枢读取，导入拆到中枢/核心 RPC 写入）。 */
    val HUB_KEYS: Set<String> =
        setOf(
            "dark",
            "autoLoadRemoteImages",
            "wrapLines",
            "busySendMode",
            "pinnedSessions",
            SavedPrompts.KEY,
        ) + LOCAL_CORE_KEYS

    /** 仅存中枢或本机核心、不再由 Android 写入 `zeta.xml` 的备份键（`dark` 在 `zeta.xml` 保留单向冷启动首帧缓存）。 */
    val HUB_ONLY_KEYS: Set<String> = HUB_KEYS - "dark"

    private val TaskFields =
        setOf(
            "name",
            "prompt",
            "rule",
            "enabled",
            "backend",
            "harness",
            "cwd",
            "model",
            "permissionMode",
            "allowAll",
            "newSession",
            "onlyOnChange",
        )

    private val RuleFields =
        setOf(
            "name",
            "package",
            "appLabel",
            "keywords",
            "window",
            "prompt",
            "enabled",
            "backend",
            "harness",
            "cwd",
            "model",
            "permissionMode",
            "allowAll",
            "cooldown",
            "dailyLimit",
            "onlyOnChange",
        )

    val specs: List<BackupKeySpec> =
        listOf(
            BackupKeySpec(
                key = "dark",
                nullable = true,
                read = { prefs -> (prefs["dark"] as? Boolean)?.let(::JsonPrimitive) ?: JsonNull },
                check = { v -> if (v is JsonNull) Checked.Ok(JsonNull) else bool(v) },
                write = { v -> (v as? JsonPrimitive)?.booleanOrNull },
            ),
            BackupKeySpec(
                key = "interfaceScale",
                read = { prefs ->
                    JsonPrimitive(
                        normalizeInterfaceScale((prefs["interfaceScale"] as? Float) ?: 1f),
                    )
                },
                check = ::scale,
                write = { v -> (v as JsonPrimitive).floatOrNull },
            ),
            boolSpec("keepScreenOn", default = true),
            boolSpec("autoLoadRemoteImages", default = false),
            boolSpec("wrapLines", default = true),
            BackupKeySpec(
                key = "busySendMode",
                read = { prefs ->
                    JsonPrimitive(BusySendModes.normalize(prefs["busySendMode"] as? String))
                },
                check = ::busySendMode,
                write = { v -> BusySendModes.normalize(v.text()) },
            ),
            boolSpec("autoReadAnswers", default = false),
            boolSpec("autoTitle", default = true),
            boolSpec("phoneTools", default = true),
            boolSpec("backgroundScreen", default = true),
            boolSpec("accessibilityGuard", default = true),
            BackupKeySpec(
                key = "defaultHarness",
                read = { prefs ->
                    JsonPrimitive(Harnesses.normalize(prefs["defaultHarness"] as? String))
                },
                check = { v -> choice(v, Harnesses.ALL) },
                write = { v -> v.text() },
            ),
            optionalSpec("assistantHarness") { v -> choice(v, Harnesses.ALL) },
            optionalSpec("assistantModel", ::modelName),
            optionalSpec("assistantEffort") { v -> choice(v, EffortLevels.toMap().keys) },
            boolSpec("autoCompact", default = true),
            boolSpec("autoUpdateCheck", default = true),
            BackupKeySpec(
                key = "autoCompactPercent",
                nullable = true,
                read = { prefs ->
                    (prefs["autoCompactPercent"] as? Int)
                        ?.takeIf { it in 1..100 }
                        ?.let(::JsonPrimitive) ?: JsonNull
                },
                check = ::compactPercent,
                write = { v -> (v as? JsonPrimitive)?.intOrNull },
            ),
            BackupKeySpec(
                key = "cwd",
                read = { prefs -> (prefs["cwd"] as? String)?.let(::JsonPrimitive) ?: JsonNull },
                check = { v ->
                    val path = v.text()?.takeIf { it.length <= 4096 }?.let(SharedFolders::normalize)
                    if (path != null) Checked.Ok(JsonPrimitive(path))
                    else Checked.Bad(Strings.settingsBackupBadPath())
                },
                write = { v -> v.text() },
            ),
            BackupKeySpec(
                key = "pinnedSessions",
                read = { prefs ->
                    val ids =
                        (prefs["pinnedSessions"] as? Set<*>)
                            .orEmpty()
                            .filterIsInstance<String>()
                            .sorted()
                    buildJsonArray { ids.forEach { add(JsonPrimitive(it)) } }
                },
                check = ::pinned,
                write = { v -> (v as JsonArray).mapNotNull { it.text() }.toSet() },
            ),
            BackupKeySpec(
                key = "sharedFolders",
                read = { prefs ->
                    foldersJson(SharedFolders.decode(prefs["sharedFolders"] as? String))
                },
                check = ::folders,
                write = { v -> SharedFolders.encode(foldersOf(v)) },
            ),
            BackupKeySpec(
                key = SavedPrompts.KEY,
                read = { prefs ->
                    promptsJson(SavedPrompts.decode(prefs[SavedPrompts.KEY] as? String))
                },
                check = ::prompts,
                write = { v ->
                    SavedPrompts.encode(
                        promptsOf(v).map { it.copy(id = UUID.randomUUID().toString()) },
                    )
                },
            ),
            BackupKeySpec(
                key = Schedules.KEY,
                read = { prefs -> tasksJson(Schedules.decode(prefs[Schedules.KEY] as? String)) },
                check = ::tasks,
                write = { v ->
                    val now = System.currentTimeMillis()
                    Schedules.encode(
                        tasksOf(v).map { it.copy(id = Schedules.newId(), created = now) },
                    )
                },
            ),
            BackupKeySpec(
                key = NotifyRules.KEY,
                read = { prefs ->
                    rulesJson(NotifyRules.decode(prefs[NotifyRules.KEY] as? String))
                },
                check = ::rules,
                write = { v ->
                    val now = System.currentTimeMillis()
                    NotifyRules.encode(
                        rulesOf(v).map { it.copy(id = NotifyRules.newId(), created = now) },
                    )
                },
            ),
        )

    private val byKey = specs.associateBy { it.key }
    private val pretty = Json { prettyPrint = true }

    /** 导出：存储快照 → 备份文件的 JSON 文本。只含 [specs] 里的项；没存过且不可空的项不写。 */
    fun export(prefs: Map<String, *>, app: String, exportedAt: String): String {
        val settings = buildJsonObject {
            for (spec in specs) {
                val value = spec.read(prefs)
                if (value is JsonNull && !spec.nullable) continue
                put(spec.key, value)
            }
        }
        val file = buildJsonObject {
            put("format", FORMAT)
            put("version", VERSION)
            put("app", app)
            put("exportedAt", exportedAt)
            put("settings", settings)
        }
        return pretty.encodeToString(JsonObject.serializer(), file) + "\n"
    }

    /** 导入第一步：解析 JSON、核对格式和版本，逐项校验；坏的项、本机特有键、不认识的键记入 skipped。 */
    fun parse(text: String): ParsedBackup {
        val root =
            runCatching { Json.parseToJsonElement(text) }.getOrNull() as? JsonObject
                ?: return ParsedBackup.Invalid(Strings.settingsBackupInvalidJson())
        val headerError = checkHeader(root)
        if (headerError != null) return ParsedBackup.Invalid(headerError)
        val version = (root["version"] as JsonPrimitive).intOrNull!!
        val settings =
            root["settings"] as? JsonObject
                ?: return ParsedBackup.Invalid(Strings.settingsBackupNoSettings())
        val values = LinkedHashMap<String, JsonElement>()
        val skipped = ArrayList<BackupSkip>()
        parseKnownSpecs(settings, values, skipped)
        parseUnknownKeys(settings, skipped)
        return ParsedBackup.Valid(
            version = version,
            app = (root["app"] as? JsonPrimitive)?.contentOrNull,
            exportedAt = (root["exportedAt"] as? JsonPrimitive)?.contentOrNull,
            values = values,
            skipped = skipped,
        )
    }

    private fun checkHeader(root: JsonObject): String? {
        if ((root["format"] as? JsonPrimitive)?.contentOrNull != FORMAT) {
            return Strings.settingsBackupInvalidFormat()
        }
        val version =
            (root["version"] as? JsonPrimitive)?.takeUnless { it.isString }?.intOrNull
                ?: return Strings.settingsBackupNoVersion()
        return when {
            version < 1 -> Strings.settingsBackupBadVersion()
            version > VERSION -> Strings.settingsBackupNewerVersion(version)
            else -> null
        }
    }

    private fun parseKnownSpecs(
        settings: JsonObject,
        values: MutableMap<String, JsonElement>,
        skipped: MutableList<BackupSkip>,
    ) {
        for (spec in specs) {
            val raw = settings[spec.key] ?: continue
            val checked =
                if (raw is JsonNull && !spec.nullable) Checked.Bad(Strings.settingsBackupNoValue())
                else spec.check(raw)
            when (checked) {
                is Checked.Ok -> values[spec.key] = checked.value
                is Checked.Bad -> skipped += BackupSkip(spec.key, checked.reason)
            }
        }
    }

    private fun parseUnknownKeys(settings: JsonObject, skipped: MutableList<BackupSkip>) {
        for (key in settings.keys) {
            if (key in byKey) continue
            val reason =
                machineKeys[key]?.let { Strings.settingsBackupMachineSkip(it()) }
                    ?: Strings.settingsBackupUnknownKey()
            skipped += BackupSkip(key, reason)
        }
    }

    /** 导入第二步：和当前设置比对，生成变更、未变更与跳过清单。 */
    fun plan(
        backup: ParsedBackup.Valid,
        prefs: Map<String, *>,
        extraSkips: Map<String, String> = emptyMap(),
    ): BackupPlan {
        val changes = ArrayList<BackupChange>()
        val unchanged = ArrayList<String>()
        val skipped = ArrayList(backup.skipped)
        for ((key, value) in backup.values) {
            val spec = byKey.getValue(key)
            val skipReason = extraSkips[key]
            if (skipReason != null) {
                skipped += BackupSkip(key, skipReason)
                continue
            }
            val now = spec.read(prefs)
            if (now == value) unchanged += key else changes += BackupChange(key, now, value)
        }
        return BackupPlan(changes, unchanged, skipped)
    }

    /** 导入第三步：要写回存储的值（键 → 值，null 表示删掉这一键）。只写会改的项。 */
    fun writes(backup: ParsedBackup.Valid, plan: BackupPlan): Map<String, Any?> =
        plan.changes.associate { change ->
            change.key to byKey.getValue(change.key).write(backup.values.getValue(change.key))
        }

    fun foldersOf(v: JsonElement): List<SharedFolder> =
        (v as? JsonArray).orEmpty().mapNotNull { element ->
            val item = element as? JsonObject ?: return@mapNotNull null
            SharedFolder(
                item["name"]?.text() ?: return@mapNotNull null,
                item["source"]?.text() ?: return@mapNotNull null,
            )
        }

    private fun JsonElement.text(): String? =
        (this as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull

    private fun boolSpec(key: String, default: Boolean) =
        BackupKeySpec(
            key = key,
            read = { prefs -> JsonPrimitive((prefs[key] as? Boolean) ?: default) },
            check = ::bool,
            write = { v -> (v as JsonPrimitive).booleanOrNull },
        )

    private fun optionalSpec(key: String, check: (JsonElement) -> Checked) =
        BackupKeySpec(
            key = key,
            nullable = true,
            read = { prefs -> (prefs[key] as? String)?.let(::JsonPrimitive) ?: JsonNull },
            check = { v -> if (v is JsonNull) Checked.Ok(JsonNull) else check(v) },
            write = { v -> v.text() },
        )

    private fun modelName(v: JsonElement): Checked {
        val text = v.text()
        return if (text != null && ModelPattern.matches(text)) Checked.Ok(JsonPrimitive(text))
        else Checked.Bad(Strings.settingsBackupBadModel())
    }

    private fun compactPercent(v: JsonElement): Checked {
        val n = (v as? JsonPrimitive)?.takeUnless { it.isString }?.intOrNull
        return when {
            v is JsonNull -> Checked.Ok(JsonNull)
            n != null && n in 1..100 -> Checked.Ok(JsonPrimitive(n))
            else -> Checked.Bad(Strings.settingsBackupBadPercent())
        }
    }

    private fun bool(v: JsonElement): Checked {
        val p = v as? JsonPrimitive
        val b =
            p?.takeUnless { it.isString }?.booleanOrNull
                ?: return Checked.Bad(Strings.settingsBackupBadBool())
        return Checked.Ok(JsonPrimitive(b))
    }

    private fun choice(v: JsonElement, allowed: Collection<String>): Checked {
        val text = v.text() ?: return Checked.Bad(Strings.settingsBackupBadText())
        return if (text in allowed) Checked.Ok(JsonPrimitive(text))
        else Checked.Bad(Strings.settingsBackupUnknownValue(text.take(40)))
    }

    private fun busySendMode(v: JsonElement): Checked {
        val text = v.text() ?: return Checked.Bad(Strings.settingsBackupBadText())
        val normalized = BusySendModes.parseOrNull(text)
        return if (normalized != null) Checked.Ok(JsonPrimitive(normalized))
        else Checked.Bad(Strings.settingsBackupUnknownValue(text.take(40)))
    }

    private fun scale(v: JsonElement): Checked {
        val f =
            (v as? JsonPrimitive)?.takeUnless { it.isString }?.floatOrNull
                ?: return Checked.Bad(Strings.settingsBackupBadNumber())
        if (!f.isFinite() || f < MIN_INTERFACE_SCALE - 0.001f || f > MAX_INTERFACE_SCALE + 0.001f) {
            return Checked.Bad(
                Strings.settingsBackupBadScale(
                    (MIN_INTERFACE_SCALE * 100).roundToInt(),
                    (MAX_INTERFACE_SCALE * 100).roundToInt(),
                ),
            )
        }
        return Checked.Ok(JsonPrimitive(normalizeInterfaceScale(f)))
    }

    private fun pinned(v: JsonElement): Checked {
        val array = v as? JsonArray ?: return Checked.Bad(Strings.settingsBackupBadPinnedList())
        if (array.size > MAX_PINNED) return Checked.Bad(Strings.settingsBackupTooMany())
        val ids = array.map {
            it.text()?.takeIf(SessionIdPattern::matches)
                ?: return Checked.Bad(Strings.settingsBackupBadSessionId())
        }
        return Checked.Ok(
            buildJsonArray { ids.distinct().sorted().forEach { add(JsonPrimitive(it)) } },
        )
    }

    private fun folders(v: JsonElement): Checked {
        val array = v as? JsonArray ?: return Checked.Bad(Strings.settingsBackupBadList())
        if (array.size > SharedFolders.MAX)
            return Checked.Bad(Strings.settingsBackupMaxItems(SharedFolders.MAX))
        val list = ArrayList<SharedFolder>()
        for ((index, element) in array.withIndex()) {
            val item = element as? JsonObject
            val name = item?.get("name")?.text()?.trim()
            val source = item?.get("source")?.text()
            if (name == null || source == null)
                return Checked.Bad(Strings.settingsBackupFolderMissing(index + 1))
            val normalized =
                SharedFolders.normalize(source)
                    ?: return Checked.Bad(Strings.settingsBackupFolderBadPath(index + 1))
            val problem =
                SharedFolders.nameProblem(name, list)
                    ?: SharedFolders.sourceProblem(normalized, list, rootfs = null)
            if (problem != null)
                return Checked.Bad(Strings.settingsBackupItemProblem(index + 1, name, problem))
            list += SharedFolder(name, normalized)
        }
        return Checked.Ok(foldersJson(list))
    }

    private fun prompts(v: JsonElement): Checked {
        val array = v as? JsonArray ?: return Checked.Bad(Strings.settingsBackupBadList())
        if (array.size > SavedPrompts.MAX)
            return Checked.Bad(Strings.settingsBackupMaxEntries(SavedPrompts.MAX))
        val list = ArrayList<SavedPrompt>()
        for ((index, element) in array.withIndex()) {
            val item = element as? JsonObject
            val name = item?.get("name")?.let { if (it is JsonNull) "" else it.text() }
            val text = item?.get("text")?.text()
            if (name == null || text == null)
                return Checked.Bad(Strings.settingsBackupPromptMissing(index + 1))
            SavedPrompts.problem(emptyList(), name, text)?.let {
                return Checked.Bad(Strings.settingsBackupEntryProblem(index + 1, it))
            }
            list += SavedPrompt("", name.trim(), text)
        }
        return Checked.Ok(promptsJson(list))
    }

    private fun tasks(v: JsonElement): Checked {
        val array = v as? JsonArray ?: return Checked.Bad(Strings.settingsBackupBadList())
        if (array.size > Schedules.MAX_TASKS)
            return Checked.Bad(Strings.settingsBackupMaxItems(Schedules.MAX_TASKS))
        val list = ArrayList<ScheduledTask>()
        for ((index, element) in array.withIndex()) {
            val task =
                taskOf(element) ?: return Checked.Bad(Strings.settingsBackupTaskMissing(index + 1))
            val problem =
                Schedules.problem(
                    Schedules.draftOf(task),
                    Instant.now(),
                    ZoneId.systemDefault(),
                    checkRule = false,
                ) ?: runProblem(task.harness, task.model, task.permissionMode)
            if (problem != null)
                return Checked.Bad(Strings.settingsBackupItemProblem(index + 1, task.name, problem))
            list += task
        }
        return Checked.Ok(tasksJson(list))
    }

    private fun rules(v: JsonElement): Checked {
        val array = v as? JsonArray ?: return Checked.Bad(Strings.settingsBackupBadList())
        if (array.size > NotifyRules.MAX_RULES)
            return Checked.Bad(Strings.settingsBackupMaxEntries(NotifyRules.MAX_RULES))
        val list = ArrayList<NotifyRule>()
        for ((index, element) in array.withIndex()) {
            val rule =
                ruleOf(element) ?: return Checked.Bad(Strings.settingsBackupRuleMissing(index + 1))
            val problem =
                NotifyRules.problem(NotifyRules.draftOf(rule))
                    ?: runProblem(rule.harness, rule.model, rule.permissionMode)
            if (problem != null)
                return Checked.Bad(
                    Strings.settingsBackupEntryNamedProblem(index + 1, rule.name, problem),
                )
            list += rule
        }
        return Checked.Ok(rulesJson(list))
    }

    private fun runProblem(harness: String, model: String?, mode: String): String? {
        val allowed = Harnesses.desc(harness).permissionModes
        return when {
            model != null && !ModelPattern.matches(model) -> Strings.settingsBackupBadModel()
            mode !in allowed -> Strings.settingsBackupUnknownMode(mode.take(40))
            else -> null
        }
    }

    private fun JsonObject.only(keys: Set<String>) = JsonObject(filterKeys { it in keys })

    private fun withTempId(element: JsonElement, keys: Set<String>): JsonObject? =
        (element as? JsonObject)?.let {
            JsonObject(it.only(keys) + ("id" to JsonPrimitive("backup")))
        }

    private fun taskOf(element: JsonElement): ScheduledTask? =
        withTempId(element, TaskFields)?.let {
            runCatching { Schedules.decodeTask(it) }.getOrNull()
        }

    private fun ruleOf(element: JsonElement): NotifyRule? =
        withTempId(element, RuleFields)?.let {
            runCatching { NotifyRules.decodeRule(it) }.getOrNull()
        }

    private fun tasksJson(list: List<ScheduledTask>) =
        JsonArray(list.map { Schedules.encodeTask(it).only(TaskFields) })

    private fun rulesJson(list: List<NotifyRule>) =
        JsonArray(list.map { NotifyRules.encodeRule(it).only(RuleFields) })

    private fun tasksOf(v: JsonElement): List<ScheduledTask> =
        (v as? JsonArray).orEmpty().mapNotNull(::taskOf)

    private fun rulesOf(v: JsonElement): List<NotifyRule> =
        (v as? JsonArray).orEmpty().mapNotNull(::ruleOf)

    private fun promptsJson(list: List<SavedPrompt>): JsonArray = buildJsonArray {
        list.forEach {
            add(
                buildJsonObject {
                    put("name", it.name)
                    put("text", it.text)
                },
            )
        }
    }

    private fun promptsOf(v: JsonElement): List<SavedPrompt> =
        (v as? JsonArray).orEmpty().mapNotNull { element ->
            val item = element as? JsonObject ?: return@mapNotNull null
            SavedPrompt(
                "",
                item["name"]?.text().orEmpty(),
                item["text"]?.text() ?: return@mapNotNull null,
            )
        }

    private fun foldersJson(list: List<SharedFolder>): JsonArray = buildJsonArray {
        list.forEach {
            add(
                buildJsonObject {
                    put("name", it.name)
                    put("source", it.source)
                },
            )
        }
    }
}
