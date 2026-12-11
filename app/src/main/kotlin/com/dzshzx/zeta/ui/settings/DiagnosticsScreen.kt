package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.PermissionSnapshot
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.diag.DiagEntries
import com.dzshzx.zeta.core.diag.DiagEntry
import com.dzshzx.zeta.core.diag.DiagLevel
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagScripts
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.diag.DiagnosticsCore
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.diag.LinuxProbe
import com.dzshzx.zeta.core.diag.LogFile
import com.dzshzx.zeta.core.diag.LogKind
import com.dzshzx.zeta.core.diag.Redact
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.DropdownPreference
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.textBlock
import com.dzshzx.zeta.ui.components.statusTextColor
import java.time.LocalDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 诊断页里再往下的一层。 */
private sealed interface DiagPage {
    data object Log : DiagPage

    data class File(val backend: String, val file: LogFile) : DiagPage

    data class HubExitDetail(val exit: HubExit) : DiagPage
}

/**
 * 设置里的「诊断」：Zeta 自己的运行日志（能筛）、本机环境与权限状态、所选设备（本机或直连/经 Debian 远程设备） 经核心 `diag.*` 取回的进程错误输出与 CLI
 * 调试日志，以及打码后导出诊断包。
 */
@Composable
internal fun DiagnosticsScreen(
    onBack: () -> Unit,
) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val environment = LocalPlatform.current.environment
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    val backends = DiagnosticsCore.logBackends(deviceSettings)
    var selectedBackend by rememberSaveable {
        mutableStateOf(DiagnosticsCore.defaultLogBackend(deviceSettings))
    }
    if (selectedBackend !in backends) {
        selectedBackend = DiagnosticsCore.defaultLogBackend(deviceSettings)
    }

    val loadProbe = defaultProbeLoader(settings, environment)
    val loadFiles = defaultFilesLoader(deviceSettings, bridge)
    val loadTail = defaultTailLoader(bridge)

    var reloads by remember { mutableIntStateOf(0) }
    var probe by remember { mutableStateOf<LinuxProbe?>(null) }
    var probing by remember { mutableStateOf(true) }
    var filesState by remember { mutableStateOf<Result<List<LogFile>>?>(null) }
    var loadingFiles by remember { mutableStateOf(true) }

    LaunchedEffect(reloads, environment.setup) {
        probing = true
        probe = loadProbe()
        probing = false
    }
    LaunchedEffect(reloads, selectedBackend, environment.setup, bridge) {
        loadingFiles = true
        filesState = loadFiles(selectedBackend)
        loadingFiles = false
    }

    val revision by DiagLog.revision.collectAsState()
    val entries = remember(revision) { DiagLog.entries() }
    val hubRevision by HubExitLog.shared.revision.collectAsState()
    val hubExits = remember(hubRevision) { HubExitLog.shared.snapshot() }
    val snapshot = rememberPermissionSnapshot()
    var page by remember { mutableStateOf<DiagPage?>(null) }
    var exporting by remember { mutableStateOf(false) }

    val exportLauncher =
        rememberLauncherForActivityResult(
            ActivityResultContracts.CreateDocument("application/zip"),
        ) { uri ->
            if (uri == null) return@rememberLauncherForActivityResult
            exporting = true
            val knownProbe = probe
            val knownFiles = filesState?.getOrNull()
            val targetBackend = selectedBackend
            scope.launch {
                val result =
                    exportDiagnostics(
                        context.applicationContext,
                        settings,
                        deviceSettings,
                        environment,
                        bridge,
                        uri,
                        targetBackend,
                        knownProbe,
                        knownFiles,
                    )
                exporting = false
                reportExport(context, result)
            }
        }

    val loadedFiles = filesState?.getOrNull()
    // 分组只在列表变了时算一次，两组拿到的是同一个列表对象，别的状态变化时 LogFilesGroup 可以跳过重组
    val grouped = remember(loadedFiles) { loadedFiles?.partition { it.kind == LogKind.Debug } }
    val filesError = filesState?.exceptionOrNull()?.message
    MiuixPage(
        title = Strings.diagTitle(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Refresh,
                Strings.diagReload(),
                enabled = !probing && !loadingFiles,
            ) {
                reloads++
            }
        },
    ) {
        item(key = "log") { RunLogGroup(entries) { page = DiagPage.Log } }
        item(key = "hub") { HubExitsGroup(hubExits) { page = DiagPage.HubExitDetail(it) } }
        item(key = "environment") { EnvironmentGroup(probe, probing) }
        item(key = "permissions") { PermissionsGroup(snapshot) }
        item(key = "assistant") { AssistantDiagnosticsGroup(reloads) }
        if (backends.size > 1) {
            item(key = "log-device") {
                LogDeviceGroup(backends, selectedBackend) { selectedBackend = it }
            }
        }
        // 对话进程写到标准错误的内容（运行中 + 最近结束）；经核心 diag.files 读取，直连远程主机也能看
        item(key = "stderr") {
            LogFilesGroup(
                title = Strings.diagStderrTitle(),
                footer = Strings.diagStderrFooter(DiagScripts.FINISHED_LIMIT),
                files = grouped?.second,
                loading = loadingFiles,
                unavailable = filesError ?: Strings.diagStderrUnavailable(),
                empty = Strings.diagStderrEmpty() to Strings.diagStderrEmptyHint(),
            ) {
                page = DiagPage.File(selectedBackend, it)
            }
        }
        // 各工具的调试日志（核心 diag.files 给的，在哪由核心定）
        item(key = "debug") {
            LogFilesGroup(
                title = Strings.diagDebugTitle(),
                footer = Strings.diagDebugFooter(DiagScripts.DEBUG_LIMIT),
                files = grouped?.first,
                loading = loadingFiles,
                unavailable = filesError,
                empty = Strings.diagDebugEmpty() to null,
            ) {
                page = DiagPage.File(selectedBackend, it)
            }
        }
        item(key = "export") {
            ExportDiagGroup(exporting) {
                val stamp =
                    LocalDateTime.now().format(DateTimeFormatter.ofPattern("yyyyMMdd-HHmmss"))
                runCatching { exportLauncher.launch("zeta-diag-$stamp.zip") }
            }
        }
    }

    SlideInPage(page, onBack = { page = null }) { shown ->
        when (shown) {
            DiagPage.Log -> DiagLogPage(entries = entries, onBack = { page = null })
            is DiagPage.HubExitDetail -> HubExitPage(shown.exit, onBack = { page = null })
            is DiagPage.File ->
                LogTailPage(
                    shown.file,
                    load = { loadTail(shown.backend, it) },
                    onBack = { page = null },
                )
        }
    }
}

@Composable
private fun LogDeviceGroup(
    backends: List<String>,
    selected: String,
    onSelect: (String) -> Unit,
) {
    val deviceSettings = LocalDeviceSettings.current
    PreferenceGroup {
        item {
            DropdownPreference(
                title = Strings.diagLogDevice(),
                items = backends.map { deviceSettings.backendName(it) },
                selectedIndex = backends.indexOf(selected),
                unknownValue = deviceSettings.backendName(selected),
                onSelectedIndexChange = { index -> backends.getOrNull(index)?.let(onSelect) },
            )
        }
    }
}

@Composable
private fun ExportDiagGroup(exporting: Boolean, onExport: () -> Unit) {
    PreferenceGroup(footer = Strings.diagExportFooter()) {
        item {
            ActionRow(
                title = Strings.diagExport(),
                summary = if (exporting) Strings.diagExporting() else null,
                busy = exporting,
                enabled = !exporting,
                onClick = onExport,
            )
        }
    }
}

/** 诊断包导出完的提示：几个文件，或失败的原因。 */
private fun reportExport(context: Context, result: Result<Int>) {
    val message =
        result.fold(
            { Strings.diagExported(it) },
            { Strings.diagExportFailed(it.message ?: it.javaClass.simpleName) },
        )
    context.showToast(message, long = result.isFailure)
}

/** 运行日志是 Zeta 自己记下的关键事件：进 Linux 环境、helper 出错、手机工具失败、 无障碍服务被关或加回、定时任务触发。存在应用数据里，Zeta 被关掉后还在。 */
@Composable
private fun RunLogGroup(entries: List<DiagEntry>, onOpen: () -> Unit) {
    val errors = entries.count { it.level == DiagLevel.Error }
    val warnings = entries.count { it.level == DiagLevel.Warn }
    PreferenceGroup(
        title = Strings.diagRunLog(),
        footer = Strings.diagRunLogFooter(DiagLog.CAPACITY),
    ) {
        item {
            ArrowPreference(
                title = Strings.diagViewRunLog(),
                summary = runLogSummary(entries.size, warnings),
                endActions = {
                    if (errors > 0)
                        PreferenceValue(
                            Strings.diagErrorCount(errors),
                            color = MiuixTheme.colorScheme.error,
                        )
                },
                onClick = onOpen,
            )
        }
    }
}

private fun runLogSummary(count: Int, warnings: Int): String =
    when {
        count == 0 -> Strings.diagNoRecords()
        warnings > 0 -> Strings.diagRunLogCountWarnings(count, warnings)
        else -> Strings.diagRunLogCount(count)
    }

/** 环境信息：短的值放右边，长的（路径、系统版本）放标题下面。 */
@Composable
private fun EnvironmentGroup(probe: LinuxProbe?, probing: Boolean) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val environment = LocalPlatform.current.environment
    PreferenceGroup(title = Strings.diagEnvironment()) {
        Diagnostics.environment(context, settings, environment, probe, probing).forEach { entry ->
            item {
                if (entry.value.length <= 14) {
                    ValueRow(entry.label, entry.value)
                } else {
                    BasicComponent(title = entry.label, summary = entry.value)
                }
            }
        }
    }
}

/** 权限状态，和权限健康页是同一份检查。 */
@Composable
private fun PermissionsGroup(snapshot: PermissionSnapshot?) {
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val environment = LocalPlatform.current.environment
    PreferenceGroup(title = Strings.diagPermissions(), footer = Strings.diagPermissionsFooter()) {
        PermissionHealth.items(snapshot, settings, deviceSettings, environment).forEach { entry ->
            item(key = entry.id) {
                ValueRow(entry.title, entry.value, color = permissionStatusColor(entry.status))
            }
        }
    }
}

/**
 * 某台设备的一类日志文件，点一个看它的末尾。[files] 为 null 是设备不可用或核心调用失败（还在查时转圈，查完说明 [unavailable]）， 空的时候是
 * [empty]（标题和说明）。
 */
@Composable
private fun LogFilesGroup(
    title: String,
    footer: String,
    files: List<LogFile>?,
    loading: Boolean,
    unavailable: String?,
    empty: Pair<String, String?>,
    onOpen: (LogFile) -> Unit,
) {
    PreferenceGroup(title = title, footer = footer) {
        when {
            files == null && loading -> item { LoadingRow() }
            files == null -> item { EmptyRow(Strings.diagLogsUnavailable(), unavailable) }
            files.isEmpty() -> item { EmptyRow(empty.first, empty.second) }
            else ->
                files.forEach { file ->
                    item(key = file.path) { LogFileRow(file) { onOpen(file) } }
                }
        }
    }
}

@Composable
private fun LogFileRow(file: LogFile, onClick: () -> Unit) {
    val zone = ZoneId.systemDefault()
    val title =
        when (file.kind) {
            LogKind.Running -> file.title.ifBlank { Strings.diagRunningConversation() }
            else -> file.name
        }
    ArrowPreference(
        title = title,
        summary =
            listOf(
                    file.kind.label,
                    DiagScripts.size(file.size),
                    DiagEntries.shortTime(file.modified, zone),
                )
                .joinToString(" · "),
        onClick = onClick,
    )
}

/** 运行日志：新的在上面，可以按类别和轻重筛。 */
@Composable
private fun DiagLogPage(entries: List<DiagEntry>, onBack: () -> Unit) {
    var topicIndex by rememberSaveable { mutableIntStateOf(0) }
    var levelIndex by rememberSaveable { mutableIntStateOf(0) }
    var confirmClear by remember { mutableStateOf(false) }
    val topics = listOf<DiagTopic?>(null) + DiagTopic.entries
    val levels = listOf(DiagLevel.Info, DiagLevel.Warn, DiagLevel.Error)
    val topic = topics.getOrNull(topicIndex)
    val level = levels.getOrElse(levelIndex) { DiagLevel.Info }
    // 显示前也打码：消息里可能带着进程的错误输出
    val shown =
        remember(entries, topic, level) {
            entries
                .asReversed()
                .filter { DiagEntries.matches(it, topic, level) }
                .map { it.copy(message = Redact.text(it.message)) }
        }
    val zone = ZoneId.systemDefault()
    MiuixPage(
        title = Strings.diagRunLog(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Delete,
                Strings.diagClear(),
                enabled = entries.isNotEmpty(),
            ) {
                confirmClear = true
            }
        },
        dialogs = {
            ConfirmDialog(
                show = confirmClear,
                title = Strings.diagClearTitle(),
                summary = Strings.diagClearSummary(),
                confirmText = Strings.diagClear(),
                destructive = true,
                onConfirm = {
                    confirmClear = false
                    DiagLog.clear()
                },
                onDismissRequest = { confirmClear = false },
            )
        },
    ) {
        item(key = "filters") {
            PreferenceGroup {
                item {
                    DropdownPreference(
                        title = Strings.diagFilterTopic(),
                        items = topics.map { it?.label ?: Strings.diagFilterAll() },
                        selectedIndex = topicIndex,
                        onSelectedIndexChange = { topicIndex = it },
                    )
                }
                item {
                    DropdownPreference(
                        title = Strings.diagFilterLevel(),
                        items =
                            listOf(
                                Strings.diagFilterAll(),
                                Strings.diagFilterWarnings(),
                                Strings.diagFilterErrors(),
                            ),
                        selectedIndex = levelIndex,
                        onSelectedIndexChange = { levelIndex = it },
                    )
                }
            }
        }
        if (shown.isEmpty()) {
            item(key = "empty") {
                FooterHint(
                    summary =
                        if (entries.isEmpty()) Strings.diagNoRecords() else Strings.diagNoMatches(),
                )
            }
        }
        cardListGroup(key = "diag-entries") {
            items(shown, key = { index, entry -> "${entry.at}:$index" }) { _, entry ->
                EntryRow(entry, zone)
            }
        }
    }
}

@Composable
private fun EntryRow(entry: DiagEntry, zone: ZoneId) {
    val colors = MiuixTheme.colorScheme
    val levelColor =
        statusTextColor(
            when (entry.level) {
                DiagLevel.Error -> StatusTone.Error
                DiagLevel.Warn -> StatusTone.Warning
                DiagLevel.Info -> null
            },
            colors.onSurfaceVariantSummary,
        )
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = DiagEntries.shortTime(entry.at, zone) + " · " + entry.topic.label,
                style = MiuixTheme.textStyles.footnote1,
                color = colors.onSurfaceVariantSummary,
                modifier = Modifier.weight(1f),
            )
            Text(
                text = entry.level.label,
                style = MiuixTheme.textStyles.footnote1,
                color = levelColor,
            )
        }
        SelectionContainer {
            Text(
                text = entry.message,
                style = MiuixTheme.textStyles.body2.copy(fontSize = 14.sp, lineHeight = 20.sp),
                color = colors.onBackground,
                modifier = Modifier.padding(top = 4.dp),
            )
        }
    }
}

/** 一个日志文件的最后 64 KB。显示前也打码。 */
@Composable
private fun LogTailPage(file: LogFile, load: suspend (LogFile) -> String?, onBack: () -> Unit) {
    var text by remember(file) { mutableStateOf<String?>(null) }
    var failed by remember(file) { mutableStateOf(false) }
    var reload by remember(file) { mutableIntStateOf(0) }
    LaunchedEffect(file, reload) {
        val loaded = load(file)?.let { withContext(Dispatchers.Default) { Redact.text(it) } }
        text = loaded
        failed = loaded == null
    }
    val zone = ZoneId.systemDefault()
    val wrapLines = LocalWrapLines.current
    val setWrapLines = LocalSetWrapLines.current
    val horizontalScroll = rememberScrollState()
    MiuixPage(
        title = if (file.kind == LogKind.Running) file.title.ifBlank { file.name } else file.name,
        onBack = onBack,
        actions = {
            IconActionButton(
                icon = ZetaIcons.WrapText,
                contentDescription =
                    if (wrapLines) Strings.markdownUnwrapLines() else Strings.markdownWrapLines(),
                holdDownState = wrapLines,
            ) {
                setWrapLines(!wrapLines)
            }
        },
    ) {
        item(key = "info") {
            Column(
                Modifier.fillMaxWidth()
                    // 左右和页面底板上的说明（FooterHint）、下面卡片里的字对齐
                    .padding(horizontal = 28.dp)
                    .padding(top = 4.dp, bottom = 10.dp),
            ) {
                Text(
                    text = file.path,
                    style = MiuixTheme.textStyles.footnote1.copy(fontFamily = MonoFont),
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                )
                Text(
                    text =
                        listOf(
                                file.kind.label,
                                DiagScripts.size(file.size),
                                DiagEntries.shortTime(file.modified, zone),
                            )
                            .joinToString(" · ") +
                            if (file.size > DiagScripts.TAIL_BYTES)
                                " · " + Strings.diagTailOnly(DiagScripts.TAIL_BYTES / 1024)
                            else "",
                    style = MiuixTheme.textStyles.footnote1,
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                )
            }
        }
        val loaded = text
        when {
            failed ->
                item(key = "error") {
                    PreferenceGroup {
                        item {
                            ErrorRow(
                                Strings.diagFileUnreadable(),
                                onRetry = {
                                    failed = false
                                    text = null
                                    reload += 1
                                },
                            )
                        }
                    }
                }
            loaded == null -> item(key = "loading") { PreferenceGroup { item { LoadingRow() } } }
            loaded.isBlank() ->
                item(key = "blank") { FooterHint(summary = Strings.diagFileEmpty()) }
            else ->
                textBlock(
                    "log",
                    loaded,
                    mono = true,
                    chunked = true,
                    horizontalScroll = horizontalScroll,
                )
        }
    }
}

private fun defaultProbeLoader(
    settings: Settings,
    environment: EnvController,
): suspend () -> LinuxProbe? = {
    withContext(Dispatchers.IO) { DiagnosticsCore.probe(settings, environment) }
}

private fun defaultFilesLoader(
    deviceSettings: DeviceSettingsStore,
    bridge: HubBridge?,
): suspend (String) -> Result<List<LogFile>> = { backend ->
    withContext(Dispatchers.IO) { DiagnosticsCore.files(deviceSettings, bridge, backend) }
}

private fun defaultTailLoader(
    bridge: HubBridge?,
): suspend (String, LogFile) -> String? = { backend, file ->
    withContext(Dispatchers.IO) { DiagnosticsCore.tail(bridge, backend, file) }
}

private suspend fun exportDiagnostics(
    appContext: Context,
    settings: Settings,
    deviceSettings: DeviceSettingsStore,
    environment: EnvController,
    bridge: HubBridge?,
    uri: Uri,
    backend: String,
    knownProbe: LinuxProbe?,
    knownFiles: List<LogFile>?,
): Result<Int> =
    withContext(Dispatchers.IO) {
        try {
            Result.success(
                Diagnostics.export(
                    appContext,
                    settings,
                    deviceSettings,
                    environment,
                    bridge,
                    uri,
                    backend = backend,
                    knownProbe = knownProbe,
                    knownFiles = knownFiles,
                ),
            )
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            Result.failure(e)
        }
    }
