package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.BusySendModes
import com.dzshzx.zeta.core.migration.ArchivedNotifyRule
import com.dzshzx.zeta.core.migration.ArchivedScheduledTask
import com.dzshzx.zeta.core.migration.ZetaPrefsMigration
import com.dzshzx.zeta.core.migration.isArchivedJson
import com.dzshzx.zeta.core.migration.normalizeArchivedJson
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

    /** 没有可导入的内容：现有的不动，也不列进「跳过」。 */
    data object Nothing : Checked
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
    const val VERSION = 2

    /** 备份文件只有几 KB；比这大的不当它是备份。 */
    const val MAX_BYTES = 256 * 1024

    private const val MAX_PINNED = 1000
    internal const val MAX_ARCHIVED_ITEMS = 200
    internal const val MAX_BACKUP_ARRAY_ITEMS = 500
    private val ModelPattern = Regex("[A-Za-z0-9][A-Za-z0-9._:/@\\[\\]-]{0,127}")

    /** 存储里有、但不导出的键：都和这台手机绑在一起，搬到别处没有意义或者会出错。 */
    val machineKeys: Map<String, () -> String> =
        mapOf(
            "phoneDisplay" to Strings::settingsBackupMachinePhoneDisplay,
            "assistantBackend" to Strings::settingsBackupMachineAssistantBackend,
            "updateDevManifest" to Strings::settingsBackupMachineUpdateDevManifest,
            "updateDevCert" to Strings::settingsBackupMachineUpdateDevCert,
            "capsuleSpot" to Strings::settingsBackupMachineCapsuleSpot,
            "mutedApps" to Strings::settingsBackupMachineMutedApps,
            "updateCheckedAt" to Strings::settingsBackupMachineAlarms,
            "updateNotified" to Strings::settingsBackupMachineAlarms,
            ScheduleAlarms.ARMED to Strings::settingsBackupMachineAlarms,
            ZetaPrefsMigration.KEY_SCHEMA_VERSION to Strings::settingsBackupMachineAlarms,
        )

    /** 归属共用中枢的备份键（导出/比对经中枢读取，导入拆到中枢 RPC 写入）。 */
    val HUB_KEYS: Set<String> =
        setOf(
            "dark",
            "autoLoadRemoteImages",
            "wrapLines",
            "busySendMode",
            "pinnedSessions",
            SavedPrompts.KEY,
        )

    /** 仅存中枢、不再由 Android 写入 `zeta.xml` 的备份键（`dark` 在 `zeta.xml` 保留单向冷启动首帧缓存）。 */
    val HUB_ONLY_KEYS: Set<String> = HUB_KEYS - "dark"

    private val TaskFields =
        setOf(
            "name",
            "prompt",
            "rule",
            "enabled",
            "backend",
            "harness",
            "archived",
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
            "archived",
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
            boolSpec("turnTopReading", default = false),
            BackupKeySpec(
                key = "busySendMode",
                read = { prefs ->
                    JsonPrimitive(BusySendModes.normalize(prefs["busySendMode"] as? String))
                },
                check = ::busySendMode,
                write = { v -> BusySendModes.normalize(v.text()) },
            ),
            boolSpec("autoReadAnswers", default = false),
            boolSpec("phoneTools", default = true),
            boolSpec("phoneKeepAliveCharging", default = false),
            boolSpec("phoneKeepAliveWifi", default = false),
            boolSpec("backgroundScreen", default = true),
            boolSpec("browserDesktop", default = true),
            boolSpec("accessibilityGuard", default = true),
            optionalSpec("assistantHarness") { v -> choice(v, Harnesses.ALL) },
            optionalSpec("assistantModel", ::modelName),
            optionalSpec("assistantEffort") { v -> choice(v, EffortLevels.toMap().keys) },
            boolSpec("autoUpdateCheck", default = true),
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
                read = { prefs ->
                    val (active, archived) =
                        Schedules.decodePartitioned(prefs[Schedules.KEY] as? String)
                    encodeBackupWithArchived(
                        active,
                        archived,
                        TaskFields,
                        Schedules::encodeTask,
                        Schedules::encodeArchivedTask,
                    )
                },
                check = ::tasks,
                write = { v ->
                    val now = System.currentTimeMillis()
                    val (active, archived) = partitionBackupArray(v, ::taskOf, ::archivedTaskOf)
                    Schedules.encodeWithArchived(
                        active.map { it.copy(id = Schedules.newId(), created = now) },
                        archived.map { item ->
                            val newId = Schedules.newId()
                            item.copy(id = newId, raw = reassignArchivedRaw(item.raw, newId, now))
                        },
                    )
                },
            ),
            BackupKeySpec(
                key = NotifyRules.KEY,
                read = { prefs ->
                    val (active, archived) =
                        NotifyRules.decodePartitioned(prefs[NotifyRules.KEY] as? String)
                    encodeBackupWithArchived(
                        active,
                        archived,
                        RuleFields,
                        NotifyRules::encodeRule,
                        NotifyRules::encodeArchivedRule,
                    )
                },
                check = ::rules,
                write = { v ->
                    val now = System.currentTimeMillis()
                    val (active, archived) = partitionBackupArray(v, ::ruleOf, ::archivedRuleOf)
                    NotifyRules.encodeWithArchived(
                        active.map { it.copy(id = NotifyRules.newId(), created = now) },
                        archived.map { item ->
                            val newId = NotifyRules.newId()
                            item.copy(id = newId, raw = reassignArchivedRaw(item.raw, newId, now))
                        },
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
        if (text.length > MAX_BYTES || text.toByteArray(Charsets.UTF_8).size > MAX_BYTES) {
            return ParsedBackup.Invalid(Strings.settingsBackupTooLarge())
        }
        val root =
            runCatching { Json.parseToJsonElement(text) }.getOrNull() as? JsonObject
                ?: return ParsedBackup.Invalid(Strings.settingsBackupInvalidJson())
        val headerError = checkHeader(root)
        if (headerError != null) return ParsedBackup.Invalid(headerError)
        val rawVersion = (root["version"] as JsonPrimitive).intOrNull!!
        val rawSettings =
            root["settings"] as? JsonObject
                ?: return ParsedBackup.Invalid(Strings.settingsBackupNoSettings())
        val settings =
            if (rawVersion == ZetaPrefsMigration.SCHEMA_VERSION_V1) {
                ZetaPrefsMigration.migrateBackupSettingsV1ToV2(rawSettings)
            } else {
                rawSettings
            }
        val values = LinkedHashMap<String, JsonElement>()
        val skipped = ArrayList<BackupSkip>()
        parseKnownSpecs(settings, values, skipped)
        parseUnknownKeys(settings, skipped)
        return ParsedBackup.Valid(
            version = VERSION,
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
                Checked.Nothing -> Unit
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
    ): BackupPlan {
        val changes = ArrayList<BackupChange>()
        val unchanged = ArrayList<String>()
        for ((key, value) in backup.values) {
            val spec = byKey.getValue(key)
            val now = spec.read(prefs)
            if (now == value) unchanged += key else changes += BackupChange(key, now, value)
        }
        return BackupPlan(changes, unchanged, backup.skipped)
    }

    /** 导入第三步：要写回存储的值（键 → 值，null 表示删掉这一键）。只写会改的项。 */
    fun writes(backup: ParsedBackup.Valid, plan: BackupPlan): Map<String, Any?> =
        plan.changes.associate { change ->
            change.key to byKey.getValue(change.key).write(backup.values.getValue(change.key))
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
        val ids = array.mapNotNull { elem ->
            val raw = elem.text() ?: return Checked.Bad(Strings.settingsBackupBadSessionId())
            val sid = raw.substringAfterLast('/')
            if (!SessionIdPattern.matches(sid))
                return Checked.Bad(Strings.settingsBackupBadSessionId())
            raw.takeIf { '/' in it } // 没有设备前缀的是旧版手机 Linux 里的会话
        }
        // 空清单不导入：旧版备份从不带远程设备的置顶，照它写会清掉还没存到主机上的那些
        if (ids.isEmpty())
            return if (array.isEmpty()) Checked.Nothing
            else Checked.Bad(Strings.settingsBackupOnlyPhoneLinux())
        return Checked.Ok(
            buildJsonArray { ids.distinct().sorted().forEach { add(JsonPrimitive(it)) } },
        )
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
        if (array.size > MAX_BACKUP_ARRAY_ITEMS) {
            return Checked.Bad(Strings.settingsBackupMaxItems(MAX_BACKUP_ARRAY_ITEMS))
        }
        val active = ArrayList<ScheduledTask>()
        val archived = ArrayList<ArchivedScheduledTask>()
        for ((index, element) in array.withIndex()) {
            if (isPhoneLocal(element)) continue
            if (isArchivedJson(element)) {
                if (archived.size >= MAX_ARCHIVED_ITEMS) {
                    return Checked.Bad(Strings.settingsBackupMaxItems(MAX_ARCHIVED_ITEMS))
                }
                val item =
                    archivedTaskOf(element)
                        ?: return Checked.Bad(Strings.settingsBackupTaskMissing(index + 1))
                val problem =
                    archivedItemProblem(
                        rawName = item.name,
                        prompt = item.prompt,
                        raw = item.raw,
                        maxName = Schedules.MAX_NAME,
                        maxPrompt = Schedules.MAX_PROMPT,
                        nameMissing = Strings::scheduleNameMissing,
                        nameTooLong = Strings::scheduleNameTooLong,
                        promptMissing = Strings::schedulePromptMissing,
                        promptTooLong = Strings::schedulePromptTooLong,
                        cwdInvalid = Strings::scheduleCwdNotAbsolute,
                    )
                if (problem != null) {
                    return Checked.Bad(
                        Strings.settingsBackupItemProblem(index + 1, item.name, problem),
                    )
                }
                archived += item
                continue
            }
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
            active += task
            if (active.size > Schedules.MAX_TASKS)
                return Checked.Bad(Strings.settingsBackupMaxItems(Schedules.MAX_TASKS))
        }
        if (active.isEmpty() && archived.isEmpty() && array.isNotEmpty())
            return Checked.Bad(Strings.settingsBackupOnlyPhoneLinux())
        return Checked.Ok(
            encodeBackupWithArchived(
                active,
                archived,
                TaskFields,
                Schedules::encodeTask,
                Schedules::encodeArchivedTask,
            ),
        )
    }

    private fun rules(v: JsonElement): Checked {
        val array = v as? JsonArray ?: return Checked.Bad(Strings.settingsBackupBadList())
        if (array.size > MAX_BACKUP_ARRAY_ITEMS) {
            return Checked.Bad(Strings.settingsBackupMaxEntries(MAX_BACKUP_ARRAY_ITEMS))
        }
        val active = ArrayList<NotifyRule>()
        val archived = ArrayList<ArchivedNotifyRule>()
        for ((index, element) in array.withIndex()) {
            if (isPhoneLocal(element)) continue
            if (isArchivedJson(element)) {
                if (archived.size >= MAX_ARCHIVED_ITEMS) {
                    return Checked.Bad(Strings.settingsBackupMaxEntries(MAX_ARCHIVED_ITEMS))
                }
                val item =
                    archivedRuleOf(element)
                        ?: return Checked.Bad(Strings.settingsBackupRuleMissing(index + 1))
                val problem =
                    archivedItemProblem(
                        rawName = item.name,
                        prompt = item.prompt,
                        raw = item.raw,
                        maxName = NotifyRules.MAX_NAME,
                        maxPrompt = NotifyRules.MAX_PROMPT,
                        nameMissing = Strings::notifyProblemName,
                        nameTooLong = Strings::notifyProblemNameLong,
                        promptMissing = Strings::notifyProblemPrompt,
                        promptTooLong = Strings::notifyProblemPromptLong,
                        cwdInvalid = Strings::notifyProblemCwd,
                    )
                if (problem != null) {
                    return Checked.Bad(
                        Strings.settingsBackupEntryNamedProblem(index + 1, item.name, problem),
                    )
                }
                archived += item
                continue
            }
            val rule =
                ruleOf(element) ?: return Checked.Bad(Strings.settingsBackupRuleMissing(index + 1))
            val problem =
                NotifyRules.problem(NotifyRules.draftOf(rule))
                    ?: runProblem(rule.harness, rule.model, rule.permissionMode)
            if (problem != null)
                return Checked.Bad(
                    Strings.settingsBackupEntryNamedProblem(index + 1, rule.name, problem),
                )
            active += rule
            if (active.size > NotifyRules.MAX_RULES)
                return Checked.Bad(Strings.settingsBackupMaxEntries(NotifyRules.MAX_RULES))
        }
        if (active.isEmpty() && archived.isEmpty() && array.isNotEmpty())
            return Checked.Bad(Strings.settingsBackupOnlyPhoneLinux())
        return Checked.Ok(
            encodeBackupWithArchived(
                active,
                archived,
                RuleFields,
                NotifyRules::encodeRule,
                NotifyRules::encodeArchivedRule,
            ),
        )
    }

    /** 旧版备份里在手机 Linux 上跑的任务或规则：丢弃它，不算整张清单坏了。 */
    private fun isPhoneLocal(element: JsonElement): Boolean =
        element is JsonObject && element.hostBackend() == null

    private fun runProblem(
        harness: String,
        model: String?,
        mode: String,
    ): String? {
        if (model != null && !ModelPattern.matches(model)) return Strings.settingsBackupBadModel()
        return if (Harnesses.desc(harness).permissionModeOption(mode) == null) {
            Strings.settingsBackupUnknownMode(mode.clipChars(40))
        } else {
            null
        }
    }

    private fun reassignArchivedRaw(raw: JsonObject, newId: String, now: Long): JsonObject =
        normalizeArchivedJson(
            JsonObject(raw + ("id" to JsonPrimitive(newId)) + ("created" to JsonPrimitive(now))),
        )

    private fun JsonObject.optionalText(key: String): String? {
        val elem = this[key]
        return if (elem != null && elem !is JsonNull) elem.text() else ""
    }

    private fun archivedItemProblem(
        rawName: String,
        prompt: String,
        raw: JsonObject,
        maxName: Int,
        maxPrompt: Int,
        nameMissing: () -> String,
        nameTooLong: (Int) -> String,
        promptMissing: () -> String,
        promptTooLong: (Int) -> String,
        cwdInvalid: () -> String,
    ): String? {
        val name = rawName.trim()
        val cwdText = raw.optionalText("cwd")
        val cwd = cwdText?.trim().orEmpty()
        val modelText = raw.optionalText("model")
        val model = modelText?.takeIf { it.isNotBlank() }
        return when {
            name.isEmpty() -> nameMissing()
            name.length > maxName -> nameTooLong(maxName)
            prompt.isBlank() -> promptMissing()
            prompt.length > maxPrompt -> promptTooLong(maxPrompt)
            cwdText == null || (cwd.isNotEmpty() && (!cwd.startsWith("/") || '\n' in cwd)) ->
                cwdInvalid()
            modelText == null || (model != null && !ModelPattern.matches(model)) ->
                Strings.settingsBackupBadModel()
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

    private fun archivedTaskOf(element: JsonElement): ArchivedScheduledTask? =
        withTempId(element, TaskFields)?.let { obj ->
            Schedules.decodeRule(obj["rule"] as? JsonObject) ?: return null
            runCatching { Schedules.decodeArchivedTask(obj) }.getOrNull()
        }

    private fun ruleOf(element: JsonElement): NotifyRule? =
        withTempId(element, RuleFields)?.let {
            runCatching { NotifyRules.decodeRule(it) }.getOrNull()
        }

    private fun archivedRuleOf(element: JsonElement): ArchivedNotifyRule? =
        withTempId(element, RuleFields)?.let { obj ->
            runCatching { NotifyRules.decodeArchivedRule(obj) }
                .getOrNull()
                ?.takeIf { it.packageName.isNotEmpty() }
        }

    private fun <T, A> encodeBackupWithArchived(
        active: List<T>,
        archived: List<A>,
        fields: Set<String>,
        encodeActive: (T) -> JsonObject,
        encodeArchived: (A) -> JsonObject,
    ): JsonArray =
        JsonArray(
            active.map { encodeActive(it).only(fields) } +
                archived.map { normalizeArchivedJson(encodeArchived(it).only(fields)) },
        )

    private fun <T, A> partitionBackupArray(
        v: JsonElement,
        decodeActive: (JsonElement) -> T?,
        decodeArchived: (JsonElement) -> A?,
    ): Pair<List<T>, List<A>> {
        val active = ArrayList<T>()
        val archived = ArrayList<A>()
        for (element in (v as? JsonArray).orEmpty()) {
            if (isArchivedJson(element)) {
                decodeArchived(element)?.let(archived::add)
            } else {
                decodeActive(element)?.let(active::add)
            }
        }
        return active to archived
    }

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
}
