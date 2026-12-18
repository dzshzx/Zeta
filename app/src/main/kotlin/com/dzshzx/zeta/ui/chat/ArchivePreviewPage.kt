package com.dzshzx.zeta.ui.chat

import android.content.Context
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.FileExport
import com.dzshzx.zeta.core.FileOpenAction
import com.dzshzx.zeta.core.InlineImage
import com.dzshzx.zeta.core.MAX_PREVIEW_FILE_BYTES
import com.dzshzx.zeta.core.PreviewFileCache
import com.dzshzx.zeta.core.classifyFileClickAction
import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.errorReason
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.hub.ArchiveEntry
import com.dzshzx.zeta.core.hub.ArchiveListing
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.showToast
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.CardRowPadding
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageMessage
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.cardListGroup
import com.dzshzx.zeta.ui.components.miuix.fileIconFor
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.markdown.LocalFileLinkBase
import java.io.File
import java.util.Base64
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
data class ArchivePreviewTarget(
    val title: String,
    val backend: String,
    val path: String,
    val size: Long = 0L,
    val mtime: Long = 0L,
    val mime: String = "",
)

@Immutable
internal data class ArchiveTreeNode(
    val fullPath: String,
    val name: String,
    val isDir: Boolean,
    val depth: Int,
    val size: Long,
    val entry: ArchiveEntry? = null,
)

/** 按当前展开目录集合把扁平压缩包条目构造成可折叠树列表（目录优先，按名称排序，同路径与文件/目录冲突去重合并）。 */
internal fun buildArchiveVisibleNodes(
    entries: List<ArchiveEntry>,
    expandedDirs: Set<String>,
): List<ArchiveTreeNode> {
    if (entries.isEmpty()) return emptyList()

    class MutableNode(
        val fullPath: String,
        val name: String,
        var isDir: Boolean,
        val depth: Int,
        var size: Long,
        var entry: ArchiveEntry?,
        val children: MutableList<MutableNode> = ArrayList(),
    )

    val roots = ArrayList<MutableNode>()
    val nodesByPath = HashMap<String, MutableNode>()

    fun ensureDir(dirPath: String, entry: ArchiveEntry?) {
        if (dirPath.isEmpty()) return
        val existing = nodesByPath[dirPath]
        if (existing != null) {
            val wasFile = !existing.isDir
            existing.isDir = true
            if (entry != null) {
                existing.size = entry.size
                existing.entry = entry
            } else if (wasFile) {
                // 普通文件被后续隐式子路径升级为目录时，剥离旧文件条目元数据
                existing.size = 0L
                existing.entry = null
            }
            return
        }
        val parentPath = dirPath.substringBeforeLast('/', "")
        if (parentPath.isNotEmpty()) ensureDir(parentPath, null)
        val node =
            MutableNode(
                fullPath = dirPath,
                name = dirPath.substringAfterLast('/'),
                isDir = true,
                depth = dirPath.count { it == '/' },
                size = entry?.size ?: 0L,
                entry = entry,
            )
        nodesByPath[dirPath] = node
        val parentChildren =
            if (parentPath.isEmpty()) roots else nodesByPath.getValue(parentPath).children
        parentChildren += node
    }

    for (entry in entries) {
        val clean = normalizeArchiveEntryPath(entry.path)
        if (clean.isEmpty()) continue
        if (entry.isDir) {
            ensureDir(clean, entry)
        } else {
            val parentPath = clean.substringBeforeLast('/', "")
            if (parentPath.isNotEmpty()) ensureDir(parentPath, null)
            val existing = nodesByPath[clean]
            if (existing != null) {
                if (!existing.isDir) {
                    existing.size = entry.size
                    existing.entry = entry
                }
            } else {
                val node =
                    MutableNode(
                        fullPath = clean,
                        name = clean.substringAfterLast('/'),
                        isDir = false,
                        depth = clean.count { it == '/' },
                        size = entry.size,
                        entry = entry,
                    )
                nodesByPath[clean] = node
                val parentChildren =
                    if (parentPath.isEmpty()) roots else nodesByPath.getValue(parentPath).children
                parentChildren += node
            }
        }
    }

    val out = ArrayList<ArchiveTreeNode>(nodesByPath.size)
    fun append(kids: MutableList<MutableNode>) {
        kids.sortWith(
            compareByDescending<MutableNode> { it.isDir }
                .thenBy(String.CASE_INSENSITIVE_ORDER) { it.name },
        )
        for (node in kids) {
            out +=
                ArchiveTreeNode(
                    fullPath = node.fullPath,
                    name = node.name,
                    isDir = node.isDir,
                    depth = node.depth,
                    size = node.size,
                    entry = node.entry,
                )
            if (node.isDir && node.fullPath in expandedDirs) {
                append(node.children)
            }
        }
    }
    append(roots)
    return out
}

private fun normalizeArchiveEntryPath(raw: String): String =
    raw.replace('\\', '/').split('/').filter { it.isNotEmpty() && it != "." }.joinToString("/")

private sealed interface ArchiveLoadState {
    data object Loading : ArchiveLoadState

    data class Failed(val reason: String) : ArchiveLoadState

    data class Ready(val listing: ArchiveListing) : ArchiveLoadState
}

@Composable
internal fun ArchivePreviewPage(target: ArchivePreviewTarget, onBack: () -> Unit) {
    val context = LocalContext.current
    val hub = LocalHubBridge.current
    val entryPreview = rememberFilePreviewHost(target.backend, target)
    val exporter = entryPreview.exporter
    val coroutineScope = rememberCoroutineScope()

    var retryKey by remember(target.backend, target.path, target.mtime) { mutableIntStateOf(0) }
    var expandedDirs by remember(target.backend, target.path) { mutableStateOf(emptySet<String>()) }
    var extractingEntry by remember { mutableStateOf<String?>(null) }
    var oversizedEntry by
        remember(target.backend, target.path, target.mtime) {
            mutableStateOf<ArchiveTreeNode?>(null)
        }

    val state by
        produceState<ArchiveLoadState>(
            ArchiveLoadState.Loading,
            target.backend,
            target.path,
            target.mtime,
            retryKey,
        ) {
            value = ArchiveLoadState.Loading
            value = withContext(Dispatchers.IO) { loadArchiveListing(hub, target) }
        }

    val ready = state as? ArchiveLoadState.Ready
    val visibleNodes =
        remember(ready?.listing?.entries, expandedDirs) {
            ready?.listing?.entries?.let { buildArchiveVisibleNodes(it, expandedDirs) }.orEmpty()
        }
    val listState = rememberLazyListState()
    val scrolled by
        remember(ready, listState) {
            derivedStateOf { ready != null && listState.canScrollBackward }
        }
    val pageTitle = target.title.ifBlank { Strings.filePreviewFallbackTitle() }
    val downloadName = FileExport.safeDownloadName(target.path.ifBlank { pageTitle }, "archive.zip")
    val downloadMime = FileExport.normalizeMimeType(target.mime, downloadName)
    val subtitle =
        ready?.listing?.let { listing ->
            listOfNotNull(
                    Strings.filePreviewArchiveCount(listing.total),
                    target.size.takeIf { it > 0L }?.let(::formatBytes),
                )
                .joinToString(" · ")
        } ?: ""

    fun openArchiveEntry(node: ArchiveTreeNode) {
        val entry = node.entry ?: return
        if (extractingEntry != null) return
        val action = classifyFileClickAction(entry.kind, entry.size)
        if (
            entry.size > MAX_PREVIEW_FILE_BYTES ||
                (action is FileOpenAction.ConfirmDownload && action.tooLargeForPreview)
        ) {
            oversizedEntry = node
            return
        }
        extractingEntry = node.fullPath
        coroutineScope.launch {
            val extracted =
                withContext(Dispatchers.IO) {
                    extractEntryToCache(context, hub, target.backend, target.path, entry)
                }
            extractingEntry = null
            extracted
                .onFailure { err ->
                    context.showToast(
                        Strings.filePreviewLoadFailed(errorReason(err)),
                        long = true,
                    )
                }
                .onSuccess { localFile ->
                    val entryMime = FileExport.normalizeMimeType(entry.mime, node.name)
                    when (action) {
                        FileOpenAction.Image -> {
                            val encoded =
                                withContext(Dispatchers.IO) {
                                    runCatching {
                                        Base64.getEncoder().encodeToString(localFile.readBytes())
                                    }
                                        .getOrNull()
                                }
                            if (encoded != null) {
                                entryPreview.openImage(
                                    InlineImage(
                                        key = "arc:${target.path}:${entry.path}",
                                        base64 = encoded,
                                    ),
                                )
                            }
                        }
                        FileOpenAction.Document -> {
                            entryPreview.openDocument(
                                RemoteDocumentTarget(
                                    title = node.name,
                                    backend = target.backend,
                                    path = "",
                                    size = entry.size,
                                    kind = entry.kind.ifBlank { ArtifactKind.TEXT },
                                    mime = entryMime,
                                    localFile = localFile,
                                ),
                            )
                        }
                        FileOpenAction.Csv -> {
                            entryPreview.openCsv(
                                CsvPreviewTarget(
                                    title = node.name,
                                    backend = target.backend,
                                    path = "",
                                    size = entry.size,
                                    mime = entryMime,
                                    localFile = localFile,
                                ),
                            )
                        }
                        FileOpenAction.Html -> {
                            entryPreview.openHtml(
                                HtmlPreviewTarget(
                                    title = node.name,
                                    backend = target.backend,
                                    path = "",
                                    size = entry.size,
                                    localFile = localFile,
                                ),
                            )
                        }
                        FileOpenAction.Pdf -> {
                            entryPreview.openPdf(
                                PdfPreviewTarget(
                                    title = node.name,
                                    backend = target.backend,
                                    path = "",
                                    size = entry.size,
                                    localFile = localFile,
                                ),
                            )
                        }
                        FileOpenAction.Audio,
                        FileOpenAction.Video -> {
                            entryPreview.openMedia(
                                MediaPreviewTarget(
                                    title = node.name,
                                    backend = target.backend,
                                    path = "",
                                    isVideo = action == FileOpenAction.Video,
                                    size = entry.size,
                                    mime = entryMime,
                                    localFile = localFile,
                                ),
                            )
                        }
                        else -> {
                            if (FileExport.isApk(node.name, entryMime)) {
                                exporter?.saveLocalFile(localFile, node.name, entryMime)
                            } else {
                                exporter?.openLocalWithOtherApp(localFile, entryMime, node.name)
                            }
                        }
                    }
                }
        }
    }

    MiuixPageScaffold(
        title = pageTitle,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            IconActionButton(
                icon = MiuixSymbolIcons.Download,
                contentDescription = Strings.filePreviewArchiveDownloadAll(),
                onClick = {
                    exporter?.saveRemoteFile(
                        target.backend,
                        target.path,
                        downloadName,
                        downloadMime,
                    )
                },
            )
            FilePreviewMenu {
                copyPath(target.path)
                if (exporter != null) {
                    export(
                        openIcon = MiuixSymbolIcons.Compress,
                        onSaveLocal = {
                            exporter.saveRemoteFile(
                                target.backend,
                                target.path,
                                downloadName,
                                downloadMime,
                            )
                        },
                        onOpenOther = {
                            exporter.openRemoteWithOtherApp(
                                backend = target.backend,
                                remotePath = target.path,
                                fileName = downloadName,
                                mime = downloadMime,
                                mtime = target.mtime,
                                size = target.size,
                            )
                        },
                        onShare = {
                            exporter.withDocumentFile(
                                target.backend,
                                target.path,
                                downloadName,
                                "",
                            ) {
                                exporter.shareLocalFile(it, downloadMime, pageTitle)
                            }
                        },
                    )
                }
            }
        },
    ) { scope ->
        when (val current = state) {
            ArchiveLoadState.Loading ->
                LoadingPlaceholder(Modifier.padding(scope.contentPadding), fill = true)
            is ArchiveLoadState.Failed ->
                FilePreviewFailure(
                    message = current.reason,
                    modifier = Modifier.padding(scope.contentPadding),
                    onRetry = { retryKey += 1 },
                )
            is ArchiveLoadState.Ready -> {
                if (visibleNodes.isEmpty()) {
                    PageMessage(
                        message = Strings.filePreviewArchiveEmpty(),
                        modifier = Modifier.padding(scope.contentPadding),
                    )
                } else {
                    LazyColumn(
                        state = listState,
                        modifier = Modifier.miuixPageScroll(),
                        contentPadding = scope.contentPadding,
                    ) {
                        if (current.listing.truncated) {
                            item(key = "truncated") {
                                SmallNote(
                                    Strings.filePreviewArchiveTruncated(
                                        current.listing.entries.size,
                                        current.listing.total,
                                    ),
                                    modifier =
                                        Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                                )
                            }
                        }
                        cardListGroup(key = "archive-entries") {
                            items(
                                visibleNodes,
                                key = { _, node ->
                                    "${if (node.isDir) "d" else "f"}:${node.fullPath}"
                                },
                            ) { _, node ->
                                ArchiveTreeRow(
                                    node = node,
                                    expanded = node.fullPath in expandedDirs,
                                    busy = extractingEntry == node.fullPath,
                                    onClick = {
                                        if (node.isDir) {
                                            expandedDirs =
                                                if (node.fullPath in expandedDirs) {
                                                    expandedDirs - node.fullPath
                                                } else {
                                                    expandedDirs + node.fullPath
                                                }
                                        } else {
                                            openArchiveEntry(node)
                                        }
                                    },
                                )
                            }
                        }
                    }
                }
            }
        }
        if (!entryPreview.hasOverlayOpen) {
            FilePreviewDialogs(entryPreview)
            ConfirmDialog(
                show = oversizedEntry != null,
                title = Strings.filePreviewArchiveDownloadAll(),
                summary =
                    oversizedEntry?.let { node ->
                        Strings.filePreviewArchiveEntryTooLargeSummary(
                            node.name,
                            formatBytes(node.entry?.size ?: 0L),
                        )
                    },
                confirmText = Strings.filePreviewArchiveDownloadAll(),
                onConfirm = {
                    oversizedEntry = null
                    if (target.path.isNotBlank()) {
                        exporter?.saveRemoteFile(
                            target.backend,
                            target.path,
                            downloadName,
                            downloadMime,
                        )
                    }
                },
                onDismissRequest = { oversizedEntry = null },
            )
        }
    }

    ProvideFilePreviewMarkdownLocals(
        filePreview = entryPreview,
        linkBase = LocalFileLinkBase.current,
    ) {
        FilePreviewOverlays(entryPreview)
    }
}

@Composable
private fun ArchiveTreeRow(
    node: ArchiveTreeNode,
    expanded: Boolean,
    busy: Boolean,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val styles = MiuixTheme.textStyles
    val indent = (node.depth.coerceAtMost(6) * 16).dp
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .clickable(enabled = !busy, onClick = onClick)
                .padding(CardRowPadding)
                .padding(start = indent),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Icon(
            imageVector =
                when {
                    node.isDir && expanded -> ZetaIcons.FolderOpen
                    node.isDir -> MiuixSymbolIcons.Folder
                    else -> fileIconFor(node.name)
                },
            contentDescription = null,
            modifier = Modifier.size(18.dp),
            tint = if (node.isDir) colors.primary else colors.onSurfaceVariantSummary,
        )
        Text(
            text = node.name,
            style = styles.body2,
            fontWeight = if (node.isDir) ZetaFontWeight.ItemTitle else ZetaFontWeight.Body,
            color = colors.onSurface,
            maxLines = 1,
            overflow = TextOverflow.MiddleEllipsis,
            modifier = Modifier.weight(1f),
        )
        if (!node.isDir) {
            Text(
                text = formatBytes(node.size),
                style = styles.footnote1,
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
            )
        } else {
            Icon(
                imageVector =
                    if (expanded) ZetaIcons.ChevronDown else MiuixSymbolIcons.ChevronForward,
                contentDescription = null,
                modifier = Modifier.size(14.dp),
                tint = colors.onSurfaceVariantSummary,
            )
        }
    }
}

private fun loadArchiveListing(hub: HubBridge?, target: ArchivePreviewTarget): ArchiveLoadState {
    val files = hub?.files ?: return ArchiveLoadState.Failed(Strings.sshNoResponse())
    return files
        .archiveList(target.backend, target.path)
        .fold(
            onSuccess = { ArchiveLoadState.Ready(it) },
            onFailure = { err ->
                ArchiveLoadState.Failed(Strings.filePreviewLoadFailed(errorReason(err)))
            },
        )
}

private fun extractEntryToCache(
    context: Context,
    hub: HubBridge?,
    backend: String,
    archivePath: String,
    entry: ArchiveEntry,
): Result<File> = runCatching {
    val files = hub?.files ?: error(Strings.sshNoResponse())
    val dir = PreviewFileCache.cacheDir(context).apply { mkdirs() }
    val safeName = FileExport.safeDownloadName(entry.path.substringAfterLast('/'), "entry")
    val targetFile = File.createTempFile("arc-", "-$safeName", dir)
    try {
        files
            .archiveExtractEntry(
                backend = backend,
                archivePath = archivePath,
                entryPath = entry.path,
                localFile = targetFile,
                limitBytes = MAX_PREVIEW_FILE_BYTES,
            )
            .getOrThrow()
        targetFile
    } catch (err: Throwable) {
        targetFile.delete()
        throw err
    }
}
