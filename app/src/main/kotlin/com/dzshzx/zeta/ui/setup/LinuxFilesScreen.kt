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

/** Linux 环境页下面的两个子页。 */
internal enum class LinuxFilesPage {
    Browser,
    Shared,
}

/** 文件浏览、共享文件夹：盖在 Linux 环境页上面（进出动画与其它页相同），自己处理返回键。 放在 Linux 环境页里而不是主界面的页面栈里，免得为两个子页去改主界面的导航。 */
@Composable
internal fun LinuxFilesPages(page: LinuxFilesPage?, onClose: () -> Unit) {
    SlideInPage(page) { shown ->
        when (shown) {
            LinuxFilesPage.Browser -> LinuxFilesScreen(onBack = onClose)
            LinuxFilesPage.Shared -> SharedFoldersScreen(onBack = onClose)
        }
    }
}

/** 系统的“新建文档”，类型按扩展名猜（猜不出用 octet-stream，文件名原样保留）。 */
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

/** Linux 文件（只读）：从默认工作目录开始浏览，预览文本和图片；长按一项可以复制路径、导出到手机，右上角可以从手机导入。 */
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
    // 每打开一个文件从头看起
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

    // 预览时返回到列表，列表时离开本页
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
    // 列表和预览共用一个页面骨架（顶栏标题随之变），列表状态分开记，从预览回来还在原来的位置
    MiuixPage(
        title = shown?.entry?.name ?: Strings.setupLinuxFilesTitle(),
        onBack = back,
        listState = if (shown != null) previewState else listState,
        actions = {
            if (shown == null) {
                BrowserActions(
                    // 列不出来时卡片里的出错行自带重试，顶栏不再放一个同样的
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

/** 点了一项：目录就进去，普通文件就预览。 */
private fun openEntry(
    target: String,
    entry: LinuxEntry,
    onNavigate: (String) -> Unit,
    onPreview: (Previewing) -> Unit,
) {
    if (entry.directory) onNavigate(target)
    else if (entry.regular) onPreview(Previewing(target, entry))
}

/** 从手机导入选中的文件到 [path]；没选或 Linux 环境没配好时什么都不做。 */
private fun importFiles(context: Context, settings: Settings, uris: List<Uri>, path: String) {
    val config = settings.env
    if (uris.isNotEmpty() && config != null) LinuxTransfers.import(context, config, uris, path)
}

/** 把 [source] 导出到选好的 [uri]；取消了选择或 Linux 环境没配好时什么都不做。 */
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

/** 当前目录的列表；Linux 环境还没配好时是一条错误。 */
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

/** 预览的内容；图片由界面自己读返回 null，Linux 环境没配好时返回失败。 */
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

/** 两端共用的工作区在 Linux 里的路径。 */
private const val WORKSPACE = "/workspace"

/** 浏览时顶栏右边：刷新（[onRefresh] 为 null 时不放），和菜单（导入，跳到常用目录，复制当前路径）。[home] 已经规整过。 */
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
                        // 写路径本身：叫「工作区」会和上面的「工作目录」分不清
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

/** 预览时右上角的菜单：导出到手机（普通文件才有）、复制路径、自动折行（文本预览时）。 */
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
    // 上级目录和各项连成一张卡片；项目可能很多，所以逐项放进列表，不用 PreferenceGroup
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
                // 名字里有非 UTF-8 字节的会被替换成同样的字符，可能重名，键里带上序号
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
                style = MiuixTheme.textStyles.footnote1.copy(fontFamily = MonoFont),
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
                // 与聊天里的图片同一套载入和缓存，点一下全屏查看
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

/** 当前路径，一段一段可以点回去。 */
@Composable
private fun Breadcrumb(path: String, onNavigate: (String) -> Unit) {
    val scroll = rememberScrollState()
    // 路径很长时让最后一段露出来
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

/** 一项文件或目录：点一下打开，长按弹出菜单。 */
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
        // 目录点进去是下一层，带箭头；文件点开是预览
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

/** 导入导出的进度；结束后显示结果，点一下收起。 */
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

/** 进行中的那一行：哪个文件（多个时第几个）、传了多少；知道总大小时有百分比和进度条，不知道时转圈。 */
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
