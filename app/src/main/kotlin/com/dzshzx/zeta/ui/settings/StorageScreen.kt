package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.text.format.DateFormat
import android.webkit.WebView
import androidx.compose.foundation.lazy.LazyListScope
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
import com.dzshzx.zeta.core.CleanOutcome
import com.dzshzx.zeta.core.ImageStore
import com.dzshzx.zeta.core.ProjectUsage
import com.dzshzx.zeta.core.SessionSummary
import com.dzshzx.zeta.core.SessionUsage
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
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalSessionList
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
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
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
    val phone: Pair<Long, Long> = 0L to 0L,
    val cleaning: StorageKind? = null,
    val confirming: StorageKind? = null,
) {
    fun usageOf(kind: StorageKind): StorageUsage? =
        when (kind) {
            StorageKind.AppCache -> appCache
            StorageKind.ImageMemory ->
                StorageUsage(imageMemory, imageMemory, if (imageMemory > 0) 1 else 0)
            else -> report?.remote?.get(kind.key)
        }
}

@Composable
internal fun StorageScreen(
    onBack: () -> Unit,
    onRevealSession: (String) -> Unit,
) {
    val context = LocalContext.current
    val deviceSettings = LocalDeviceSettings.current
    val conversations = LocalConversations.current
    val sessionList = LocalSessionList.current
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    val backend = deviceSettings.backend
    val ready = deviceSettings.usable(backend)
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

    LaunchedEffect(reloads, backend, ready, bridge) {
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
            val result = withContext(Dispatchers.IO) { Storage.scan(bridge, backend, keep) }
            view = view.copy(report = result ?: view.report, scanFailed = result == null)
        }
        view = view.copy(scanning = false)
    }

    fun clean(kind: StorageKind) {
        view = view.copy(cleaning = kind)
        val keep = Storage.keepIds(conversations, sessionList)
        val quiet = conversations.liveConversations.none { it.active }
        scope.launch {
            val outcome = cleanStorage(context, bridge, backend, kind, keep, quiet)
            view = view.copy(cleaning = null)
            reportClean(context, kind, outcome)?.let { notice = it }
            if (kind.onRemoteHost) reloads++ else view = withAndroidRescanned(view, context)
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
            backend = backend,
            project = item,
            onBack = { project = null },
            onRevealSession = onRevealSession,
        )
    }
}

private suspend fun cleanStorage(
    context: Context,
    bridge: HubBridge?,
    backend: String,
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
        else -> withContext(Dispatchers.IO) { Storage.clean(bridge, backend, kind, keep) }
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
        projectsGroup(view, onOpenProject, onRefresh)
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
    val unavailable = kind.onRemoteHost && !view.ready
    val value = usage?.takeUnless { it.failed }?.let { Storage.size(it.bytes) }
    val enabled = !unavailable && view.cleaning == null
    val usable = enabled && usage != null
    BasicComponent(
        title = kind.title,
        summary =
            if (unavailable) Strings.settingsStorageNeedsHost() else Storage.summary(kind, usage),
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
    }
}

private fun phoneSpaceText(phone: Pair<Long, Long>): String =
    if (phone.second > 0) Storage.size(phone.first) + " / " + Storage.size(phone.second) else "—"

private fun LazyListScope.projectsGroup(
    view: StorageView,
    onOpenProject: (ProjectUsage) -> Unit,
    onRefresh: () -> Unit,
) {
    val report = view.report
    cardListGroup(
        key = "projects",
        title =
            Strings.settingsStorageSessions() +
                (report?.let { " · " + Storage.size(it.projectBytes) } ?: ""),
        footer = Strings.settingsStorageSessionsFooter(),
    ) {
        when {
            !view.ready ->
                item(key = "needs-host") {
                    EmptyRow(Strings.settingsStorageNeedsHost())
                }
            report == null && view.scanFailed ->
                item(key = "failed") {
                    ErrorRow(Strings.settingsStorageCountFailed(), onRetry = onRefresh)
                }
            report == null -> item(key = "loading") { LoadingRow() }
            report.projects.isEmpty() ->
                item(key = "empty") {
                    EmptyRow(Strings.settingsStorageNoSessions())
                }
            else ->
                items(
                    report.projects,
                    key = { _, entry -> entry.dir },
                    contentType = { _, _ -> "storage_project" },
                ) { _, entry ->
                    ArrowPreference(
                        title = entry.label,
                        summary =
                            if (entry.group == StorageGroup.Agy)
                                Strings.settingsStorageAgySessionsSummary(entry.sessions)
                            else Strings.settingsStorageSessionCount(entry.sessions),
                        endActions = { PreferenceValue(Storage.size(entry.bytes)) },
                        onClick = { onOpenProject(entry) },
                    )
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
    backend: String,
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
    LaunchedEffect(backend, project.dir, reloads, bridge) {
        val keep = Storage.keepIds(conversations, sessionList)
        val result =
            withContext(Dispatchers.IO) { Storage.sessions(bridge, backend, project.dir, keep) }
        if (result == null) {
            failed = true
            return@LaunchedEffect
        }
        sessions = result.first
        rest = result.second
        val missing = result.first.map { it.id }.filter { it !in summaries }.take(100)
        if (missing.isNotEmpty()) {
            val found = withContext(Dispatchers.IO) { sessionList.find(missing, backend) }.orEmpty()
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
    val agy = project.group == StorageGroup.Agy
    val label = project.label
    val headerPath = project.subtitlePath
    MiuixPage(
        title = label.trimEnd('/').substringAfterLast('/').ifBlank { label },
        onBack = onBack,
    ) {
        cardListGroup(
            key = "sessions",
            title =
                "$headerPath · ${Strings.settingsStorageSessionCount(project.sessions)} · ${Storage.size(project.bytes)}",
            footer =
                if (agy) Strings.settingsStorageAgyProjectFooter()
                else Strings.settingsStorageProjectFooter(),
        ) {
            when {
                failed ->
                    item(key = "failed") {
                        ErrorRow(Strings.settingsStorageCountFailed(), onRetry = onRetry)
                    }
                sessions == null ->
                    item(key = "loading") {
                        LoadingRow()
                    }
                sessions.isEmpty() ->
                    item(key = "empty") {
                        EmptyRow(Strings.settingsStorageProjectEmpty())
                    }
                else ->
                    items(
                        sessions,
                        key = { _, usage -> usage.id },
                        contentType = { _, _ -> "storage_session" },
                    ) { _, usage ->
                        val summary = summaries[usage.id]
                        SessionUsageRow(usage, summary, dateFormat) { onOpen(usage) }
                    }
            }
        }
        if (rest > 0) {
            item(key = "rest") {
                PreferenceGroup(
                    footer =
                        if (agy) Strings.settingsStorageRestIndexFooter()
                        else Strings.settingsStorageRestFooter(),
                ) {
                    item {
                        ValueRow(
                            if (agy) Strings.settingsStorageRestIndex()
                            else Strings.settingsStorageOther(),
                            Storage.size(rest),
                        )
                    }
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
