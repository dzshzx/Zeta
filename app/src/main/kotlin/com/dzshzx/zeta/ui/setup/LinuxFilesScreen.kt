package com.dzshzx.zeta.ui.setup

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.text.format.Formatter
import android.webkit.MimeTypeMap
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContract
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.FileImage
import com.dzshzx.zeta.core.LinuxEntry
import com.dzshzx.zeta.core.LinuxFiles
import com.dzshzx.zeta.core.LinuxListing
import com.dzshzx.zeta.core.LinuxPreview
import com.dzshzx.zeta.core.LinuxTransfers
import com.dzshzx.zeta.core.PlatformCoordinator
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.TransferState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.chat.ChatImage
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSetWrapLines
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.EmptyRow
import com.dzshzx.zeta.ui.components.miuix.ErrorRow
import com.dzshzx.zeta.ui.components.miuix.FooterHint
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.LoadingRow
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.StepRow
import com.dzshzx.zeta.ui.components.miuix.StepState
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.fileIconFor
import com.dzshzx.zeta.ui.components.miuix.textBlock
import com.dzshzx.zeta.ui.markdown.EditorialLineHeightStyle
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.BasicComponentDefaults
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.ArrowPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal enum class LinuxFilesPage {
    Browser,
    Shared,
}

@Composable
internal fun LinuxFilesPages(page: LinuxFilesPage?, onClose: () -> Unit) {
    SlideInPage(page) { shown ->
        when (shown) {
            LinuxFilesPage.Browser -> LinuxFilesScreen(onBack = onClose)
            LinuxFilesPage.Shared -> SharedFoldersScreen(onBack = onClose)
        }
    }
}

private class CreateDocument : ActivityResultContract<String, Uri?>() {
    override fun createIntent(context: Context, input: String): Intent {
        val type =
            MimeTypeMap.getSingleton()
                .getMimeTypeFromExtension(input.substringAfterLast('.', "").lowercase())
                ?: "application/octet-stream"
        return Intent(Intent.ACTION_CREATE_DOCUMENT)
            .addCategory(Intent.CATEGORY_OPENABLE)
            .setType(type)
            .putExtra(Intent.EXTRA_TITLE, input)
    }

    override fun parseResult(resultCode: Int, intent: Intent?): Uri? =
        intent?.takeIf { resultCode == Activity.RESULT_OK }?.data
}

/** 把路径放进剪贴板（Android 13 起系统自己会提示已复制）。 */
internal fun copyLinuxPath(context: Context, path: String) = copyText(context, "path", path)

private val SameYear = DateTimeFormatter.ofPattern("MM-dd HH:mm")
private val OtherYear = DateTimeFormatter.ofPattern("yyyy-MM-dd")

private fun timeText(seconds: Long): String {
    if (seconds <= 0) return ""
    val time = Instant.ofEpochSecond(seconds).atZone(ZoneId.systemDefault())
    return time.format(if (time.year == java.time.Year.now().value) SameYear else OtherYear)
}

private fun entrySummary(context: Context, entry: LinuxEntry): String =
    listOfNotNull(
            entry.link?.let {
                if (entry.broken) Strings.setupLinuxFilesBrokenLink(it) else "→ $it"
            },
            if (entry.regular) Formatter.formatShortFileSize(context, entry.size) else null,
            timeText(entry.mtime).ifEmpty { null },
        )
        .joinToString(" · ")

private class Previewing(val path: String, val entry: LinuxEntry)

@Composable
internal fun LinuxFilesScreen(onBack: () -> Unit) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val platform = LocalPlatform.current
    val env = settings.env
    val start = LinuxFiles.normalize(deviceSettings.defaultCwd(Backends.LOCAL))
    var path by rememberSaveable { mutableStateOf(start) }
    var listing by remember { mutableStateOf<LinuxListing?>(null) }
    var reload by remember { mutableIntStateOf(0) }
    var preview by remember { mutableStateOf<Previewing?>(null) }
    var previewReload by remember { mutableIntStateOf(0) }
    var content by remember { mutableStateOf<LinuxPreview?>(null) }
    var pendingExport by rememberSaveable { mutableStateOf<String?>(null) }
    var pendingSize by rememberSaveable { mutableLongStateOf(-1L) }
    val listState = rememberLazyListState()
    val previewState = remember(preview) { LazyListState() }
    val transfer = LinuxTransfers.state

    val importLauncher =
        rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
            importFiles(context, settings, uris, path)
        }
    val exportLauncher =
        rememberLauncherForActivityResult(CreateDocument()) { uri ->
            val source = pendingExport
            pendingExport = null
            exportFile(context, settings, source, pendingSize.takeIf { it >= 0 }, uri)
        }
    val export: (String, LinuxEntry) -> Unit = { target, entry ->
        pendingExport = target
        pendingSize = entry.size
        runCatching { exportLauncher.launch(entry.name) }
    }

    val back = { if (preview != null) preview = null else onBack() }
    BackHandler(onBack = back)

    LaunchedEffect(path) {
        listing = null
        listState.scrollToItem(0)
    }
    LaunchedEffect(path, reload, LinuxTransfers.imports) {
        listing = loadListing(settings, platform, path)
    }
    LaunchedEffect(preview, previewReload) {
        content = null
        val target = preview ?: return@LaunchedEffect
        content = loadPreview(settings, platform, target)
    }

    val shown = preview
    val wrapLines = LocalWrapLines.current
    val setWrapLines = LocalSetWrapLines.current
    val previewHorizontalScroll = rememberScrollState()
    MiuixPage(
        title = shown?.entry?.name ?: Strings.setupLinuxFilesTitle(),
        onBack = back,
        listState = if (shown != null) previewState else listState,
        actions = {
            if (shown == null) {
                BrowserActions(
                    onRefresh = { reload += 1 }.takeIf { listing !is LinuxListing.Failed },
                    onImport = { runCatching { importLauncher.launch(arrayOf("*/*")) } },
                    onGo = { path = it },
                    start = start,
                    home = LinuxFiles.normalize(env?.home ?: "/root"),
                    onCopyPath = { copyLinuxPath(context, path) },
                )
            } else {
                PreviewMenu(
                    exportable = shown.entry.regular,
                    showWrapToggle = content is LinuxPreview.Text,
                    wrapLines = wrapLines,
                    onToggleWrap = { setWrapLines(!wrapLines) },
                    onExport = { export(shown.path, shown.entry) },
                    onCopyPath = { copyLinuxPath(context, shown.path) },
                )
            }
        },
    ) {
        if (transfer != null) item(key = "transfer") { TransferGroup(transfer) }
        if (shown != null) {
            previewItems(
                context = context,
                shown = shown,
                content = content,
                horizontalScroll = previewHorizontalScroll,
                onRetry = {
                    content = null
                    previewReload += 1
                },
            )
        } else {
            item(key = "crumbs") { Breadcrumb(path) { path = it } }
            browserItems(
                context = context,
                path = path,
                listing = listing,
                onNavigate = { path = it },
                onOpen = { target, entry ->
                    openEntry(
                        target,
                        entry,
                        onNavigate = { path = it },
                        onPreview = { preview = it },
                    )
                },
                onExport = export,
                onReload = { reload++ },
            )
        }
    }
}

private fun openEntry(
    target: String,
    entry: LinuxEntry,
    onNavigate: (String) -> Unit,
    onPreview: (Previewing) -> Unit,
) {
    if (entry.directory) onNavigate(target)
    else if (entry.regular) onPreview(Previewing(target, entry))
}

private fun importFiles(context: Context, settings: Settings, uris: List<Uri>, path: String) {
    val config = settings.env
    if (uris.isNotEmpty() && config != null) LinuxTransfers.import(context, config, uris, path)
}

private fun exportFile(
    context: Context,
    settings: Settings,
    source: String?,
    size: Long?,
    uri: Uri?,
) {
    val config = settings.env
    if (uri != null && source != null && config != null)
        LinuxTransfers.export(context, config, source, size, uri)
}

private suspend fun loadListing(
    settings: Settings,
    platform: PlatformCoordinator,
    path: String,
): LinuxListing {
    if (settings.env == null) return LinuxListing.Failed(Strings.setupLinuxFilesUnavailable())
    return withContext(Dispatchers.IO) {
        LinuxFiles.list({ s, a -> platform.helper(s, a, backend = Backends.LOCAL) }, path)
    }
}

private suspend fun loadPreview(
    settings: Settings,
    platform: PlatformCoordinator,
    target: Previewing,
): LinuxPreview? {
    if (LinuxFiles.isImage(target.entry.name)) return null
    if (settings.env == null) return LinuxPreview.Failed(Strings.setupLinuxFilesUnavailable())
    return withContext(Dispatchers.IO) {
        LinuxFiles.read({ s, a -> platform.helper(s, a, backend = Backends.LOCAL) }, target.path)
    }
}

private const val WORKSPACE = "/workspace"

@Composable
private fun BrowserActions(
    onRefresh: (() -> Unit)?,
    onImport: () -> Unit,
    onGo: (String) -> Unit,
    start: String,
    home: String,
    onCopyPath: () -> Unit,
) {
    onRefresh?.let {
        IconActionButton(MiuixSymbolIcons.Refresh, Strings.setupLinuxFilesRefresh(), onClick = it)
    }
    TopBarMoreMenu(
        listOf(
            MenuEntry(
                items =
                    listOf(
                        MenuItem(
                            Strings.setupLinuxFilesImportHere(),
                            MiuixSymbolIcons.Import,
                            onImport,
                            enabled = !LinuxTransfers.running,
                        ),
                    ),
            ),
            MenuEntry(
                items =
                    listOf(
                        MenuItem(
                            Strings.setupLinuxFilesWorkDir(),
                            ZetaIcons.FolderStar,
                            { onGo(start) },
                        ),
                        MenuItem(Strings.setupLinuxFilesHome(), ZetaIcons.Home, { onGo(home) }),
                        MenuItem(WORKSPACE, MiuixSymbolIcons.Folder, { onGo(WORKSPACE) }),
                        MenuItem(Strings.setupLinuxFilesRoot(), ZetaIcons.Storage, { onGo("/") }),
                    ),
            ),
            MenuEntry(
                items =
                    listOf(
                        MenuItem(
                            Strings.setupLinuxFilesCopyCurrentPath(),
                            MiuixSymbolIcons.Copy,
                            onCopyPath,
                        ),
                    ),
            ),
        ),
    )
}

@Composable
private fun PreviewMenu(
    exportable: Boolean,
    showWrapToggle: Boolean,
    wrapLines: Boolean,
    onToggleWrap: () -> Unit,
    onExport: () -> Unit,
    onCopyPath: () -> Unit,
) {
    TopBarMoreMenu(
        listOf(
            MenuEntry(
                items =
                    listOfNotNull(
                        MenuItem(
                                Strings.setupLinuxFilesExport(),
                                MiuixSymbolIcons.Download,
                                onExport,
                                enabled = !LinuxTransfers.running,
                            )
                            .takeIf { exportable },
                        MenuItem(
                            Strings.setupLinuxFilesCopyPath(),
                            MiuixSymbolIcons.Copy,
                            onCopyPath,
                        ),
                        MenuItem(
                                text = Strings.markdownWrapLines(),
                                icon = ZetaIcons.WrapText,
                                selected = wrapLines,
                                onClick = onToggleWrap,
                            )
                            .takeIf { showWrapToggle },
                    ),
            ),
        ),
    )
}

private fun LazyListScope.browserItems(
    context: Context,
    path: String,
    listing: LinuxListing?,
    onNavigate: (String) -> Unit,
    onOpen: (String, LinuxEntry) -> Unit,
    onExport: (String, LinuxEntry) -> Unit,
    onReload: () -> Unit,
) {
    val parent = LinuxFiles.parent(path)
    val entries = (listing as? LinuxListing.Entries)?.entries.orEmpty()
    val truncatedFooter =
        if (listing is LinuxListing.Entries && listing.truncated) {
            Strings.setupLinuxFilesTruncated(entries.size, listing.total)
        } else {
            null
        }
    cardListGroup(key = "linux-files", footer = truncatedFooter) {
        if (parent != null) {
            item(key = "..") {
                ArrowPreference(
                    title = Strings.setupLinuxFilesParent(),
                    summary = parent,
                    startAction = { SettingsIcon(ZetaIcons.FolderUp) },
                    onClick = { onNavigate(parent) },
                )
            }
        }
        when (listing) {
            null -> item(key = "loading") { LoadingRow() }
            is LinuxListing.Failed ->
                item(key = "error") {
                    ErrorRow(
                        Strings.setupLinuxFilesListFailed(),
                        summary = listing.message,
                        onRetry = onReload,
                    )
                }
            is LinuxListing.Entries -> {
                if (entries.isEmpty()) {
                    item(key = "empty") { EmptyRow(Strings.setupLinuxFilesEmpty()) }
                }
                items(entries, key = { index, entry -> "e$index:" + entry.name }) { _, entry ->
                    val target = LinuxFiles.child(path, entry.name)
                    EntryRow(
                        entry = entry,
                        summary = entrySummary(context, entry),
                        onOpen = { onOpen(target, entry) },
                        onCopyPath = { copyLinuxPath(context, target) },
                        onExport = if (entry.regular) ({ onExport(target, entry) }) else null,
                    )
                }
            }
        }
    }
}

private fun LazyListScope.previewItems(
    context: Context,
    shown: Previewing,
    content: LinuxPreview?,
    horizontalScroll: ScrollState,
    onRetry: () -> Unit,
) {
    item(key = "info") {
        Column(
            modifier =
                Modifier.fillMaxWidth()
                    .padding(horizontal = 32.dp)
                    .padding(top = 4.dp, bottom = 10.dp),
        ) {
            Text(
                text = shown.path,
                style =
                    MiuixTheme.textStyles.footnote1.copy(
                        fontFamily = MonoFont,
                        lineHeight = 18.sp,
                        lineHeightStyle = EditorialLineHeightStyle,
                    ),
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
            Text(
                text = entrySummary(context, shown.entry),
                style = MiuixTheme.textStyles.footnote1,
                color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
            )
        }
    }
    if (LinuxFiles.isImage(shown.entry.name)) {
        item(key = "image") {
            if (shown.entry.size > LinuxFiles.MAX_PREVIEW_IMAGE) {
                FooterHint(Strings.setupLinuxFilesImageTooLarge())
            } else {
                ChatImage(FileImage(shown.path), modifier = Modifier.padding(horizontal = 16.dp))
            }
        }
        return
    }
    when (content) {
        null -> item(key = "loading") { LoadingPlaceholder() }
        is LinuxPreview.Failed ->
            item(key = "error") {
                PreferenceGroup {
                    item {
                        ErrorRow(
                            Strings.setupLinuxFilesPreviewFailed(),
                            summary = content.message,
                            onRetry = onRetry,
                        )
                    }
                }
            }
        is LinuxPreview.Binary ->
            item(key = "binary") { FooterHint(Strings.setupLinuxFilesBinary()) }
        is LinuxPreview.Text -> {
            if (content.truncated)
                item(key = "truncated") {
                    FooterHint(
                        Strings.setupLinuxFilesPreviewTruncated(LinuxFiles.PREVIEW_BYTES / 1024),
                    )
                }
            if (content.text.isEmpty())
                item(key = "blank") { FooterHint(Strings.setupLinuxFilesEmptyFile()) }
            textBlock(
                "text",
                content.text,
                mono = true,
                chunked = true,
                horizontalScroll = horizontalScroll,
            )
        }
    }
}

@Composable
private fun Breadcrumb(path: String, onNavigate: (String) -> Unit) {
    val scroll = rememberScrollState()
    LaunchedEffect(path, scroll.maxValue) { scroll.scrollTo(scroll.maxValue) }
    val segments = path.split('/').filter { it.isNotEmpty() }
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .horizontalScroll(scroll)
                .padding(horizontal = 24.dp)
                .padding(bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Crumb("/", current = segments.isEmpty()) { onNavigate("/") }
        segments.forEachIndexed { index, segment ->
            if (index > 0)
                Text(
                    "/",
                    style = MiuixTheme.textStyles.body2.copy(fontFamily = MonoFont),
                    color = MiuixTheme.colorScheme.onBackgroundVariant,
                )
            val target = "/" + segments.take(index + 1).joinToString("/")
            Crumb(segment, current = index == segments.lastIndex) { onNavigate(target) }
        }
    }
}

@Composable
private fun Crumb(label: String, current: Boolean, onClick: () -> Unit) {
    Text(
        text = label,
        style = MiuixTheme.textStyles.body2.copy(fontFamily = MonoFont),
        color =
            if (current) MiuixTheme.colorScheme.onBackground else MiuixTheme.colorScheme.primary,
        maxLines = 1,
        modifier =
            Modifier.clip(CircleShape)
                .clickable(enabled = !current, onClick = onClick)
                .padding(horizontal = 6.dp, vertical = 4.dp),
    )
}

@Composable
private fun EntryRow(
    entry: LinuxEntry,
    summary: String,
    onOpen: () -> Unit,
    onCopyPath: () -> Unit,
    onExport: (() -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val icon =
        when {
            entry.directory -> MiuixSymbolIcons.Folder
            entry.broken -> ZetaIcons.LinkOff
            entry.link != null && !entry.regular -> MiuixSymbolIcons.Link
            else -> fileIconFor(entry.name)
        }
    val actions =
        listOfNotNull(
            MenuItem(Strings.setupLinuxFilesCopyPath(), MiuixSymbolIcons.Copy, onCopyPath),
            onExport?.let {
                MenuItem(
                    Strings.setupLinuxFilesExport(),
                    MiuixSymbolIcons.Download,
                    it,
                    enabled = !LinuxTransfers.running,
                )
            },
        )
    val startAction: @Composable () -> Unit = {
        SettingsIcon(
            icon,
            tint = if (entry.directory) colors.primary else colors.onSurfaceVariantSummary,
        )
    }
    LongPressMenu(entries = listOf(MenuEntry(items = actions))) {
        if (entry.directory) {
            ArrowPreference(
                title = entry.name,
                summary = summary.ifEmpty { null },
                startAction = startAction,
                onClick = onOpen,
            )
        } else {
            BasicComponent(
                title = entry.name,
                summary = summary.ifEmpty { null },
                startAction = startAction,
                onClick = onOpen,
            )
        }
    }
}

@Composable
private fun TransferGroup(state: TransferState) {
    val context = LocalContext.current
    PreferenceGroup(
        title =
            if (state.export) Strings.setupLinuxFilesExport() else Strings.setupLinuxFilesImport(),
    ) {
        if (state.running) {
            item { TransferProgressRow(state, context) }
            item { BasicComponent(title = Strings.setupCancel(), onClick = LinuxTransfers::cancel) }
        } else {
            item {
                BasicComponent(
                    title = state.message.orEmpty(),
                    titleColor =
                        if (state.ok) BasicComponentDefaults.titleColor()
                        else
                            BasicComponentDefaults.titleColor(color = MiuixTheme.colorScheme.error),
                    summary = Strings.setupLinuxFilesTapToDismiss(),
                    onClick = LinuxTransfers::dismiss,
                )
            }
        }
    }
}

@Composable
private fun TransferProgressRow(state: TransferState, context: Context) {
    StepRow(
        title = transferTitle(state),
        state = StepState.Running,
        summary =
            Formatter.formatShortFileSize(context, state.done) +
                (state.total?.let { " / " + Formatter.formatShortFileSize(context, it) } ?: ""),
        fraction =
            state.total?.takeIf { it > 0 }?.let { (state.done.toFloat() / it).coerceIn(0f, 1f) },
    )
}

private fun transferTitle(state: TransferState): String {
    val name = state.name.ifEmpty { "…" }
    val shown =
        if (state.count > 1) Strings.setupLinuxFilesNthOf(name, state.index, state.count) else name
    return if (state.export) Strings.setupLinuxFilesExporting(shown)
    else Strings.setupLinuxFilesImporting(shown)
}
