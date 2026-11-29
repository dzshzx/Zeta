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
import com.dzshzx.zeta.core.AndroidHubPlatform
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.EnvShell
import com.dzshzx.zeta.core.PathCheck
import com.dzshzx.zeta.core.PathKind
import com.dzshzx.zeta.core.PrefsListStore
import com.dzshzx.zeta.core.PromptStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SharedFolders
import com.dzshzx.zeta.core.hub.HubMigration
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
import java.io.File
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
                    val count = applyBackup(context, hub, confirmed)
                    context.showToast(
                        if (count != null) Strings.settingsBackupImported(count)
                        else Strings.settingsBackupImportFailed(),
                        long = count == null,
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

private fun writeBackup(context: Context, hub: ConversationHub, uri: Uri): Boolean {
    val exportedAt = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ssXXX", Locale.US).format(Date())
    return context.writeText(
        uri,
        SettingsBackup.export(hub.settings.snapshot(), BuildConfig.VERSION_NAME, exportedAt),
    )
}

/** 读文件、校验、和当前设置比对。耗时（读文件，查工作目录在不在），别在主线程调用。 */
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
        SettingsBackup.plan(backup, hub.settings.snapshot(), extraSkips),
    )
}

/** 备份里的默认工作目录在这台手机的 Linux 环境里用不了的原因；能用返回 null。 */
private fun cwdProblem(hub: ConversationHub, cwd: String): String? {
    val config = hub.settings.env ?: return Strings.settingsBackupCwdNoEnv()
    if (config.defaultCwd == cwd) return null
    return when (PathCheck.check(EnvShell(config), cwd, null)) {
        PathKind.Folder -> null
        PathKind.Missing -> Strings.settingsBackupCwdMissing()
        PathKind.File -> Strings.settingsBackupCwdIsFile()
        PathKind.Denied -> Strings.settingsBackupCwdDenied()
        else -> Strings.settingsBackupCwdUnknown()
    }
}

/** 写回存储（[Settings.restore] 写完各项就按新值重读，界面跟着变），空着的新对话换到导入的默认工作目录。返回写了几项；没写成返回 null。在主线程上调用。 */
private suspend fun applyBackup(
    context: Context,
    hub: ConversationHub,
    ready: ImportReview.Ready,
): Int? {
    val writes = SettingsBackup.writes(ready.backup, ready.plan)
    if (!withContext(Dispatchers.IO) { restoreBackup(context, hub.settings, writes) }) return null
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
    return writes.size
}

/**
 * 把导入要写的值（[SettingsBackup.writes]）写回存储，成功返回 true。可以在后台线程调用。 存成清单的几项（常用指令、定时任务、通知触发）经各自的 store
 * 写：内存里的那份跟着换，定时任务的闹钟跟着重排；其余一次写进 [settings]。
 */
internal fun restoreBackup(
    context: Context,
    settings: Settings,
    writes: Map<String, Any?>,
): Boolean {
    val stores =
        listOf<PrefsListStore<*>>(PromptStore, ScheduleStore, NotifyRuleStore).associateBy {
            it.key
        }
    if (!settings.restore(writes.filterKeys { it !in stores })) return false
    for ((key, value) in writes) stores[key]?.replace(context, value as String?)
    // 若尚未挂载平台运行期同步监听，且已迁移至共用中枢，则直接把归属中枢的恢复项落盘到 hubDir/zeta.json
    if (!settings.hasHubSettingsObserver()) {
        val hubDir = File(context.filesDir, AndroidHubPlatform.HUB_DIR_NAME)
        if (settings.hubMigratedSettings) {
            val hubKeys = writes.keys.intersect(HubMigration.HUB_OWNED_PREF_KEYS)
            if (hubKeys.isNotEmpty()) {
                HubMigration.syncSettingsToDisk(settings, hubDir, hubKeys)
            }
        }
        if (HubMigration.KEY_PINNED_SESSIONS in writes && settings.hubMigratedPins) {
            HubMigration.syncPinsToDisk(settings.pinnedSessions, hubDir)
        }
    }
    return true
}
