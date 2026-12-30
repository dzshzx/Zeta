package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.ConversationStore
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.HubImportedSettings
import com.dzshzx.zeta.core.PrefsListStore
import com.dzshzx.zeta.core.SavedPromptStore
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.SessionIdPattern
import com.dzshzx.zeta.core.SessionList
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.hub.BusySendModes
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
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalPrompts
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmButtonBar
import com.dzshzx.zeta.ui.components.miuix.DialogSectionTitle
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SheetSectionCard
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.pane.exportFileName
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private sealed interface ImportReview {
    data class Failed(val reason: String) : ImportReview

    data class Ready(val backup: BackupFile.Valid, val plan: ImportPlan) : ImportReview
}

private enum class BackupOp {
    Export,
    Import,
}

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

@Composable
internal fun SettingsBackupScreen(onBack: () -> Unit) {
    val state = rememberSettingsBackup()
    MiuixPage(
        title = Strings.settingsBackupTitle(),
        onBack = onBack,
        dialogs = { SettingsBackupDialogs(state) },
    ) {
        item(key = "backup") {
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

@Composable
private fun SettingsBackupDialogs(state: SettingsBackupState) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    val prompts = LocalPrompts.current
    val bridge = LocalHubBridge.current
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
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
                            platform.schedules,
                            platform.notifyRules,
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
        bottomBar =
            if (hasChanges) {
                {
                    ConfirmButtonBar(
                        confirmText = Strings.settingsBackupImportButton(),
                        onConfirm = onConfirm,
                        onDismissRequest = onDismiss,
                    )
                }
            } else {
                null
            },
    ) {
        if (plan != null) PlanDetails(plan)
    }
}

@Composable
private fun PlanDetails(plan: ImportPlan) {
    val colors = MiuixTheme.colorScheme
    val body = MiuixTheme.textStyles.body2
    if (plan.changes.isNotEmpty()) {
        DialogSectionTitle(Strings.settingsBackupWillOverwrite(plan.changes.size))
        SheetSectionCard(insideMargin = CardRowPadding) {
            Column(verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs)) {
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
        SheetSectionCard(insideMargin = CardRowPadding) {
            Column(verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs)) {
                for (item in plan.skipped) {
                    SmallNote(Strings.settingsBackupSkipReason(item.label, item.reason))
                }
            }
        }
    }
    if (plan.unchanged.isNotEmpty()) {
        SheetSectionCard(insideMargin = CardRowPadding) {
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
    out["wrapLines"] = prefs?.wrapLines ?: deviceSettings.wrapLines
    out["busySendMode"] = prefs?.busySendMode ?: deviceSettings.busySendMode

    val rawPins = bridge?.sessions?.listPins() ?: sessionList.pinnedKeys
    out["pinnedSessions"] =
        rawPins.filterTo(LinkedHashSet()) { SessionIdPattern.matches(it.substringAfterLast('/')) }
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
    return ImportReview.Ready(
        backup,
        SettingsBackup.plan(
            backup,
            backupSnapshot(settings, deviceSettings, sessionList, prompts, bridge),
        ),
    )
}

internal enum class BackupWrite {
    Done,
    HubNotReady,
    HubFailed,
    LocalFailed,
}

internal class BackupResult(val status: BackupWrite, val imported: HubImportedSettings)

internal suspend fun applyBackup(
    context: Context,
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    conversations: ConversationStore,
    prompts: SavedPromptStore,
    bridge: HubBridge?,
    writes: Map<String, Any?>,
    schedules: ScheduleStore = ScheduleStore.forContext(context),
    notifyRules: NotifyRuleStore = NotifyRuleStore.forContext(context),
): BackupWrite {
    val result =
        withContext(Dispatchers.IO) {
            writeBackup(context, settings, prompts, bridge, writes, schedules, notifyRules)
        }
    deviceSettings.applyImported(result.imported)
    if (result.status != BackupWrite.Done) return result.status
    conversations.renewBlank()
    return result.status
}

private fun importMessage(result: BackupWrite, count: Int): String =
    when (result) {
        BackupWrite.Done -> Strings.settingsBackupImported(count)
        BackupWrite.HubNotReady -> Strings.settingsBackupHubNotReady()
        BackupWrite.HubFailed -> Strings.settingsBackupHubFailed()
        BackupWrite.LocalFailed -> Strings.settingsBackupLocalFailed()
    }

internal fun writeBackup(
    context: Context,
    settings: Settings,
    prompts: SavedPromptStore,
    bridge: HubBridge?,
    writes: Map<String, Any?>,
    schedules: ScheduleStore = ScheduleStore.forContext(context),
    notifyRules: NotifyRuleStore = NotifyRuleStore.forContext(context),
): BackupResult {
    if (missingHubBridge(bridge, writes)) {
        return BackupResult(BackupWrite.HubNotReady, HubImportedSettings())
    }
    var imported = HubImportedSettings()
    val status =
        when {
            !restoreHubBackup(prompts, bridge, writes) { imported = it(imported) } ->
                BackupWrite.HubFailed
            !restoreBackup(context, settings, writes, schedules, notifyRules) ->
                BackupWrite.LocalFailed
            else -> BackupWrite.Done
        }
    return BackupResult(status, imported)
}

private fun missingHubBridge(bridge: HubBridge?, writes: Map<String, Any?>): Boolean =
    bridge == null && writes.keys.any { it in HUB_STEP_KEYS }

internal fun restoreBackup(
    context: Context,
    settings: Settings,
    writes: Map<String, Any?>,
    schedules: ScheduleStore = ScheduleStore.forContext(context),
    notifyRules: NotifyRuleStore = NotifyRuleStore.forContext(context),
): Boolean {
    val stores = listOf<PrefsListStore<*>>(schedules, notifyRules).associateBy { it.key }
    val androidWrites = writes.filterKeys { it !in SettingsBackup.HUB_KEYS }
    if (!settings.restore(androidWrites.filterKeys { it !in stores })) return false
    for ((key, value) in androidWrites) stores[key]?.replace(context, value as String?)
    return true
}

private class HubStep(
    val keys: Set<String>,
    val write:
        (SavedPromptStore, HubBridge?, Map<String, Any?>) -> ((
                HubImportedSettings,
            ) -> HubImportedSettings)?,
)

private val HUB_STEPS =
    listOf(
        HubStep(
            setOf("dark", "autoLoadRemoteImages", "wrapLines", "busySendMode"),
        ) { _, bridge, writes ->
            val patch = hubPrefsPatch(writes)
            if (!restoreHubPrefs(bridge, patch)) null
            else {
                { current ->
                    current.copy(
                        darkSet = current.darkSet || patch.darkSet,
                        dark = if (patch.darkSet) patch.dark else current.dark,
                        autoLoadRemoteImages =
                            patch.autoLoadRemoteImages ?: current.autoLoadRemoteImages,
                        wrapLines = patch.wrapLines ?: current.wrapLines,
                        busySendMode =
                            patch.busySendMode?.let(BusySendModes::normalize)
                                ?: current.busySendMode,
                    )
                }
            }
        },
        HubStep(setOf("pinnedSessions")) { _, bridge, writes ->
            val pins = (writes["pinnedSessions"] as? Set<*>).orEmpty().filterIsInstance<String>()
            if (bridge?.sessions?.importPins(pins) != true) null
            else {
                { current -> current.copy(pinnedSessions = pins.toSet()) }
            }
        },
        HubStep(setOf(SavedPrompts.KEY)) { prompts, _, writes ->
            if (!restoreHubPrompts(prompts, writes)) null else { current -> current }
        },
    )

internal val HUB_STEP_KEYS: Set<String> = HUB_STEPS.flatMapTo(HashSet()) { it.keys }

/**
 * 把导入要写的值中归属共用中枢的部分按 [HUB_STEPS] 逐步经中枢 RPC 同步保存，每写成一步就把对应强类型改动回调给 [onApplied]；
 * 负责的中枢桥没挂上或有一步没写成时停在那一步、返回 false。耗时，别在主线程调用。
 */
internal fun restoreHubBackup(
    prompts: SavedPromptStore,
    bridge: HubBridge?,
    writes: Map<String, Any?>,
    onApplied: ((HubImportedSettings) -> HubImportedSettings) -> Unit,
): Boolean {
    for (step in HUB_STEPS) {
        val part = writes.filterKeys { it in step.keys }
        if (part.isEmpty()) continue
        val apply = step.write(prompts, bridge, part) ?: return false
        onApplied(apply)
    }
    return true
}

private fun hubPrefsPatch(writes: Map<String, Any?>) =
    HubPrefsPatch(
        darkSet = "dark" in writes,
        dark = writes["dark"] as? Boolean,
        autoLoadRemoteImages = writes["autoLoadRemoteImages"] as? Boolean,
        wrapLines = writes["wrapLines"] as? Boolean,
        busySendMode = writes["busySendMode"] as? String,
    )

private fun restoreHubPrefs(bridge: HubBridge?, patch: HubPrefsPatch): Boolean {
    if (patch.isEmpty) return true
    return bridge?.config?.setPrefsSync(patch) == true
}

private fun restoreHubPrompts(prompts: SavedPromptStore, writes: Map<String, Any?>): Boolean {
    val list = SavedPrompts.decode(writes[SavedPrompts.KEY] as? String)
    return prompts.replace(list).isSuccess
}
