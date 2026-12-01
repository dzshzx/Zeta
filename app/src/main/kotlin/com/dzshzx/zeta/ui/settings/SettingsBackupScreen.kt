package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.PrefsListStore
import com.dzshzx.zeta.core.SavedPrompts
import com.dzshzx.zeta.core.SessionIdPattern
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SharedFolders
import com.dzshzx.zeta.core.hub.HubPrefsPatch
import com.dzshzx.zeta.core.notify.NotifyRuleStore
import com.dzshzx.zeta.core.schedule.ScheduleStore
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.app.writeText
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.NoticeDialog
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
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
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 读完备份文件、比对过当前设置后要给人看的结果。 */
private sealed interface ImportReview {
    data class Failed(val reason: String) : ImportReview

    data class Ready(val backup: BackupFile.Valid, val plan: ImportPlan) : ImportReview
}

/**
 * “备份与恢复”页的状态：正在读写文件、导入前的核对结果，以及打开系统“保存到”“打开”的两个入口。 页面列表里的两行和 dialogs
 * 里的对话框（[SettingsBackupDialogs]）共用这一份。
 */
@Stable
private class SettingsBackupState {
    var busy by mutableStateOf(false)
    var review by mutableStateOf<ImportReview?>(null)
    var export: () -> Unit = {}
    var import: () -> Unit = {}
}

@Composable
private fun rememberSettingsBackup(hub: ConversationHub): SettingsBackupState {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val state = remember { SettingsBackupState() }
    val exportLauncher =
        rememberLauncherForActivityResult(
            ActivityResultContracts.CreateDocument("application/json"),
        ) { uri ->
            if (uri == null) return@rememberLauncherForActivityResult
            scope.launch {
                state.busy = true
                val ok = withContext(Dispatchers.IO) { writeBackup(context, hub, uri) }
                state.busy = false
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
                state.busy = true
                state.review = withContext(Dispatchers.IO) { readBackup(context, hub, uri) }
                state.busy = false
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
internal fun SettingsBackupScreen(hub: ConversationHub, onBack: () -> Unit) {
    val state = rememberSettingsBackup(hub)
    MiuixPage(
        title = Strings.settingsBackupTitle(),
        onBack = onBack,
        dialogs = { SettingsBackupDialogs(hub, state) },
    ) {
        item(key = "backup") {
            // 备份里是外观、聊天、手机操作、数字助理的模型、置顶、共享文件夹、常用指令、定时任务和通知触发（[SettingsBackup.items]）；
            // 新对话的默认值是 Claude Code 的配置，不在里面；只属于这台手机的（Linux 环境的位置和用户、调试用的屏幕编号、各种缓存、
            // 闹钟登记）不导出，见 [SettingsBackup.machineKeys]；定时任务和通知触发只带规则本身，不带运行记录
            PreferenceGroup(footer = Strings.settingsBackupFooter()) {
                item {
                    BasicComponent(
                        title = Strings.settingsBackupExport(),
                        summary = Strings.settingsBackupExportSummary(),
                        enabled = !state.busy,
                        onClick = state.export,
                    )
                }
                item {
                    BasicComponent(
                        title = Strings.settingsBackupImport(),
                        summary =
                            if (state.busy) Strings.settingsBackupWorking()
                            else Strings.settingsBackupImportSummary(),
                        enabled = !state.busy,
                        onClick = state.import,
                    )
                }
            }
        }
    }
}

/** 导入前的核对：读不了、没有要改的、确认导入。放在页面的 dialogs 里。 */
@Composable
private fun SettingsBackupDialogs(hub: ConversationHub, state: SettingsBackupState) {
    val context = LocalContext.current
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
    NoticeDialog(
        show = shown is ImportReview.Ready && shown.plan.changes.isEmpty(),
        title = Strings.settingsBackupNothingToChange(),
        summary = null,
        onDismissRequest = { state.review = null },
    ) {
        ready?.let { PlanDetails(it.plan) }
    }
    ConfirmDialog(
        show = shown is ImportReview.Ready && shown.plan.changes.isNotEmpty(),
        title = Strings.settingsBackupImportConfirm(),
        summary = null,
        confirmText = Strings.settingsBackupImportButton(),
        onConfirm = {
            val confirmed = state.review as? ImportReview.Ready
            state.review = null
            if (confirmed != null) {
                scope.launch {
                    val writes = SettingsBackup.writes(confirmed.backup, confirmed.plan)
                    val result = applyBackup(context, hub, writes)
                    context.showToast(
                        importMessage(result, writes.size),
                        long = result != BackupWrite.Done,
                    )
                }
            }
        },
        onDismissRequest = { state.review = null },
    ) {
        ready?.let { PlanDetails(it.plan) }
    }
}

/** 确认框里的清单：会改的（原来 → 备份里的）、跳过的及原因、和当前一样的。 */
@Composable
private fun PlanDetails(plan: ImportPlan) {
    val colors = MiuixTheme.colorScheme
    val body = MiuixTheme.textStyles.body2
    val note = MiuixTheme.textStyles.footnote1
    Column(Modifier.fillMaxWidth().heightIn(max = 360.dp).verticalScroll(rememberScrollState())) {
        if (plan.changes.isNotEmpty()) {
            Text(
                Strings.settingsBackupWillOverwrite(plan.changes.size),
                style = body,
                color = colors.onBackground,
            )
            for (change in plan.changes) {
                Text(
                    Strings.settingsBackupChange(change.label, change.from, change.to),
                    style = body,
                    color = colors.onBackground,
                    modifier = Modifier.padding(top = 4.dp),
                )
            }
        }
        if (plan.skipped.isNotEmpty()) {
            Text(
                Strings.settingsBackupSkipping(plan.skipped.size),
                style = body,
                color = colors.onBackground,
                modifier = Modifier.padding(top = 12.dp),
            )
            for (item in plan.skipped) {
                Text(
                    Strings.settingsBackupSkipReason(item.label, item.reason),
                    style = note,
                    color = colors.onBackgroundVariant,
                    modifier = Modifier.padding(top = 4.dp),
                )
            }
        }
        if (plan.unchanged.isNotEmpty()) {
            Text(
                Strings.settingsBackupUnchanged(
                    plan.unchanged.size,
                    plan.unchanged.joinToString(Strings.commonListSeparator()),
                ),
                style = note,
                color = colors.onBackgroundVariant,
                modifier = Modifier.padding(top = 12.dp),
            )
        }
    }
}

/** 合并 Android 本机设置与共用中枢当前状态，生成供备份导出与导入比对使用的统一快照。耗时（含中枢 RPC），别在主线程调用。 */
internal fun backupSnapshot(hub: ConversationHub): Map<String, Any?> {
    val out = HashMap<String, Any?>(hub.settings.snapshot())
    for (key in SettingsBackup.HUB_KEYS) out.remove(key)

    val prefs = hub.configBridge?.readPrefs()
    val dark = if (prefs != null) prefs.dark else hub.darkTheme
    if (dark != null) out["dark"] = dark
    out["autoLoadRemoteImages"] = prefs?.autoLoadRemoteImages ?: hub.autoLoadRemoteImages
    out["autoUpdateCheck"] = prefs?.autoUpdateCheck ?: hub.autoUpdateCheck
    out["sessionSort"] = (prefs?.sessionSort ?: hub.sessionList.sort).key

    val localClaude =
        hub.configBridge?.readLocalClaude(Backends.LOCAL) ?: hub.claudeLocal(Backends.LOCAL)
    out["autoCompact"] = localClaude.autoCompact
    localClaude.compactPercent?.let { out["autoCompactPercent"] = it }
    out["autoTitle"] = localClaude.autoTitle
    if (hub.settings.env != null) {
        out["cwd"] = localClaude.cwd.takeIf { it.isNotEmpty() } ?: hub.defaultCwd(Backends.LOCAL)
    }

    val rawPins = hub.sessionList.bridge?.listPins() ?: hub.sessionList.pinnedKeys
    out["pinnedSessions"] = rawPins.filterTo(LinkedHashSet(), SessionIdPattern::matches)
    out[SavedPrompts.KEY] = SavedPrompts.encode(hub.prompts.load())
    return out
}

private fun writeBackup(context: Context, hub: ConversationHub, uri: Uri): Boolean {
    val exportedAt = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ssXXX", Locale.US).format(Date())
    return context.writeText(
        uri,
        SettingsBackup.export(backupSnapshot(hub), BuildConfig.VERSION_NAME, exportedAt),
    )
}

/** 读文件、校验、和当前设置比对。耗时（读文件，查工作目录与中枢状态），别在主线程调用。 */
private fun readBackup(context: Context, hub: ConversationHub, uri: Uri): ImportReview {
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
        cwdProblem(hub, cwd)?.let { extraSkips["cwd"] = it }
    }
    return ImportReview.Ready(
        backup,
        SettingsBackup.plan(backup, backupSnapshot(hub), extraSkips),
    )
}

/** 备份里的默认工作目录在这台手机的 Linux 环境里用不了的原因；能用返回 null。 */
internal fun cwdProblem(hub: ConversationHub, cwd: String): String? {
    if (hub.settings.env == null) return Strings.settingsBackupCwdNoEnv()
    if (hub.defaultCwd(Backends.LOCAL) == cwd) return null
    val kind =
        hub.composerBridge?.checkPaths(Backends.LOCAL, listOf(cwd))?.firstOrNull()
            ?: PathKind.Unknown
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

/** 写回中枢与 Android 本机设置，刷新内存状态并按需重建空白新对话。返回写入结果；在主线程上调用。 */
private suspend fun applyBackup(
    context: Context,
    hub: ConversationHub,
    writes: Map<String, Any?>,
): BackupWrite {
    val result = withContext(Dispatchers.IO) { writeBackup(context, hub, writes) }
    if (result == BackupWrite.Done || result == BackupWrite.LocalFailed) {
        hub.applyImportedHubState(writes)
    }
    if (result != BackupWrite.Done) return result
    hub.renewBlank()
    // 共享了内部存储的目录时，Linux 用户要在 media_rw 组里才能读写，和在共享文件夹页添加时一样补上
    val config = hub.settings.env
    if (
        "sharedFolders" in writes &&
            config != null &&
            hub.settings.sharedFolders.any { SharedFolders.isMediaStorage(it.source) }
    ) {
        withContext(Dispatchers.IO) { SharedFolders.ensureMediaGroup(config) }
    }
    return result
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
    hub: ConversationHub,
    writes: Map<String, Any?>,
): BackupWrite =
    when {
        missingHubBridge(hub, writes) -> BackupWrite.HubNotReady
        !restoreHubBackup(hub, writes) -> BackupWrite.HubFailed
        !restoreBackup(context, hub.settings, writes) -> BackupWrite.LocalFailed
        else -> BackupWrite.Done
    }

private val HUB_CONFIG_KEYS =
    setOf(
        "dark",
        "autoLoadRemoteImages",
        "autoUpdateCheck",
        "autoCompact",
        "autoCompactPercent",
        "autoTitle",
    )

/** [writes] 里有要写进中枢的项、而负责它的中枢桥还没挂上。 */
private fun missingHubBridge(hub: ConversationHub, writes: Map<String, Any?>): Boolean {
    val keys = writes.keys
    return (keys.any { it in HUB_CONFIG_KEYS } && hub.configBridge == null) ||
        (("sessionSort" in keys || "pinnedSessions" in keys) && hub.sessionList.bridge == null) ||
        (SavedPrompts.KEY in keys && hub.composerBridge == null) ||
        ("cwd" in keys && hub.deviceBridge == null)
}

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

/** 把导入要写的值中归属共用中枢的部分经中枢 RPC 同步落盘；负责的中枢桥没挂上或有一步没写成时返回 false。耗时，别在主线程调用。 */
internal fun restoreHubBackup(hub: ConversationHub, writes: Map<String, Any?>): Boolean =
    restoreHubPrefs(hub, writes) &&
        restoreHubClaude(hub, writes) &&
        restoreHubSessionAndCwd(hub, writes)

private fun restoreHubPrefs(hub: ConversationHub, writes: Map<String, Any?>): Boolean {
    val patch =
        HubPrefsPatch(
            darkSet = "dark" in writes,
            dark = writes["dark"] as? Boolean,
            autoLoadRemoteImages = writes["autoLoadRemoteImages"] as? Boolean,
            autoUpdateCheck = writes["autoUpdateCheck"] as? Boolean,
        )
    if (patch.isEmpty) return true
    val bridge = hub.configBridge ?: return false
    return bridge.setPrefsSync(patch)
}

private fun restoreHubClaude(hub: ConversationHub, writes: Map<String, Any?>): Boolean {
    val hasCompact = "autoCompact" in writes
    val hasPercent = "autoCompactPercent" in writes
    val hasTitle = "autoTitle" in writes
    if (!hasCompact && !hasPercent && !hasTitle) return true
    val bridge = hub.configBridge ?: return false
    val pct = writes["autoCompactPercent"] as? Int
    return bridge.setLocalClaudeSync(
        backend = Backends.LOCAL,
        autoCompact = writes["autoCompact"] as? Boolean,
        compactPercent = pct,
        clearCompactPercent = hasPercent && pct == null,
        autoTitle = writes["autoTitle"] as? Boolean,
    ) != null
}

private fun restoreHubSessionAndCwd(hub: ConversationHub, writes: Map<String, Any?>): Boolean {
    val sessionBridge = hub.sessionList.bridge
    (writes["sessionSort"] as? String)?.let { sortKey ->
        if (sessionBridge?.setSortSync(SessionSort.of(sortKey)) != true) return false
    }
    if ("pinnedSessions" in writes) {
        val pins = (writes["pinnedSessions"] as? Set<*>).orEmpty().filterIsInstance<String>()
        if (sessionBridge?.importPins(pins) != true) return false
    }
    if (SavedPrompts.KEY in writes) {
        val prompts = SavedPrompts.decode(writes[SavedPrompts.KEY] as? String)
        if (hub.prompts.replace(prompts).isFailure) return false
    }
    (writes["cwd"] as? String)?.let { cwd ->
        if (hub.deviceBridge?.setDeviceCwdSync(Backends.LOCAL, cwd) != true) return false
    }
    return true
}
