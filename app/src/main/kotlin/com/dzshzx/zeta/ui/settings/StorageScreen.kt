package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.text.format.DateFormat
import android.webkit.WebView
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.AndroidCache
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.CleanOutcome
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.ProjectUsage
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.SessionUsage
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.Storage
import com.dzshzx.zeta.core.StorageGroup
import com.dzshzx.zeta.core.StorageKind
import com.dzshzx.zeta.core.StorageReport
import com.dzshzx.zeta.core.StorageUsage
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSessionList
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroupScope
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.RowArrow
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.setup.ConfigNotice
import com.dzshzx.zeta.ui.setup.ConfigNoticeDialog
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.BasicComponentDefaults
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun StorageEntry(onClick: () -> Unit) {
    val free = remember { Storage.phoneSpace().first }
    ArrowPreference(
        title = Strings.settingsStorageTitle(),
        startAction = { SettingsIcon(ZetaIcons.Storage) },
        endActions = {
            if (free > 0) PreferenceValue(Strings.settingsStorageFree(Storage.size(free)))
        },
        onClick = onClick,
    )
}

private data class StorageView(
    val ready: Boolean,
    val report: StorageReport? = null,
    val scanFailed: Boolean = false,
    val scanning: Boolean = false,
    val appCache: StorageUsage? = null,
    val imageMemory: Long = 0,
    val rootfs: Long? = null,
    val rootfsDone: Boolean = false,
    val phone: Pair<Long, Long> = 0L to 0L,
    val cleaning: StorageKind? = null,
    val confirming: StorageKind? = null,
) {
    fun usageOf(kind: StorageKind): StorageUsage? =
        when (kind) {
            StorageKind.AppCache -> appCache
            StorageKind.ImageMemory ->
                StorageUsage(imageMemory, imageMemory, if (imageMemory > 0) 1 else 0)
            else -> report?.linux?.get(kind.key)
        }
}

@Composable
internal fun StorageScreen(
    onBack: () -> Unit,
    onRevealSession: (String) -> Unit,
) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val environment = LocalPlatform.current.environment
    val conversations = LocalConversations.current
    val sessionList = LocalSessionList.current
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    val ready = environment.setup == SetupState.Ready && settings.env != null
    var view by remember {
        mutableStateOf(
            StorageView(
                ready = ready,
                imageMemory = ImageStore.memoryBytes(),
                phone = Storage.phoneSpace(),
            ),
        )
    }
    var notice by remember { mutableStateOf<ConfigNotice?>(null) }
    var project by remember { mutableStateOf<ProjectUsage?>(null) }
    var reloads by remember { mutableStateOf(0) }

    LaunchedEffect(reloads, bridge) {
        view =
            view.copy(
                ready = ready,
                scanning = true,
                scanFailed = false,
                phone = Storage.phoneSpace(),
                imageMemory = ImageStore.memoryBytes(),
            )
        val keep = Storage.keepIds(conversations, sessionList)
        view = view.copy(appCache = scanAppCache(context))
        if (ready) {
            val result = withContext(Dispatchers.IO) { Storage.scan(bridge, keep) }
            view = view.copy(report = result ?: view.report, scanFailed = result == null)
        }
        view = view.copy(scanning = false)
    }
    LaunchedEffect(ready) {
        view = view.copy(rootfs = rootfsSize(settings, ready), rootfsDone = true)
    }

    fun clean(kind: StorageKind) {
        view = view.copy(cleaning = kind)
        val keep = Storage.keepIds(conversations, sessionList)
        val quiet = environment.canSwitchEnvironment
        scope.launch {
            val outcome = cleanStorage(context, settings, environment, bridge, kind, keep, quiet)
            view = view.copy(cleaning = null)
            reportClean(context, kind, outcome)?.let { notice = it }
            if (kind.inLinux) reloads++ else view = withAndroidRescanned(view, context)
        }
    }

    StoragePage(
        view = view,
        onBack = onBack,
        onRefresh = { if (!view.scanning && view.cleaning == null) reloads++ },
        onAsk = { kind ->
            if (readyToClean(context, kind, view.usageOf(kind))) view = view.copy(confirming = kind)
        },
        onConfirm = { kind ->
            view = view.copy(confirming = null)
            clean(kind)
        },
        onDismiss = { view = view.copy(confirming = null) },
        onOpenProject = { project = it },
        dialogs = { ConfigNoticeDialog(notice) { notice = null } },
    )

    SlideInPage(project, onBack = { project = null }) { item ->
        ProjectSessionsScreen(
            project = item,
            onBack = { project = null },
            onRevealSession = onRevealSession,
        )
    }
}

private suspend fun rootfsSize(settings: Settings, ready: Boolean): Long? {
    val config = settings.env
    if (!ready || config == null) return null
    return withContext(Dispatchers.IO) { Storage.rootfsBytes(config) }
}

private suspend fun cleanStorage(
    context: Context,
    settings: Settings,
    environment: EnvController,
    bridge: HubBridge?,
    kind: StorageKind,
    keep: List<String>,
    quiet: Boolean,
): CleanOutcome =
    when (kind) {
        StorageKind.AppCache -> {
            val freed = withContext(Dispatchers.IO) { AndroidCache.clean(context.cacheDir) }
            CleanOutcome(freed + if (quiet) clearWebViewCache(context) else 0L, 1)
        }
        StorageKind.ImageMemory -> {
            val bytes = ImageStore.memoryBytes()
            ImageStore.clearMemory()
            CleanOutcome(bytes, 1)
        }
        StorageKind.Apt -> withContext(Dispatchers.IO) { Storage.cleanApt(settings, environment) }
        else -> withContext(Dispatchers.IO) { Storage.clean(bridge, kind, keep) }
    }

private fun reportClean(context: Context, kind: StorageKind, outcome: CleanOutcome): ConfigNotice? {
    val text = Storage.outcomeText(kind, outcome)
    if (outcome.error != null) return ConfigNotice(Strings.settingsStorageCleanFailed(), text)
    context.showToast(text)
    return null
}

private suspend fun withAndroidRescanned(view: StorageView, context: Context): StorageView =
    view.copy(
        appCache = scanAppCache(context),
        imageMemory = ImageStore.memoryBytes(),
        phone = Storage.phoneSpace(),
    )

private fun readyToClean(context: Context, kind: StorageKind, usage: StorageUsage?): Boolean =
    when {
        usage == null -> false
        usage.busy != null -> {
            context.showToast(Storage.summary(kind, usage))
            false
        }
        usage.freeable <= 0 -> {
            context.showToast(Strings.settingsStorageNothingToClean(kind.title))
            false
        }
        else -> true
    }

private suspend fun scanAppCache(context: Context): StorageUsage =
    withContext(Dispatchers.IO) {
        val (total, freeable) = AndroidCache.scan(context.cacheDir)
        val web = AndroidCache.measure(File(context.cacheDir, AndroidCache.WEBVIEW).toPath()).bytes
        StorageUsage(total, freeable + web, if (freeable + web > 0) 1 else 0)
    }

@Composable
private fun StoragePage(
    view: StorageView,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onAsk: (StorageKind) -> Unit,
    onConfirm: (StorageKind) -> Unit,
    onDismiss: () -> Unit,
    onOpenProject: (ProjectUsage) -> Unit,
    dialogs: @Composable () -> Unit = {},
) {
    val report = view.report
    MiuixPage(
        title = Strings.settingsStorageTitle(),
        onBack = onBack,
        actions = {
            IconActionButton(
                MiuixSymbolIcons.Refresh,
                Strings.settingsStorageRescan(),
                enabled = !view.scanning && view.cleaning == null,
                onClick = onRefresh,
            )
        },
        dialogs = {
            CleanConfirmDialog(view, onConfirm, onDismiss)
            dialogs()
        },
    ) {
        item(key = "space") { SpaceGroup(view) }
        item(key = "zeta") {
            PreferenceGroup(title = StorageGroup.Zeta.title) {
                kindItems(StorageGroup.Zeta, view, onAsk)
            }
        }
        item(key = "projects") { ProjectsGroup(view, onOpenProject, onRefresh) }
        item(key = "claude") {
            PreferenceGroup(
                title = StorageGroup.Claude.title,
                footer = Strings.settingsStorageClaudeFooter(),
            ) {
                kindItems(StorageGroup.Claude, view, onAsk)
                item(key = "cleanup") {
                    val value =
                        report
                            ?.takeIf { view.ready }
                            ?.let { Storage.cleanupText(it.cleanupPeriodDays) }
                    BasicComponent(
                        title = Strings.settingsStorageCleanupPeriod(),
                        endActions = {
                            if (value != null) PreferenceValue(value)
                        },
                    )
                }
            }
        }
        item(key = "agy") {
            PreferenceGroup(title = StorageGroup.Agy.title) {
                kindItems(StorageGroup.Agy, view, onAsk)
            }
        }
        if (StorageGroup.Codex.kinds().isNotEmpty()) {
            item(key = "codex") {
                PreferenceGroup(title = StorageGroup.Codex.title) {
                    kindItems(StorageGroup.Codex, view, onAsk)
                }
            }
        }
        item(key = "debian") {
            PreferenceGroup(title = StorageGroup.Debian.title) {
                kindItems(StorageGroup.Debian, view, onAsk)
            }
        }
    }
}

private fun PreferenceGroupScope.kindItems(
    group: StorageGroup,
    view: StorageView,
    onAsk: (StorageKind) -> Unit,
) {
    group.kinds().forEach { kind -> item(key = kind) { KindRow(kind, view, onAsk) } }
}

@Composable
private fun KindRow(kind: StorageKind, view: StorageView, onAsk: (StorageKind) -> Unit) {
    val usage = view.usageOf(kind)
    val unavailable = kind.inLinux && !view.ready
    val value = usage?.takeUnless { it.failed }?.let { Storage.size(it.bytes) }
    val enabled = !unavailable && view.cleaning == null
    val usable = enabled && usage != null
    BasicComponent(
        title = kind.title,
        summary =
            if (unavailable) Strings.settingsStorageNeedsLinux() else Storage.summary(kind, usage),
        endActions = {
            if (view.cleaning == kind) LoadingSpinner()
            if (value != null) PreferenceValue(value, enabled = usable)
        },
        enabled = enabled,
        onClick = if (usage != null) ({ onAsk(kind) }) else null,
    )
}

@Composable
private fun CleanConfirmDialog(
    view: StorageView,
    onConfirm: (StorageKind) -> Unit,
    onDismiss: () -> Unit,
) {
    val shown = rememberRetained(view.confirming)
    ConfirmDialog(
        show = view.confirming != null,
        title = shown?.let { Strings.settingsStorageCleanConfirm(it.title) },
        summary =
            shown?.let { kind -> view.usageOf(kind)?.let { Storage.confirmMessage(kind, it) } },
        confirmText = Strings.settingsStorageClean(),
        destructive = true,
        onConfirm = { view.confirming?.let(onConfirm) },
        onDismissRequest = onDismiss,
    )
}

@Composable
private fun SpaceGroup(view: StorageView) {
    PreferenceGroup {
        item(key = "phone") {
            ValueRow(Strings.settingsStoragePhoneFree(), phoneSpaceText(view.phone))
        }
        item(key = "rootfs") { ValueRow(Strings.settingsStorageDebian(), rootfsText(view)) }
    }
}

private fun phoneSpaceText(phone: Pair<Long, Long>): String =
    if (phone.second > 0) Storage.size(phone.first) + " / " + Storage.size(phone.second) else "—"

private fun rootfsText(view: StorageView): String =
    when {
        view.rootfs != null -> Storage.size(view.rootfs)
        !view.ready || view.rootfsDone -> "—"
        else -> Strings.commonReading()
    }

@Composable
private fun ProjectsGroup(
    view: StorageView,
    onOpenProject: (ProjectUsage) -> Unit,
    onRefresh: () -> Unit,
) {
    val report = view.report
    PreferenceGroup(
        title =
            Strings.settingsStorageSessions() +
                (report?.let { " · " + Storage.size(it.projectBytes) } ?: ""),
        footer = Strings.settingsStorageSessionsFooter(),
    ) {
        when {
            !view.ready ->
                item {
                    EmptyRow(Strings.settingsStorageNeedsLinux())
                }
            report == null && view.scanFailed ->
                item { ErrorRow(Strings.settingsStorageCountFailed(), onRetry = onRefresh) }
            report == null -> item { LoadingRow() }
            report.projects.isEmpty() ->
                item {
                    EmptyRow(Strings.settingsStorageNoSessions())
                }
            else ->
                report.projects.forEach { entry ->
                    item(key = entry.dir) {
                        ArrowPreference(
                            title = entry.label,
                            summary = Strings.settingsStorageSessionCount(entry.sessions),
                            endActions = { PreferenceValue(Storage.size(entry.bytes)) },
                            onClick = { onOpenProject(entry) },
                        )
                    }
                }
        }
    }
}

private fun StorageGroup.kinds(): List<StorageKind> =
    StorageKind.entries.filter { it.group == this }

/** 借一个 WebView 清掉网页缓存（全应用共用一份），返回腾出的字节数。在主线程上调用。 */
private suspend fun clearWebViewCache(context: Context): Long {
    val directory = File(context.cacheDir, AndroidCache.WEBVIEW).toPath()
    val before = withContext(Dispatchers.IO) { AndroidCache.measure(directory).bytes }
    if (before == 0L) return 0L
    runCatching { WebView(context.applicationContext).apply { clearCache(true) }.destroy() }
    delay(800)
    val after = withContext(Dispatchers.IO) { AndroidCache.measure(directory).bytes }
    return (before - after).coerceAtLeast(0L)
}

@Composable
private fun ProjectSessionsScreen(
    project: ProjectUsage,
    onBack: () -> Unit,
    onRevealSession: (String) -> Unit,
) {
    val context = LocalContext.current
    val conversations = LocalConversations.current
    val sessionList = LocalSessionList.current
    val bridge = LocalHubBridge.current
    var sessions by remember(project.dir) { mutableStateOf<List<SessionUsage>?>(null) }
    var rest by remember(project.dir) { mutableStateOf(0L) }
    var failed by remember(project.dir) { mutableStateOf(false) }
    var reloads by remember(project.dir) { mutableIntStateOf(0) }
    var summaries by
        remember(project.dir) { mutableStateOf(sessionList.sessions.associateBy { it.id }) }
    LaunchedEffect(project.dir, reloads, bridge) {
        val keep = Storage.keepIds(conversations, sessionList)
        val result = withContext(Dispatchers.IO) { Storage.sessions(bridge, project.dir, keep) }
        if (result == null) {
            failed = true
            return@LaunchedEffect
        }
        sessions = result.first
        rest = result.second
        val missing = result.first.map { it.id }.filter { it !in summaries }.take(100)
        if (missing.isNotEmpty()) {
            val found =
                withContext(Dispatchers.IO) { sessionList.find(missing, Backends.LOCAL) }.orEmpty()
            summaries = summaries + found.associateBy { it.id }
        }
    }
    ProjectSessionsPage(
        project = project,
        sessions = sessions,
        rest = rest,
        failed = failed,
        summaries = summaries,
        onBack = onBack,
        onRetry = {
            failed = false
            sessions = null
            reloads += 1
        },
    ) { usage ->
        if (summaries[usage.id] == null) {
            context.showToast(Strings.settingsStorageNotInSidebar())
        } else {
            onRevealSession(usage.id)
        }
    }
}

@Composable
internal fun ProjectSessionsPage(
    project: ProjectUsage,
    sessions: List<SessionUsage>?,
    rest: Long,
    failed: Boolean,
    summaries: Map<String, SessionSummary>,
    onBack: () -> Unit,
    onRetry: () -> Unit = {},
    onOpen: (SessionUsage) -> Unit,
) {
    val dateFormat = remember { sessionDateFormat() }
    val path = project.label
    MiuixPage(title = path.trimEnd('/').substringAfterLast('/').ifBlank { path }, onBack = onBack) {
        item(key = "sessions") {
            PreferenceGroup(
                title =
                    "$path · ${Strings.settingsStorageSessionCount(project.sessions)} · ${Storage.size(project.bytes)}",
                footer = Strings.settingsStorageProjectFooter(),
            ) {
                when {
                    failed ->
                        item {
                            ErrorRow(Strings.settingsStorageCountFailed(), onRetry = onRetry)
                        }
                    sessions == null ->
                        item {
                            LoadingRow()
                        }
                    sessions.isEmpty() ->
                        item {
                            EmptyRow(Strings.settingsStorageProjectEmpty())
                        }
                    else ->
                        sessions.forEach { usage ->
                            val summary = summaries[usage.id]
                            item(key = usage.id) {
                                SessionUsageRow(usage, summary, dateFormat) { onOpen(usage) }
                            }
                        }
                }
            }
        }
        if (rest > 0) {
            item(key = "rest") {
                PreferenceGroup(footer = Strings.settingsStorageRestFooter()) {
                    item { ValueRow(Strings.settingsStorageOther(), Storage.size(rest)) }
                }
            }
        }
    }
}

@Composable
private fun SessionUsageRow(
    usage: SessionUsage,
    summary: SessionSummary?,
    dateFormat: SimpleDateFormat,
    onClick: () -> Unit,
) {
    val named = summary?.let { it.title.ifBlank { it.shownPreview.take(40) } }?.ifBlank { null }
    val title = named ?: Strings.settingsStorageNoContent()
    val titleColor =
        if (named != null) BasicComponentDefaults.titleColor()
        else
            BasicComponentDefaults.titleColor(
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
    val detail = sessionUsageDetail(usage, summary, dateFormat)
    BasicComponent(
        title = title,
        titleColor = titleColor,
        summary = detail,
        endActions = {
            PreferenceValue(Storage.size(usage.bytes))
            if (summary != null) RowArrow()
        },
        onClick = onClick,
    )
}

private fun sessionUsageDetail(
    usage: SessionUsage,
    summary: SessionSummary?,
    dateFormat: SimpleDateFormat,
): String =
    listOfNotNull(
            dateFormat.format(Date(usage.updated)),
            if (usage.live || summary?.external == true) Strings.settingsStorageLive() else null,
            if (summary?.archived == true) Strings.settingsStorageArchived() else null,
            if (summary == null) usage.id.take(8) else null,
        )
        .joinToString(" · ")

private fun sessionDateFormat(): SimpleDateFormat {
    val locale = Locale.forLanguageTag(UiLanguage.current)
    return SimpleDateFormat(DateFormat.getBestDateTimePattern(locale, "MMMdHHmm"), locale)
}
