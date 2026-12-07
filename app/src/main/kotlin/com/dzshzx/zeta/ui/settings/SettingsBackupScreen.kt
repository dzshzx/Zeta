package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.HubImportedSettings
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.PrefsListStore
import com.dzshzx.zeta.core.SavedPromptStore
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.SessionIdPattern
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SharedFolders
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.HubPrefsPatch
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.writeText
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPrompts
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.DialogSectionTitle
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.pane.exportFileName
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 读完备份文件、比对过当前设置后要给人看的结果。 */
private sealed interface ImportReview {
    data class Failed(val reason: String) : ImportReview

    data class Ready(val backup: BackupFile.Valid, val plan: ImportPlan) : ImportReview
}

/** 当前正在进行的备份文件操作。 */
private enum class BackupOp {
    Export,
    Import,
}

/**
 * “备份与恢复”页的状态：正在读写文件、导入前的核对结果，以及打开系统“保存到”“打开”的两个入口。 页面列表里的两行和 dialogs
 * 里的对话框（[SettingsBackupDialogs]）共用这一份。
 */
@Stable
private class SettingsBackupState {
    var activeOp by mutableStateOf<BackupOp?>(null)
    val busy: Boolean
        get() = activeOp != null

    var review by mutableStateOf<ImportReview?>(null)
    var export: () -> Unit = {}
    var import: () -> Unit = {}
}

@Composable
private fun rememberSettingsBackup(): SettingsBackupState {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val sessionList = LocalSessionList.current
    val prompts = LocalPrompts.current
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    val state = remember { SettingsBackupState() }
    val exportLauncher =
        rememberLauncherForActivityResult(
            ActivityResultContracts.CreateDocument("application/json"),
        ) { uri ->
            if (uri == null) return@rememberLauncherForActivityResult
            scope.launch {
                state.activeOp = BackupOp.Export
                val ok =
                    withContext(Dispatchers.IO) {
                        writeBackupFile(
                            context,
                            settings,
                            deviceSettings,
                            sessionList,
                            prompts,
                            bridge,
                            uri,
                        )
                    }
                state.activeOp = null
                context.showToast(
                    if (ok) Strings.settingsBackupExported()
                    else Strings.settingsBackupExportFailed(),
                    long = !ok,
                )
            }
        }
    val importLauncher =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
            if (uri == null) return@rememberLauncherForActivityResult
            scope.launch {
                state.activeOp = BackupOp.Import
                state.review =
                    withContext(Dispatchers.IO) {
                        readBackup(
                            context,
                            settings,
                            deviceSettings,
                            sessionList,
                            prompts,
                            bridge,
                            uri,
                        )
                    }
                state.activeOp = null
            }
        }
    state.export = {
        runCatching {
            exportLauncher.launch(
                exportFileName(Strings.settingsBackupFileName(), extension = "json"),
            )
        }
    }
    state.import = {
        runCatching {
            importLauncher.launch(
                arrayOf("application/json", "text/plain", "application/octet-stream"),
            )
        }
    }
    return state
}

/**
 * 设置 › 备份与恢复：把 Zeta 自己的设置存成一个 JSON 文件（系统的“保存到”），或从文件导入（系统的“打开”）。 导入前列出会改哪几项、跳过哪几项，确认后才写。转换和校验在
 * [SettingsBackup]。
 */
@Composable
internal fun SettingsBackupScreen(onBack: () -> Unit) {
    val state = rememberSettingsBackup()
    MiuixPage(
        title = Strings.settingsBackupTitle(),
        onBack = onBack,
        dialogs = { SettingsBackupDialogs(state) },
    ) {
        item(key = "backup") {
            // 备份里是外观、聊天、手机操作、数字助理的模型、置顶、共享文件夹、常用指令、定时任务和通知触发（[SettingsBackup.items]）；
            // 新对话的默认值是 Claude Code 的配置，不在里面；只属于这台手机的（Linux 环境的位置和用户、调试用的屏幕编号、各种缓存、
            // 闹钟登记）不导出，见 [SettingsBackup.machineKeys]；定时任务和通知触发只带规则本身，不带运行记录
            PreferenceGroup(footer = Strings.settingsBackupFooter()) {
                item {
                    BackupActionRow(
                        title = Strings.settingsBackupExport(),
                        summary = Strings.settingsBackupExportSummary(),
                        active = state.activeOp == BackupOp.Export,
                        enabled = !state.busy,
                        onClick = state.export,
                    )
                }
                item {
                    BackupActionRow(
                        title = Strings.settingsBackupImport(),
                        summary = Strings.settingsBackupImportSummary(),
                        active = state.activeOp == BackupOp.Import,
                        enabled = !state.busy,
                        onClick = state.import,
                    )
                }
            }
        }
    }
}

@Composable
private fun BackupActionRow(
    title: String,
    summary: String,
    active: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    ActionRow(
        title = title,
        summary = if (active) Strings.settingsBackupWorking() else summary,
        busy = active,
        enabled = enabled,
        onClick = onClick,
    )
}

/** 导入前的核对：读不了、没有要改的、确认导入。放在页面的 dialogs 里。 */
@Composable
private fun SettingsBackupDialogs(state: SettingsBackupState) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    val prompts = LocalPrompts.current
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    // 关掉的对话框还要播完退场动画，内容取最后一次的
    val shown = state.review
    val last = rememberRetained(shown)
    val failed = last as? ImportReview.Failed
    val ready = last as? ImportReview.Ready
    NoticeDialog(
        show = shown is ImportReview.Failed,
        title = Strings.settingsBackupCantImport(),
        summary = failed?.reason,
        onDismissRequest = { state.review = null },
    )
    ImportPlanSheet(
        show = shown is ImportReview.Ready,
        plan = ready?.plan,
        onConfirm = {
            val confirmed = state.review as? ImportReview.Ready
            state.review = null
            if (confirmed != null) {
                scope.launch {
                    val writes = SettingsBackup.writes(confirmed.backup, confirmed.plan)
                    val result =
                        applyBackup(
                            context,
                            settings,
                            deviceSettings,
                            conversations,
                            prompts,
                            bridge,
                            writes,
                        )
                    context.showToast(
                        importMessage(result, writes.size),
                        long = result != BackupWrite.Done,
                    )
                }
            }
        },
        onDismiss = { state.review = null },
    )
}

/** 导入前的变更清单半屏面板：有变更时提供取消/导入，无变更时只提供关闭。 */
@Composable
private fun ImportPlanSheet(
    show: Boolean,
    plan: ImportPlan?,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    val hasChanges = plan?.changes?.isNotEmpty() == true
    PageBottomSheet(
        show = show,
        onDismissRequest = onDismiss,
        title =
            if (hasChanges) Strings.settingsBackupImportConfirm()
            else Strings.settingsBackupNothingToChange(),
        bottomBar = {
            if (hasChanges) {
                ButtonBar(
                    ButtonBarAction(Strings.commonCancel(), onClick = onDismiss),
                    ButtonBarAction(
                        Strings.settingsBackupImportButton(),
                        role = ButtonRole.Primary,
                        onClick = onConfirm,
                    ),
                )
            } else {
                ButtonBar(
                    ButtonBarAction(
                        Strings.commonClose(),
                        role = ButtonRole.Primary,
                        onClick = onDismiss,
                    ),
                )
            }
        },
    ) {
        if (plan != null) PlanDetails(plan)
    }
}

/** 确认面板里的清单：会改的（原来 → 备份里的）、跳过的及原因、和当前一样的。 */
@Composable
private fun PlanDetails(plan: ImportPlan) {
    val colors = MiuixTheme.colorScheme
    val body = MiuixTheme.textStyles.body2
    val cardPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp)
    if (plan.changes.isNotEmpty()) {
        DialogSectionTitle(Strings.settingsBackupWillOverwrite(plan.changes.size))
        GlassSectionCard(insideMargin = cardPadding) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                for (change in plan.changes) {
                    Text(
                        Strings.settingsBackupChange(change.label, change.from, change.to),
                        style = body,
                        color = colors.onBackground,
                    )
                }
            }
        }
    }
    if (plan.skipped.isNotEmpty()) {
        DialogSectionTitle(Strings.settingsBackupSkipping(plan.skipped.size))
        GlassSectionCard(insideMargin = cardPadding) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                for (item in plan.skipped) {
                    SmallNote(Strings.settingsBackupSkipReason(item.label, item.reason))
                }
            }
        }
    }
    if (plan.unchanged.isNotEmpty()) {
        GlassSectionCard(insideMargin = cardPadding) {
            SmallNote(
                Strings.settingsBackupUnchanged(
                    plan.unchanged.size,
                    plan.unchanged.joinToString(Strings.commonListSeparator()),
                ),
            )
        }
    }
}

/** 合并 Android 本机设置与共用中枢当前状态，生成供备份导出与导入比对使用的统一快照。耗时（含中枢 RPC），别在主线程调用。 */
internal fun backupSnapshot(
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    sessionList: SessionList,
    prompts: SavedPromptStore,
    bridge: HubBridge?,
): Map<String, Any?> {
    val out = HashMap<String, Any?>(settings.snapshot())
    for (key in SettingsBackup.HUB_KEYS) out.remove(key)

    val prefs = bridge?.config?.readPrefs()
    val dark = if (prefs != null) prefs.dark else deviceSettings.darkTheme
    if (dark != null) out["dark"] = dark
    out["autoLoadRemoteImages"] = prefs?.autoLoadRemoteImages ?: deviceSettings.autoLoadRemoteImages
    out["busySendMode"] = prefs?.busySendMode ?: deviceSettings.busySendMode
    out["autoUpdateCheck"] = prefs?.autoUpdateCheck ?: deviceSettings.autoUpdateCheck
    out["sessionSort"] = (prefs?.sessionSort ?: sessionList.sort).key

    val localClaude =
        bridge?.config?.readLocalClaude(Backends.LOCAL)
            ?: deviceSettings.claudeLocal(Backends.LOCAL)
    out["autoCompact"] = localClaude.autoCompact
    localClaude.compactPercent?.let { out["autoCompactPercent"] = it }
    out["autoTitle"] = localClaude.autoTitle
    out["defaultHarness"] = deviceSettings.defaultHarness(Backends.LOCAL)
    if (settings.env != null) {
        out["cwd"] =
            localClaude.cwd.takeIf { it.isNotEmpty() } ?: deviceSettings.defaultCwd(Backends.LOCAL)
    }

    val rawPins = bridge?.sessions?.listPins() ?: sessionList.pinnedKeys
    out["pinnedSessions"] = rawPins.filterTo(LinkedHashSet(), SessionIdPattern::matches)
    out[SavedPrompts.KEY] = SavedPrompts.encode(prompts.load())
    return out
}

private fun writeBackupFile(
    context: Context,
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    sessionList: SessionList,
    prompts: SavedPromptStore,
    bridge: HubBridge?,
    uri: Uri,
): Boolean {
    val exportedAt = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ssXXX", Locale.US).format(Date())
    return context.writeText(
        uri,
        SettingsBackup.export(
            backupSnapshot(settings, deviceSettings, sessionList, prompts, bridge),
            BuildConfig.VERSION_NAME,
            exportedAt,
        ),
    )
}

/** 读文件、校验、和当前设置比对。耗时（读文件，查工作目录与中枢状态），别在主线程调用。 */
private fun readBackup(
    context: Context,
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    sessionList: SessionList,
    prompts: SavedPromptStore,
    bridge: HubBridge?,
    uri: Uri,
): ImportReview {
    val bytes =
        runCatching {
            context.contentResolver.openInputStream(uri)?.use {
                it.readNBytes(SettingsBackup.MAX_BYTES + 1)
            }
        }
            .getOrNull() ?: return ImportReview.Failed(Strings.settingsBackupCantRead())
    if (bytes.size > SettingsBackup.MAX_BYTES)
        return ImportReview.Failed(Strings.settingsBackupTooLarge())
    val backup =
        when (val parsed = SettingsBackup.parse(bytes.toString(Charsets.UTF_8))) {
            is BackupFile.Invalid -> return ImportReview.Failed(parsed.reason)
            is BackupFile.Valid -> parsed
        }
    val extraSkips = HashMap<String, String>()
    (backup.values["cwd"] as? JsonPrimitive)?.contentOrNull?.let { cwd ->
        cwdProblem(settings, deviceSettings, bridge, cwd)?.let { extraSkips["cwd"] = it }
    }
    return ImportReview.Ready(
        backup,
        SettingsBackup.plan(
            backup,
            backupSnapshot(settings, deviceSettings, sessionList, prompts, bridge),
            extraSkips,
        ),
    )
}

/** 备份里的默认工作目录在这台手机的 Linux 环境里用不了的原因；能用返回 null。 */
internal fun cwdProblem(
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    bridge: HubBridge?,
    cwd: String,
): String? {
    if (settings.env == null) return Strings.settingsBackupCwdNoEnv()
    if (deviceSettings.defaultCwd(Backends.LOCAL) == cwd) return null
    val kind =
        bridge?.composer?.checkPaths(Backends.LOCAL, listOf(cwd))?.firstOrNull() ?: PathKind.Unknown
    return when (kind) {
        PathKind.Folder -> null
        PathKind.Missing -> Strings.settingsBackupCwdMissing()
        PathKind.File -> Strings.settingsBackupCwdIsFile()
        PathKind.Denied -> Strings.settingsBackupCwdDenied()
        else -> Strings.settingsBackupCwdUnknown()
    }
}

/** 导入写入的结果，见 [writeBackup]。 */
internal enum class BackupWrite {
    Done,

    /** 要写进中枢的项对应的中枢桥还没挂上：什么都没写。 */
    HubNotReady,

    /** 中枢那段有一步没写成：本机部分没动，中枢里可能已写了一部分，再导入一次会整段重写。 */
    HubFailed,

    /** 中枢那段写成了，本机部分（`zeta.xml`、定时任务、通知触发）没写成。 */
    LocalFailed,
}

/** [writeBackup] 的结果：[status] 是写到了哪一步；[hubWritten] 是中枢里已经写成的项（键和导入的值），中途失败时也只含写成的那几步。 */
internal class BackupResult(val status: BackupWrite, val hubWritten: Map<String, Any?>)

/** 写回中枢与 Android 本机设置，把中枢里写成的项同步进内存，全部写成时按需重建空白新对话。返回写入结果；在主线程上调用。 */
internal suspend fun applyBackup(
    context: Context,
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    conversations: ConversationStore,
    prompts: SavedPromptStore,
    bridge: HubBridge?,
    writes: Map<String, Any?>,
): BackupWrite {
    val result =
        withContext(Dispatchers.IO) { writeBackup(context, settings, prompts, bridge, writes) }
    // 中枢的同步写不回推内存：写成几项就同步几项，中途失败时设置页也和中枢一致
    deviceSettings.applyImported(HubImportedSettings.fromWrites(result.hubWritten))
    if (result.status != BackupWrite.Done) return result.status
    conversations.renewBlank()
    // 共享了内部存储的目录时，Linux 用户要在 media_rw 组里才能读写，和在共享文件夹页添加时一样补上
    val config = settings.env
    if (
        "sharedFolders" in writes &&
            config != null &&
            settings.sharedFolders.any { SharedFolders.isMediaStorage(it.source) }
    ) {
        withContext(Dispatchers.IO) { SharedFolders.ensureMediaGroup(config) }
    }
    return result.status
}

/** 导入结束时的提示文字。 */
private fun importMessage(result: BackupWrite, count: Int): String =
    when (result) {
        BackupWrite.Done -> Strings.settingsBackupImported(count)
        BackupWrite.HubNotReady -> Strings.settingsBackupHubNotReady()
        BackupWrite.HubFailed -> Strings.settingsBackupHubFailed()
        BackupWrite.LocalFailed -> Strings.settingsBackupLocalFailed()
    }

/**
 * 写入导入的值：先经中枢 RPC 写归属共用中枢的部分（[restoreHubBackup]），全部写成后再写 Android 本机部分（[restoreBackup]）。
 * 中枢那段可以重写，本机部分整份替换定时任务与通知触发、不便撤回，所以放在后面。耗时，别在主线程调用。
 */
internal fun writeBackup(
    context: Context,
    settings: Settings,
    prompts: SavedPromptStore,
    bridge: HubBridge?,
    writes: Map<String, Any?>,
): BackupResult {
    if (missingHubBridge(bridge, writes)) return BackupResult(BackupWrite.HubNotReady, emptyMap())
    val written = LinkedHashMap<String, Any?>()
    val status =
        when {
            !restoreHubBackup(prompts, bridge, writes, written) -> BackupWrite.HubFailed
            !restoreBackup(context, settings, writes) -> BackupWrite.LocalFailed
            else -> BackupWrite.Done
        }
    return BackupResult(status, written)
}

/** [writes] 里有要写进中枢的项、而统一中枢桥还没挂上。 */
private fun missingHubBridge(bridge: HubBridge?, writes: Map<String, Any?>): Boolean =
    bridge == null && writes.keys.any { it in HUB_STEP_KEYS }

/**
 * 把导入要写的值中归属 Android 的部分写回 `zeta.xml`，成功返回 true。可以在后台线程调用。 存成清单的几项（定时任务、通知触发）经各自的 store
 * 写；归属共用中枢的键不写进 `zeta.xml`，另由 [restoreHubBackup] 走中枢 RPC 写入。
 */
internal fun restoreBackup(
    context: Context,
    settings: Settings,
    writes: Map<String, Any?>,
): Boolean {
    val stores = listOf<PrefsListStore<*>>(ScheduleStore, NotifyRuleStore).associateBy { it.key }
    val androidWrites = writes.filterKeys { it !in SettingsBackup.HUB_KEYS }
    if (!settings.restore(androidWrites.filterKeys { it !in stores })) return false
    for ((key, value) in androidWrites) stores[key]?.replace(context, value as String?)
    return true
}

/** 导入写中枢的一步：[keys] 是这一步经一次 RPC 写的项，[write] 拿到 `writes` 里属于这几项的部分，写成返回 true。 */
private class HubStep(
    val keys: Set<String>,
    val write: (SavedPromptStore, HubBridge?, Map<String, Any?>) -> Boolean,
)

/** 经中枢写进本机 Claude Code 配置的几项。 */
private val HUB_CLAUDE_KEYS = setOf("autoCompact", "autoCompactPercent", "autoTitle")

/** 写中枢的各步，按先后排。 */
private val HUB_STEPS =
    listOf(
        HubStep(setOf("dark", "autoLoadRemoteImages", "busySendMode", "autoUpdateCheck")) {
            _,
            bridge,
            writes ->
            restoreHubPrefs(bridge, writes)
        },
        HubStep(HUB_CLAUDE_KEYS) { _, bridge, writes -> restoreHubClaude(bridge, writes) },
        HubStep(setOf("defaultHarness")) { _, bridge, writes ->
            restoreHubDefaultHarness(bridge, writes)
        },
        HubStep(setOf("sessionSort")) { _, bridge, writes -> restoreHubSort(bridge, writes) },
        HubStep(setOf("pinnedSessions")) { _, bridge, writes -> restoreHubPins(bridge, writes) },
        HubStep(setOf(SavedPrompts.KEY)) { prompts, _, writes ->
            restoreHubPrompts(prompts, writes)
        },
        HubStep(setOf("cwd")) { _, bridge, writes -> restoreHubCwd(bridge, writes) },
    )

/** 写中枢的各步管到的项：[SettingsBackup.HUB_KEYS] 加上默认工作目录。 */
internal val HUB_STEP_KEYS: Set<String> = HUB_STEPS.flatMapTo(HashSet()) { it.keys }

/**
 * 把导入要写的值中归属共用中枢的部分按 [HUB_STEPS] 逐步经中枢 RPC 同步落盘，每写成一步就把它的项记进 [written]； 负责的中枢桥没挂上或有一步没写成时停在那一步、返回
 * false。耗时，别在主线程调用。
 */
internal fun restoreHubBackup(
    prompts: SavedPromptStore,
    bridge: HubBridge?,
    writes: Map<String, Any?>,
    written: MutableMap<String, Any?>,
): Boolean {
    for (step in HUB_STEPS) {
        val part = writes.filterKeys { it in step.keys }
        if (part.isEmpty()) continue
        if (!step.write(prompts, bridge, part)) return false
        written += part
    }
    return true
}

/** [writes] 里归中枢偏好的几项。 */
private fun hubPrefsPatch(writes: Map<String, Any?>) =
    HubPrefsPatch(
        darkSet = "dark" in writes,
        dark = writes["dark"] as? Boolean,
        autoLoadRemoteImages = writes["autoLoadRemoteImages"] as? Boolean,
        busySendMode = writes["busySendMode"] as? String,
        autoUpdateCheck = writes["autoUpdateCheck"] as? Boolean,
    )

private fun restoreHubPrefs(bridge: HubBridge?, writes: Map<String, Any?>): Boolean {
    val patch = hubPrefsPatch(writes)
    if (patch.isEmpty) return true
    return bridge?.config?.setPrefsSync(patch) == true
}

private fun restoreHubClaude(bridge: HubBridge?, writes: Map<String, Any?>): Boolean {
    val pct = writes["autoCompactPercent"] as? Int
    return bridge
        ?.config
        ?.setLocalClaudeSync(
            backend = Backends.LOCAL,
            autoCompact = writes["autoCompact"] as? Boolean,
            compactPercent = pct,
            clearCompactPercent = "autoCompactPercent" in writes && pct == null,
            autoTitle = writes["autoTitle"] as? Boolean,
        ) != null
}

private fun restoreHubSort(bridge: HubBridge?, writes: Map<String, Any?>): Boolean {
    val sortKey = writes["sessionSort"] as? String ?: return true
    return bridge?.sessions?.setSortSync(SessionSort.of(sortKey)) == true
}

private fun restoreHubPins(bridge: HubBridge?, writes: Map<String, Any?>): Boolean {
    val pins = (writes["pinnedSessions"] as? Set<*>).orEmpty().filterIsInstance<String>()
    return bridge?.sessions?.importPins(pins) == true
}

private fun restoreHubPrompts(prompts: SavedPromptStore, writes: Map<String, Any?>): Boolean {
    val list = SavedPrompts.decode(writes[SavedPrompts.KEY] as? String)
    return prompts.replace(list).isSuccess
}

private fun restoreHubCwd(bridge: HubBridge?, writes: Map<String, Any?>): Boolean {
    val cwd = writes["cwd"] as? String ?: return true
    return bridge?.sessions?.setDeviceCwdSync(Backends.LOCAL, cwd) == true
}

private fun restoreHubDefaultHarness(bridge: HubBridge?, writes: Map<String, Any?>): Boolean {
    val harness = writes["defaultHarness"] as? String ?: return true
    return bridge?.config?.setDefaultHarnessSync(Backends.LOCAL, harness) == true
}
